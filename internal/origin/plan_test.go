package origin

import (
	"net/netip"
	"testing"

	"edge-manager/internal/store"
)

func TestFixedOriginAllocation(t *testing.T) {
	subnet, e := ChooseSubnet([]netip.Prefix{netip.MustParsePrefix("10.200.0.0/23")})
	if e != nil || subnet.String() != "10.200.2.0/24" {
		t.Fatal(subnet, e)
	}
	st := store.Defaults()
	inv := DemoInventory(st)
	n := inv.Managed
	n.Used["10.200.0.2"] = "name:other"
	st.Sites = []store.Site{{ID: "old", Origin: "http://10.200.0.3:8080"}}
	req := SiteRequest{Site: store.Site{OriginMode: "managed", OriginKey: "name:sample-app"}, OriginPort: 8080, OriginScheme: "http"}
	if e = Plan(&req, st, inv); e != nil || req.Origin != "http://10.200.0.4:8080" {
		t.Fatal(req, e)
	}
	st.Sites = append(st.Sites, req.Site)
	second := SiteRequest{Site: store.Site{OriginMode: "managed", OriginKey: "name:sample-app"}, OriginPort: 3000, OriginScheme: "http"}
	if e = Plan(&second, st, inv); e != nil || second.FixedIP != "10.200.0.4" {
		t.Fatal(second, e)
	}
	other := SiteRequest{Site: store.Site{OriginMode: "managed", OriginKey: "name:sample-2"}, FixedIP: second.FixedIP, OriginPort: 80, OriginScheme: "http"}
	if e = Plan(&other, st, inv); e == nil {
		t.Fatal("accepted reserved address")
	}
	for _, ip := range []string{"10.200.0.1", "10.200.0.128", "10.200.1.10", "127.0.0.1"} {
		if IsStaticAddress(*n, ip) {
			t.Fatal("accepted", ip)
		}
	}
	fixed := SiteRequest{Site: store.Site{OriginMode: "fixed", OriginKey: "name:existing-app", Network: "existing-origin"}, OriginPort: 80, OriginScheme: "http"}
	if e = Plan(&fixed, st, inv); e != nil || fixed.Origin != "http://10.201.0.10:80" {
		t.Fatal(fixed, e)
	}
	fixed.OriginKey = "name:sample-app"
	fixed.Network = "sample-net"
	if e = Plan(&fixed, st, inv); e == nil {
		t.Fatal("accepted dynamic endpoint as fixed")
	}
}
