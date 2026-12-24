package app

import (
	"net/http/httptest"
	"strings"
	"testing"

	"edge-manager/internal/auth"
	"edge-manager/internal/node"
)

func TestSecurityHTTP(t *testing.T) {
	a := &App{Panel: auth.Panel{Mode: "node", Demo: true, Password: "test-password"}, node: &node.Runtime{}}
	handler := a.handler()
	request := func(view, body string, auth, header bool, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/security"+view, strings.NewReader(body))
		if auth {
			r.SetBasicAuth("admin", a.Password)
		}
		if header {
			r.Header.Set("X-Edge-Request", "1")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %d expected %d: %s", view, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	request("?view=engine", "", false, false, 401)
	request("/ban", `{"ip":"203.0.113.98"}`, true, false, 403)
	request("?view=../../etc/shadow", "", true, false, 400)
	for _, view := range []string{"alerts", "decisions", "engine", "bouncer", "metrics", "access", "policy", "allow"} {
		request("?view="+view, "", true, false, 200)
	}
	for _, body := range []string{`{"ip":"127.0.0.1"}`, `{"ip":"192.0.2.1"}`, `{"ip":"10.99.0.1"}`, `{"ip":"::ffff:10.1.1.1"}`, `{"ip":"::1"}`, `{"ip":"1.2.3.4","duration":"2h; echo"}`, `{"ip":"203.0.113.3","command":"anything"}`} {
		request("/ban", body, true, true, 400)
	}
	request("/policy", `{"duration":"24h","ip":"bad"}`, true, true, 400)
	request("/policy", `{"duration":"24h"}`, true, true, 200)
	if !strings.Contains(request("?view=policy", "", true, true, 200), "24h") {
		t.Fatal("policy not saved")
	}
	body := `{"ip":"203.0.113.98","duration":"24h"}`
	request("/ban", body, true, true, 200)
	if !strings.Contains(request("?view=decisions", "", true, true, 200), "203.0.113.98") {
		t.Fatal("missing ban")
	}
	request("/ban", `{"ip":"203.0.113.98","remove":true}`, true, true, 200)
	if strings.Contains(request("?view=decisions", "", true, true, 200), "203.0.113.98") {
		t.Fatal("unban failed")
	}
	request("/allow", body, true, true, 200)
	request("/ban", body, true, true, 400)
	request("/revoke", body, true, true, 200)
	request("/ban", body, true, true, 200)
	a.Mode = "server"
	request("?view=engine", "", true, false, 403)
	request("/policy", `{"duration":"1h"}`, true, true, 403)
}
