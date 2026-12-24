package pingap

import (
	"strings"
	"testing"
)

func TestMultiSitePingap(t *testing.T) {
	cfg := Config{Sites: []ProxySite{{ID: "first", Domain: "one.example.com", Origin: "http://172.18.0.5:8080", Health: "/health", GAID: "G-FIRST", GAPath: "/mg", Rate: 120, CertToken: "first-token"}, {ID: "second", Domain: "two.example.com", Origin: "http://172.18.0.6:8080", Health: "/health", GAID: "G-SECOND", GAPath: "/metrics", Rate: 200, CertToken: "second-token"}}}
	s, r, e := Render(cfg)
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{`host = "one.example.com"`, `host = "two.example.com"`, `sni = "g-first.fps.goog"`, `sni = "g-second.fps.goog"`, `path = "/mg/"`, `path = "/metrics/"`, `"Host: g-first.fps.goog"`, `first-token`, `second-token`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if len(r) != 2 || r[0] == r[1] {
		t.Fatal(r)
	}
	if strings.Count(s, "[servers.https]") != 1 {
		t.Fatal("more than one HTTPS listener")
	}
}

func TestACMEStatePreserved(t *testing.T) {
	old := []byte(`[certificates.site]
domains = "one.example.com"
tls_cert = "certificate"
tls_key = "private-key"
[storages.lets_encrypt_account]
value = "account"
`)
	generated := []byte(`[basic]
name = "edge"
[certificates.site]
domains = "one.example.com"
acme = "lets_encrypt"
`)
	b, e := MergeState(generated, old)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []string{"certificate", "private-key", "lets_encrypt_account"} {
		if !strings.Contains(string(b), x) {
			t.Fatalf("lost %s", x)
		}
	}
	b, e = MergeState([]byte(strings.ReplaceAll(string(generated), "one.example.com", "different.example.com")), old)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(b), "private-key") {
		t.Fatal("certificate from another domain was copied")
	}
}
