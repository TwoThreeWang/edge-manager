package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"edge-manager/internal/api"
	"edge-manager/internal/host"
	"edge-manager/internal/node"
	"edge-manager/internal/pingap"
	"edge-manager/internal/store"
)

func (a *App) downloadJoin(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	a.nodeMu.Lock()
	defer a.nodeMu.Unlock()
	n, ok := a.store.Snapshot().Node(r.PathValue("id"))
	if !ok || n.Disabled || !n.Seen.IsZero() || n.Enrollment == nil {
		api.Fail(w, errors.New("加入配置已不可下载。未接入的节点可重置加入配置"))
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="node-join.json"`)
	api.Send(w, 200, n.Enrollment)
}

// A lost enrollment may be rotated only before the node first authenticated.
// A failed rotation is retryable even if the old peer has already been removed.
func (a *App) resetJoin(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	a.nodeMu.Lock()
	defer a.nodeMu.Unlock()
	st := a.store.Snapshot()
	n, ok := st.Node(r.PathValue("id"))
	if !ok || n.Disabled || !n.Seen.IsZero() {
		api.Fail(w, errors.New("仅启用且从未接入的节点可以重置加入配置"))
		return
	}
	for _, s := range st.Sites {
		if s.Current != "" && strings.EqualFold(strings.TrimSuffix(s.Current, "."), strings.TrimSuffix(n.Target, ".")) {
			api.Fail(w, errors.New("先切回 Cloudflare 或其他节点，再重置加入配置"))
			return
		}
	}
	old := n
	j, e := node.NewJoin(st, &n)
	if e != nil {
		api.Fail(w, e)
		return
	}
	n.Enrollment = &j
	if !a.Demo {
		if e = a.store.Update(func(next *store.State) error {
			for i, x := range next.Nodes {
				if x.ID == old.ID {
					next.Nodes[i].Enrollment = nil
					next.Nodes[i].Token = store.RandomID() + store.RandomID()
					return nil
				}
			}
			return errors.New("节点不存在")
		}); e != nil {
			api.Fail(w, e)
			return
		}
		// Revoke the old WireGuard identity before issuing another key for the same /32.
		if e = a.helper.Call(r.Context(), host.Request{Action: "peer-remove", Interface: st.Settings.Interface, PublicKey: old.PublicKey}, nil); e != nil {
			api.Fail(w, e)
			return
		}
		if e = a.helper.Call(r.Context(), host.Request{Action: "peer-add", Interface: st.Settings.Interface, PublicKey: n.PublicKey, Address: n.TunnelIP, PSK: j.PSK}, nil); e != nil {
			api.Fail(w, e)
			return
		}
		if e = a.authorizeNode(r.Context(), st, n, pingap.Config{}); e != nil {
			_ = a.helper.Call(context.Background(), host.Request{Action: "peer-remove", Interface: st.Settings.Interface, PublicKey: n.PublicKey}, nil)
			api.Fail(w, e)
			return
		}
	}
	e = a.store.Update(func(next *store.State) error {
		for i, x := range next.Nodes {
			if x.ID == n.ID {
				next.Nodes[i] = n
				next.Event("", "重置节点加入配置 "+n.Name)
				return nil
			}
		}
		return errors.New("节点不存在")
	})
	if e != nil {
		if !a.Demo {
			_ = a.helper.Call(context.Background(), host.Request{Action: "peer-remove", Interface: st.Settings.Interface, PublicKey: n.PublicKey}, nil)
		}
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, j)
}
