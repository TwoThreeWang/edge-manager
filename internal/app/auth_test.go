package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"edge-manager/internal/auth"
	"edge-manager/internal/cloudflare"
	"edge-manager/internal/node"
	"edge-manager/internal/store"
)

func testAuthApp(t *testing.T, mode string) *App {
	t.Helper()
	st, e := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	a := &App{Panel: auth.Panel{Mode: mode, Password: "testing-strong-password", Listen: "127.0.0.1:8787", Instance: "test-" + mode, Demo: true}, store: st, cf: cloudflare.New()}
	if mode == "server" {
		a.seedDemo()
	} else {
		a.node = &node.Runtime{}
	}
	return a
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

func TestAdminSessionProtection(t *testing.T) {
	a := testAuthApp(t, "server")
	h := a.handler()
	peer := "127.0.0.1:12345"
	request := func(method, path, body string, c *http.Cookie, headers map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := adminRequest(h, method, path, body, c, headers, peer)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	same := map[string]string{"X-Edge-Request": "1", "Origin": "http://127.0.0.1:8787", "Sec-Fetch-Site": "same-origin"}
	clean := map[string]string{"X-Edge-Request": "1"}
	loginBody := "{\"username\":\"admin\",\"password\":\"" + a.Password + "\"}"
	root := request("GET", "/", "", nil, nil, 303)
	if root.Header().Get("Location") != "/login" {
		t.Fatal("missing login redirect")
	}
	page := request("GET", "/login", "", nil, nil, 200)
	if !strings.Contains(page.Body.String(), "loginForm") || !strings.Contains(page.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing login page/security headers")
	}
	for _, p := range []string{"/api/state", "/api/origin-network", "/api/nodes/test/join", "/api/security?view=engine"} {
		request("GET", p, "", nil, nil, 401)
	}
	request("POST", "/api/auth/login", loginBody, nil, nil, 403)
	request("POST", "/api/auth/login", loginBody, nil, map[string]string{"X-Edge-Request": "1", "Origin": "http://evil.example"}, 403)
	request("POST", "/api/auth/login", loginBody+"{}", nil, same, 400)
	res := request("POST", "/api/auth/login", loginBody, nil, same, 200)
	cookie := res.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || len(cookie.Value) != 43 || cookie.Domain != "" {
		t.Fatalf("invalid session cookie: %#v", cookie)
	}
	if strings.Contains(res.Body.String(), cookie.Value) || strings.Contains(res.Body.String(), a.Password) {
		t.Fatal("credentials returned in JSON")
	}
	request("GET", "/", "", cookie, nil, 200)
	request("GET", "/api/state", "", cookie, nil, 200)
	request("POST", "/api/auth/logout", "{}", cookie, nil, 403)
	request("POST", "/api/auth/logout", "{}", cookie, map[string]string{"X-Edge-Request": "1", "Origin": "http://127.0.0.1:9999"}, 403)
	request("GET", "/api/state", "", cookie, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403)
	// Relogin invalidates the prior cookie even if it is replayed.
	rotated := request("POST", "/api/auth/login", loginBody, cookie, same, 200).Result().Cookies()[0]
	if rotated.Value == cookie.Value {
		t.Fatal("session was not rotated")
	}
	request("GET", "/api/state", "", cookie, nil, 401)
	request("GET", "/api/state", "", rotated, nil, 200)
	request("POST", "/api/auth/logout", "{}", rotated, clean, 200)
	request("GET", "/api/state", "", rotated, nil, 401)
	request("GET", "/", "", rotated, nil, 303)
}

func TestPanelListenerAndInstanceIsolation(t *testing.T) {
	cases := []struct {
		mode, listen, ip string
		demo, allowed    bool
	}{
		{"server", "127.0.0.1:8787", "", false, true}, {"server", "0.0.0.0:8787", "", false, false}, {"server", "10.99.0.1:8787", "", false, false}, {"node", "10.99.0.2:8787", "10.99.0.2", false, true}, {"node", "10.99.0.3:8787", "10.99.0.2", false, false}, {"node", "10.99.0.2:8787", "10.99.0.2", true, false}, {"server", "[::1]:8787", "", false, true},
	}
	for _, c := range cases {
		if (auth.ValidatePanelListen(c.mode, c.listen, c.ip, c.demo) == nil) != c.allowed {
			t.Fatal(c)
		}
	}
	a, b := testAuthApp(t, "server"), testAuthApp(t, "node")
	if a.CookieName() == b.CookieName() {
		t.Fatal("cookie names collided")
	}
	// Production admin handlers cannot be used as the WireGuard sync endpoint.
	a.Demo = false
	r := httptest.NewRequest("POST", "http://127.0.0.1:8787/api/node/sync", strings.NewReader("{}"))
	r.Header.Set("X-Edge-Request", "1")
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("sync endpoint exposed", w.Code)
	}
}
