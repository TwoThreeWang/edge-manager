package store

import (
	"path/filepath"
	"testing"
)

func TestStoreAndRedaction(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Update(func(st *State) error {
		st.Accounts = append(st.Accounts, Account{ID: "a", Token: "secret", ACMEToken: "cert-secret"})
		st.Nodes = append(st.Nodes, Node{ID: "n", Token: "node-secret"})
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	again, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	st := again.Snapshot()
	if st.Accounts[0].Token != "secret" {
		t.Fatal("lost state")
	}
	pub := st.Public()
	if pub.Accounts[0].Token != "" || pub.Accounts[0].ACMEToken != "" || pub.Nodes[0].Token != "" {
		t.Fatal("secret leakage")
	}
}
