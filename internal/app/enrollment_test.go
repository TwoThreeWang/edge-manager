package app

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"edge-manager/internal/auth"
	"edge-manager/internal/cloudflare"
	"edge-manager/internal/store"
)

func TestJoinDownloadResetAndConsume(t *testing.T) {
	st, e := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	a := App{Panel: auth.Panel{Mode: "server", Demo: true}, store: st, cf: cloudflare.New()}
	a.seedDemo()
	h := a.handler()
	request := func(method, path, body, token string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Edge-Request", "1")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var j store.Join
	if e = json.Unmarshal(request("POST", "/api/nodes", `{"name":"new","ip":"203.0.113.99","target":"new.edge.example.com","dns_account":"demo-zone"}`, "", 201), &j); e != nil {
		t.Fatal(e)
	}
	path := "/api/nodes/" + j.ID + "/join"
	var copyJoin store.Join
	if e = json.Unmarshal(request("GET", path, "", "", 200), &copyJoin); e != nil || copyJoin != j {
		t.Fatal("download differs")
	}
	public := string(request("GET", "/api/state", "", "", 200))
	if strings.Contains(public, j.PrivateKey) || strings.Contains(public, j.PSK) || strings.Contains(public, j.Token) || !strings.Contains(public, `"join_available":true`) {
		t.Fatal("secret leakage or missing availability")
	}
	// Older pending node lacks retained enrollment; reset it without a private key backup.
	if e = st.Update(func(s *store.State) error {
		for i, n := range s.Nodes {
			if n.ID == j.ID {
				s.Nodes[i].Enrollment = nil
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	request("GET", path, "", "", 400)
	var rotated store.Join
	if e = json.Unmarshal(request("POST", path+"/reset", "{}", "", 200), &rotated); e != nil || rotated.ID != j.ID || rotated.IP != j.IP || rotated.Token == j.Token || rotated.PrivateKey == j.PrivateKey {
		t.Fatal("did not rotate")
	}
	body := `{"id":"` + j.ID + `","applied":""}`
	request("POST", "/api/node/sync", body, j.Token, 401)
	request("POST", "/api/node/sync", body, rotated.Token, 200)
	request("GET", path, "", "", 400)
	request("POST", path+"/reset", "{}", "", 400)
	n, _ := st.Snapshot().Node(j.ID)
	if n.Enrollment != nil || n.Seen.IsZero() {
		t.Fatal("pending key not cleared after sync")
	}
}
