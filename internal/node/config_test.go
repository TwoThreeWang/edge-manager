package node

import (
	"testing"

	"edge-manager/internal/store"
)

func TestConfigForSetsCertGroupAndLabelRevision(t *testing.T) {
	st := store.State{
		Accounts: []store.Account{{ID: "zone-a", Zone: "cf-zone-id", ACMEToken: "cert-secret"}},
		Nodes:    []store.Node{{ID: "n1", Name: "香港节点"}},
		Sites: []store.Site{
			{ID: "s1", Domain: "a.example.com", Origin: "http://172.18.0.5:8080", Account: "zone-a", Nodes: []string{"n1"}, Health: "/health"},
			{ID: "s2", Domain: "b.example.com", Origin: "http://172.18.0.6:8080", Account: "zone-a", Nodes: []string{"n2"}, Health: "/health"},
		},
	}
	cfg := ConfigFor(st, "n1")
	if len(cfg.Sites) != 1 || cfg.Sites[0].CertGroup != "zone-a" || cfg.Sites[0].CertToken != "cert-secret" {
		t.Fatalf("unexpected config: %+v", cfg.Sites)
	}
	if cfg.NodeLabel != "香港节点" {
		t.Fatalf("node label not set from store: %q", cfg.NodeLabel)
	}
	st.Nodes[0].Name = "新加坡节点"
	renamed := ConfigFor(st, "n1")
	if renamed.Revision == cfg.Revision {
		t.Fatal("renaming node did not change config revision")
	}
}
