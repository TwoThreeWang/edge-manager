package pingap

import (
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestWildcardCertAndDiskCache(t *testing.T) {
	cfg := Config{NodeLabel: "US-West-1", Sites: []ProxySite{
		{ID: "one", Domain: "one.example.com", Origin: "http://172.18.0.5:8080", Health: "/health", Rate: 100, CachePaths: []string{"/assets/"}, CertToken: "tok-1", CertGroup: "zone-a"},
		{ID: "two", Domain: "two.example.com", Origin: "http://172.18.0.6:8080", Health: "/health", CertToken: "tok-1", CertGroup: "zone-a"},
	}}
	out, _, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`domains = "*.example.com,example.com"`,
		`directory = "/opt/pingap/cache?max_size=4096mb&inactive=30d"`,
		`check_cache_control = true`,
		`X-Edge-Node: US-West-1`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in generated config", want)
		}
	}
	if strings.Count(out, "[certificates.") != 1 || strings.Count(out, "tok-1") != 1 {
		t.Fatalf("expected one shared wildcard certificate:\n%s", out)
	}
	if strings.Contains(out, "memory://") || strings.Contains(out, "cache_max_size") {
		t.Fatal("memory cache should not be rendered")
	}

	// Adding another subdomain in the same zone must not change the cert domains,
	// so MergeState can keep the already-issued certificate and account.
	cfg.Sites = append(cfg.Sites, ProxySite{ID: "three", Domain: "three.example.com", Origin: "http://172.18.0.7:8080", Health: "/health", CertToken: "tok-1", CertGroup: "zone-a"})
	next, _, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var previous map[string]any
	if err := toml.Unmarshal([]byte(out), &previous); err != nil {
		t.Fatal(err)
	}
	for _, v := range previous["certificates"].(map[string]any) {
		entry := v.(map[string]any)
		entry["tls_cert"] = "CERT-DATA"
		entry["tls_key"] = "KEY-DATA"
	}
	mergedOld, err := toml.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := MergeState([]byte(next), mergedOld)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(merged), "CERT-DATA") || !strings.Contains(string(merged), "KEY-DATA") {
		t.Fatal("adding a subdomain dropped the existing wildcard certificate")
	}
}

func TestWildcardBaseBoundaries(t *testing.T) {
	cases := []struct {
		domain string
		root   string
		ok     bool
	}{
		{"example.com", "example.com", true},
		{"www.example.com", "example.com", true},
		{"a.b.example.com", "", false},
		{"app.example.co.uk", "example.co.uk", true},
		{"a.b.example.co.uk", "", false},
		{"shop.example.com.br", "example.com.br", true},
		{"shop.example.co.za", "example.co.za", true},
		{"shop.example.co.in", "example.co.in", true},
		{"shop.example.net.tw", "example.net.tw", true},
		{"a.b.example.com.br", "", false},
		{"zhulink.vip", "zhulink.vip", true},
	}
	for _, tc := range cases {
		root, ok := wildcardBase(tc.domain)
		if root != tc.root || ok != tc.ok {
			t.Fatalf("wildcardBase(%q) = %q,%v want %q,%v", tc.domain, root, ok, tc.root, tc.ok)
		}
	}
	out, _, err := Render(Config{Sites: []ProxySite{
		{ID: "deep", Domain: "a.b.example.com", Origin: "http://10.0.0.2:80", Health: "/health", CertToken: "tok", CertGroup: "z"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `domains = "a.b.example.com"`) || strings.Contains(out, `*.example.com`) {
		t.Fatalf("deep subdomain must not use a non-covering wildcard:\n%s", out)
	}
	brOut, _, err := Render(Config{Sites: []ProxySite{
		{ID: "br", Domain: "shop.example.com.br", Origin: "http://10.0.0.2:80", Health: "/health", CertToken: "tok", CertGroup: "z-br"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brOut, `domains = "*.example.com.br,example.com.br"`) || strings.Contains(brOut, `*.com.br`) {
		t.Fatalf("must never request a public suffix wildcard:\n%s", brOut)
	}
}

func TestEdgeNodeLabelAndCacheValidation(t *testing.T) {
	out, _, err := Render(Config{NodeLabel: "west\n\"injected\"", Sites: []ProxySite{
		{ID: "one", Domain: "one.example.com", Origin: "http://172.18.0.5:8080", Health: "/health", CertToken: "tok"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\ninjected") || !strings.Contains(out, `X-Edge-Node: west%0A%22injected%22`) {
		t.Fatalf("label was not safely encoded:\n%s", out)
	}
	hk := nodeHeaderLabel("香港节点")
	jp := nodeHeaderLabel("日本节点")
	if hk == jp {
		t.Fatalf("chinese labels collapsed to the same value: %q vs %q", hk, jp)
	}
	for _, s := range []string{hk, jp, nodeHeaderLabel("美国-1")} {
		for i := 0; i < len(s); i++ {
			if s[i] < 0x21 || s[i] > 0x7e {
				t.Fatalf("header label contains non-printable/non-ASCII byte: %q", s)
			}
		}
	}
	if _, _, err := Render(Config{Sites: []ProxySite{
		{ID: "bad", Domain: "one.example.com", Origin: "http://172.18.0.5:8080", Health: "/health", CertToken: "tok", CachePaths: []string{"/"}},
	}}); err == nil {
		t.Fatal("root path cache must still be rejected")
	}
}
