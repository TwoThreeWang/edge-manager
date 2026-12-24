package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"edge-manager/internal/api"
	"edge-manager/internal/auth"
	"edge-manager/internal/host"
	"edge-manager/internal/node"
	"edge-manager/internal/pingap"
	"edge-manager/internal/store"
)

func (a *App) syncNode(w http.ResponseWriter, r *http.Request) {
	if a.Mode != "server" || r.Method != "POST" {
		http.Error(w, "not found", 404)
		return
	}
	var v node.SyncReport
	if e := api.Decode(r, &v); e != nil {
		api.Fail(w, e)
		return
	}
	a.nodeMu.Lock()
	defer a.nodeMu.Unlock()
	st := a.store.Snapshot()
	peer, ok := st.Node(v.ID)
	if !ok || peer.Disabled || peer.Token == "" || !auth.SecretEqual(r.Header.Get("Authorization"), "Bearer "+peer.Token) {
		http.Error(w, "unauthorized", 401)
		return
	}
	if !a.Demo {
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if ip != peer.TunnelIP {
			http.Error(w, "node sync requires WireGuard address", 403)
			return
		}
	}
	cfg := node.ConfigFor(st, v.ID)
	if !a.Demo && (v.Applied != cfg.Revision || time.Since(peer.Seen) > 2*time.Minute) {
		if e := a.authorizeNode(r.Context(), st, peer, cfg); e != nil {
			api.Fail(w, e)
			return
		}
	}
	e := a.store.Update(func(s *store.State) error {
		for i, n := range s.Nodes {
			if n.ID == v.ID {
				s.Nodes[i].Seen = time.Now()
				s.Nodes[i].Enrollment = nil
				s.Nodes[i].Applied = v.Applied
				s.Nodes[i].Error = v.Error
				return nil
			}
		}
		return errors.New("node missing")
	})
	if e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, cfg)
}

func (a *App) authorizeNode(ctx context.Context, st store.State, n store.Node, cfg pingap.Config) error {
	u, e := url.Parse(st.Settings.SyncURL)
	if e != nil {
		return e
	}
	if net.ParseIP(u.Hostname()) == nil || u.Port() == "" {
		return errors.New("同步地址必须是 WireGuard IP 和显式端口")
	}
	targets := []string{net.JoinHostPort(u.Hostname(), u.Port())}
	for _, s := range cfg.Sites {
		u, e := url.Parse(s.Origin)
		if e != nil {
			return e
		}
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		targets = append(targets, net.JoinHostPort(u.Hostname(), port))
	}
	return a.helper.Call(ctx, host.Request{Action: "authorize", Interface: st.Settings.Interface, Address: n.TunnelIP, Routes: targets}, nil)
}
