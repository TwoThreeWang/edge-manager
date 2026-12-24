package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testPanel(mode string) *Panel {
	return &Panel{Mode: mode, Password: "testing-strong-password", Listen: "127.0.0.1:8787", Instance: "test-" + mode, Demo: true}
}

func testHandler(a *Panel) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /api/auth/login", a.Login)
	m.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	return a.Protect(m)
}

func adminRequest(h http.Handler, method, path, body string, cookie *http.Cookie, headers map[string]string, peer string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	r.RemoteAddr = peer
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAdminSessionTimeoutAndPolling(t *testing.T) {
	a := testPanel("node")
	h := testHandler(a)
	peer := "127.0.0.1:9000"
	loginBody := "{\"username\":\"admin\",\"password\":\"" + a.Password + "\"}"
	c := adminRequest(h, "POST", "/api/auth/login", loginBody, nil, map[string]string{"X-Edge-Request": "1"}, peer).Result().Cookies()[0]
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.AddCookie(c)
	key, ok := sessionKey(r, a.CookieName())
	if !ok {
		t.Fatal("missing cookie")
	}
	past := time.Now().Add(-10 * time.Minute)
	a.admin.mu.Lock()
	s := a.admin.sessions[key]
	s.lastSeen = past
	a.admin.sessions[key] = s
	a.admin.mu.Unlock()
	if w := adminRequest(h, "GET", "/api/state", "", c, nil, peer); w.Code != 200 {
		t.Fatal(w.Code)
	}
	a.admin.mu.Lock()
	seen := a.admin.sessions[key].lastSeen
	a.admin.mu.Unlock()
	if !seen.Equal(past) {
		t.Fatal("background poll extended idle timeout")
	}
	if w := adminRequest(h, "GET", "/api/state", "", c, map[string]string{"X-Edge-Activity": "1"}, peer); w.Code != 200 {
		t.Fatal(w.Code)
	}
	a.admin.mu.Lock()
	s = a.admin.sessions[key]
	if !s.lastSeen.After(past) {
		t.Fatal("activity did not update idle time")
	}
	s.lastSeen = time.Now().Add(-sessionIdle - time.Second)
	a.admin.sessions[key] = s
	a.admin.mu.Unlock()
	if w := adminRequest(h, "GET", "/api/state", "", c, map[string]string{"X-Edge-Activity": "1"}, peer); w.Code != 401 {
		t.Fatal("expired idle session accepted")
	}
	c = adminRequest(h, "POST", "/api/auth/login", loginBody, nil, map[string]string{"X-Edge-Request": "1"}, peer).Result().Cookies()[0]
	r = httptest.NewRequest("GET", "/api/state", nil)
	r.AddCookie(c)
	key, _ = sessionKey(r, a.CookieName())
	a.admin.mu.Lock()
	s = a.admin.sessions[key]
	s.issued = time.Now().Add(-sessionLifetime - time.Second)
	a.admin.sessions[key] = s
	a.admin.mu.Unlock()
	if w := adminRequest(h, "GET", "/api/state", "", c, nil, peer); w.Code != 401 {
		t.Fatal("expired absolute session accepted")
	}
}

func TestAdminRateLimitAndHostProtection(t *testing.T) {
	a := testPanel("server")
	h := testHandler(a)
	peer := "127.0.0.1:5555"
	wrong := "{\"username\":\"admin\",\"password\":\"wrong\"}"
	right := "{\"username\":\"admin\",\"password\":\"" + a.Password + "\"}"
	headers := map[string]string{"X-Edge-Request": "1"}
	for i := 1; i <= 5; i++ {
		w := adminRequest(h, "POST", "/api/auth/login", wrong, nil, headers, peer)
		want := 401
		if i == 5 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	headers["X-Forwarded-For"] = "203.0.113.1"
	if w := adminRequest(h, "POST", "/api/auth/login", right, nil, headers, peer); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("rate limit bypassed")
	}
	if w := adminRequest(h, "POST", "/api/auth/login", right, nil, headers, "127.0.0.2:5555"); w.Code != 200 {
		t.Fatal("unrelated address blocked")
	}
	a.admin.mu.Lock()
	a.admin.attempts["127.0.0.1"] = loginAttempt{failures: 5, until: time.Now().Add(-time.Second)}
	a.admin.mu.Unlock()
	if w := adminRequest(h, "POST", "/api/auth/login", right, nil, headers, peer); w.Code != 200 {
		t.Fatal("lockout did not expire")
	}
	badHost := httptest.NewRequest("GET", "http://rebind.example:8787/login", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, badHost)
	if w.Code != 403 {
		t.Fatal("unexpected Host accepted")
	}
	tls := httptest.NewRequest("POST", "https://127.0.0.1:8787/api/auth/login", strings.NewReader(right))
	tls.Header.Set("X-Edge-Request", "1")
	tls.Header.Set("Origin", "https://127.0.0.1:8787")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, tls)
	if w.Code != 200 || !w.Result().Cookies()[0].Secure {
		t.Fatal("TLS cookie was not secure")
	}
	cli := httptest.NewRequest("GET", "http://127.0.0.1:8787/api/state", nil)
	cli.SetBasicAuth("admin", a.Password)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, cli)
	if w.Code != 200 {
		t.Fatal("API Basic compatibility failed")
	}
	cli.Header.Set("Sec-Fetch-Site", "same-origin")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, cli)
	if w.Code != 401 {
		t.Fatal("cached browser Basic credentials bypassed session")
	}
}
