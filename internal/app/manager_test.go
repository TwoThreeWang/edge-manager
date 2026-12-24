package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"edge-manager/internal/auth"
	"edge-manager/internal/cloudflare"
	"edge-manager/internal/node"
	"edge-manager/internal/origin"
	"edge-manager/internal/store"
)

func TestDemoWebsiteCRUD(t *testing.T) {
	st, e := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	a := App{Panel: auth.Panel{Mode: "server", Demo: true}, store: st, cf: cloudflare.New()}
	a.seedDemo()
	server := httptest.NewServer(a.handler())
	defer server.Close()
	v := store.Site{Domain: "second.example.com", Origin: "http://172.18.0.8:8080", Account: "demo-zone", Nodes: []string{"west"}, Preferred: "west", Health: "/health", GAID: "G-SECOND", GAPath: "/mg", Mode: "auto"}
	b, _ := json.Marshal(v)
	req, _ := http.NewRequest("POST", server.URL+"/api/sites", strings.NewReader(string(b)))
	req.Header.Set("X-Edge-Request", "1")
	res, e := server.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		t.Fatalf("status %d %v", res.StatusCode, m)
	}
	var saved store.Site
	_ = json.NewDecoder(res.Body).Decode(&saved)
	if len(st.Snapshot().Sites) != 2 {
		t.Fatal("second site not persisted")
	}
	req, _ = http.NewRequest("POST", server.URL+"/api/sites/"+saved.ID+"/mode", strings.NewReader(`{"mode":"edge","node":"west"}`))
	req.Header.Set("X-Edge-Request", "1")
	res2, e := server.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res2.Body.Close()
	x, _ := st.Snapshot().Site(saved.ID)
	if res2.StatusCode != 200 || x.Current != "west.edge.example.com" {
		t.Fatalf("switch failed: %v %d", x, res2.StatusCode)
	}
}

func TestNodeConfigIsolationAndOriginTracking(t *testing.T) {
	st := store.Defaults()
	st.Accounts = []store.Account{{ID: "first-zone", Token: "dns-secret", ACMEToken: "cert-a"}, {ID: "second-zone", Token: "other-secret", ACMEToken: "cert-b"}}
	st.Sites = []store.Site{{ID: "a", Domain: "a.example.com", Origin: "http://172.18.0.5:8080", Container: "web", Network: "apps", Account: "first-zone", Nodes: []string{"west"}}, {ID: "b", Domain: "b.example.com", Origin: "http://172.18.0.6:80", Account: "second-zone", Nodes: []string{"tokyo"}}}
	config := node.ConfigFor(st, "west")
	if len(config.Sites) != 1 || config.Sites[0].CertToken != "cert-a" {
		t.Fatal("wrong node configuration")
	}
	b, _ := json.Marshal(config)
	if strings.Contains(string(b), "dns-secret") || strings.Contains(string(b), "cert-b") {
		t.Fatal("credential leaked across node")
	}
	got, ok := origin.Resolve(st.Sites[0], []origin.Choice{{Container: "web", Network: "apps", IP: "172.18.0.12"}})
	if !ok || got != "http://172.18.0.12:8080" {
		t.Fatal(got, ok)
	}
	st.Sites[0].OriginUnavailable = true
	if len(node.ConfigFor(st, "west").Sites) != 0 {
		t.Fatal("unavailable origin still routed")
	}
}
