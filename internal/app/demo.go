package app

import (
	"encoding/base64"
	"time"

	"edge-manager/internal/store"
)

func (a *App) seedDemo() {
	if len(a.store.Snapshot().Accounts) > 0 {
		return
	}
	_ = a.store.Update(func(s *store.State) error {
		s.Settings.Endpoint = "203.0.113.10:51820"
		s.Settings.PublicKey = base64.StdEncoding.EncodeToString(make([]byte, 32))
		s.Accounts = []store.Account{{ID: "demo-zone", Name: "示例 Zone", Zone: "demo-zone"}}
		s.Nodes = []store.Node{{ID: "west", Name: "US West", IP: "203.0.113.20", Target: "west.edge.example.com", TunnelIP: "10.99.0.2", Seen: time.Now(), Applied: "demo"}, {ID: "tokyo", Name: "Tokyo", IP: "203.0.113.21", Target: "tokyo.edge.example.com", TunnelIP: "10.99.0.3", Seen: time.Now(), Applied: "demo"}}
		s.Sites = []store.Site{{ID: "site-demo", Domain: "demo.example.com", Origin: "http://172.18.0.5:8080", Account: "demo-zone", Record: "demo-record", Tunnel: "example.cfargotunnel.com", Nodes: []string{"west", "tokyo"}, Preferred: "west", Health: "/health", GAID: "G-EXAMPLE", GAPath: "/mg", Mode: "auto", Start: "19:30", End: "00:30", Current: "example.cfargotunnel.com", Message: "示例数据", Rate: 200}}
		s.Event("demo.example.com", "本地演示：不调用外部 API")
		return nil
	})
}
