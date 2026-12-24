package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"edge-manager/internal/store"
)

func TestCFPatchIdempotentAndScoped(t *testing.T) {
	record := DNSRecord{"rec", "CNAME", "app.example.com", "id.cfargotunnel.com", true, 1}
	patches := 0
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zones/zone1/dns_records/rec" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(403)
			return
		}
		if r.Method == "PATCH" {
			patches++
			var p map[string]any
			if e := json.NewDecoder(r.Body).Decode(&p); e != nil {
				t.Error(e)
			}
			record.Content = p["content"].(string)
			record.Proxied = p["proxied"].(bool)
			record.TTL = int(p["ttl"].(float64))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": record})
	}))
	defer h.Close()
	cf := Client{h.URL, h.Client()}
	s := store.Site{Domain: "app.example.com", Record: "rec"}
	a := store.Account{Zone: "zone1", Token: "test-token"}
	for i := 0; i < 2; i++ {
		if _, e := cf.SwitchRecord(context.Background(), a, s, "west.edge.example.com", false); e != nil {
			t.Fatal(e)
		}
	}
	if patches != 1 || record.TTL != 60 || record.Proxied {
		t.Fatalf("bad transition %+v, patches %d", record, patches)
	}
	s.Domain = "other.example.com"
	if _, e := cf.SwitchRecord(context.Background(), a, s, "id.cfargotunnel.com", true); e == nil {
		t.Fatal("wrong record accepted")
	}
	if patches != 1 {
		t.Fatal("unexpected write")
	}
}
