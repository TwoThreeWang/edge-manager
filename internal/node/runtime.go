package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"edge-manager/internal/host"
	"edge-manager/internal/pingap"
	"edge-manager/internal/security"
	"edge-manager/internal/store"
)

type Runtime struct {
	preview   *security.Data
	mu        sync.Mutex
	Join      store.Join
	cfg       pingap.Config
	lastError string
	helper    *host.Helper
	data      string
	demo      bool
	host      host.Result
}

func Open(join, data string, h *host.Helper, demo bool) (*Runtime, error) {
	n := &Runtime{helper: h, data: data, demo: demo}
	if demo {
		n.Join.Name = "Sample node"
		n.Join.IP = "10.99.0.2"
		n.cfg = pingap.Config{Revision: "demo", Sites: []pingap.ProxySite{{ID: "example", Domain: "demo.example.com", Origin: "http://172.18.0.5:8080", GAID: "G-EXAMPLE", GAPath: "/mg", Rate: 200}}}
		return n, nil
	}
	if join == "" {
		return nil, errors.New("node requires --join file")
	}
	b, e := os.ReadFile(join)
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &n.Join); e != nil {
		return nil, e
	}
	if n.Join.ID == "" || n.Join.Token == "" || n.Join.ServerURL == "" {
		return nil, errors.New("invalid enrollment")
	}
	if b, e = os.ReadFile(filepath.Join(data, "node-applied.json")); e == nil {
		_ = json.Unmarshal(b, &n.cfg)
	}
	return n, nil
}

func (n *Runtime) View() map[string]any {
	n.mu.Lock()
	defer n.mu.Unlock()
	sites := append([]pingap.ProxySite(nil), n.cfg.Sites...)
	for i := range sites {
		sites[i].CertToken = ""
	}
	return map[string]any{"mode": "node", "demo": n.demo, "name": n.Join.Name, "ip": n.Join.IP, "sites": sites, "applied": n.cfg.Revision, "error": n.lastError, "host": n.host}
}

func (n *Runtime) Run(ctx context.Context) {
	if n.demo {
		return
	}
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		n.poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (n *Runtime) poll(ctx context.Context) {
	// Keep local component status current even while the source is unreachable.
	var status host.Result
	statusErr := n.helper.Call(ctx, host.Request{Action: "status"}, &status)
	n.mu.Lock()
	n.host = status
	report := SyncReport{n.Join.ID, n.cfg.Revision, n.lastError}
	n.mu.Unlock()
	b, _ := json.Marshal(report)
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(n.Join.ServerURL, "/")+"/api/node/sync", bytes.NewReader(b))
	if e != nil {
		n.setError(e)
		return
	}
	req.Header.Set("Authorization", "Bearer "+n.Join.Token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 10 * time.Second}
	res, e := client.Do(req)
	if e != nil {
		n.setError(e)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		n.setError(fmt.Errorf("管理端同步 HTTP %d", res.StatusCode))
		return
	}
	var cfg pingap.Config
	if e = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&cfg); e != nil {
		n.setError(e)
		return
	}
	if statusErr != nil {
		n.setError(statusErr)
		return
	}
	current := report.Applied
	if cfg.Revision == current && status.Services["pingap"] == "active" && status.Services["crowdsec"] == "active" && status.Services["crowdsec-firewall-bouncer"] == "active" {
		n.setError(nil)
		return
	}
	if cfg.NodeLabel == "" {
		cfg.NodeLabel = n.Join.Name
	}
	config, routes, e := pingap.Render(cfg)
	if e != nil {
		n.setError(e)
		return
	}
	if e = n.helper.Call(ctx, host.Request{Action: "apply-node", Config: config, Routes: routes}, nil); e != nil {
		n.setError(e)
		return
	}
	b, _ = json.Marshal(cfg)
	if e = store.WriteAtomic(filepath.Join(n.data, "node-applied.json"), b, 0600); e != nil {
		n.setError(e)
		return
	}
	n.mu.Lock()
	n.cfg = cfg
	n.lastError = ""
	n.mu.Unlock()
}

func (n *Runtime) setError(e error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.lastError = ""
	if e != nil {
		n.lastError = e.Error()
	}
}
