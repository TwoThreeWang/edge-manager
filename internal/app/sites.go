package app

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"edge-manager/internal/api"
	"edge-manager/internal/cloudflare"
	"edge-manager/internal/host"
	"edge-manager/internal/origin"
	"edge-manager/internal/scheduler"
	"edge-manager/internal/store"
)

func (a *App) saveSite(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	var request origin.SiteRequest
	if e := api.Decode(r, &request); e != nil {
		api.Fail(w, e)
		return
	}
	st := a.store.Snapshot()
	v := request.Site
	if v.OriginMode != "" {
		inventory, err := a.originInventory(r.Context(), st)
		if err != nil {
			api.Fail(w, err)
			return
		}
		if err = origin.Plan(&request, st, inventory); err != nil {
			api.Fail(w, err)
			return
		}
		v = request.Site
	} else {
		v.OriginKey = ""
	}

	old, exists := st.Site(v.ID)
	if v.ID == "" {
		v.ID = store.RandomID()
	} else if !exists {
		api.Fail(w, errors.New("站点不存在"))
		return
	}
	if e := store.NormalizeSite(&v, st); e != nil {
		api.Fail(w, e)
		return
	}
	if v.OriginMode == "" && v.Container != "" && !a.Demo {
		var out host.Result
		if e := a.helper.Call(r.Context(), host.Request{Action: "origins"}, &out); e != nil {
			api.Fail(w, e)
			return
		}
		origin, ok := origin.Resolve(v, out.Origins)
		if !ok {
			api.Fail(w, errors.New("所选源站容器/网络当前不可用"))
			return
		}
		v.Origin = origin
	}
	v.OriginUnavailable = false
	v.OriginError = ""
	ac, _ := st.Account(v.Account)
	if exists && (old.Account != v.Account || old.Domain != v.Domain) {
		api.Fail(w, errors.New("新增站点以更换域名或 DNS Zone"))
		return
	}
	if !a.Demo {
		var rec cloudflare.DNSRecord
		var e error
		if v.Record == "" {
			rec, e = a.cf.Lookup(r.Context(), ac, v.Domain)
		} else {
			rec, e = a.cf.Get(r.Context(), ac, v.Record)
		}
		if e != nil {
			api.Fail(w, e)
			return
		}
		if rec.Type != "CNAME" || !strings.EqualFold(rec.Name, v.Domain) {
			api.Fail(w, errors.New("DNS 记录与站点不匹配"))
			return
		}
		v.Record = rec.ID
		if v.Tunnel == "" && rec.Proxied && strings.HasSuffix(strings.TrimSuffix(rec.Content, "."), ".cfargotunnel.com") {
			v.Tunnel = rec.Content
		}
		v.Current = rec.Content
	} else {
		if v.Record == "" {
			v.Record = "demo-" + v.ID
		}
		if v.Tunnel == "" {
			v.Tunnel = "example.cfargotunnel.com"
		}
		if exists {
			v.Current = old.Current
		} else {
			v.Current = v.Tunnel
		}
	}
	if !store.ValidHost(v.Tunnel) || !strings.HasSuffix(strings.TrimSuffix(v.Tunnel, "."), ".cfargotunnel.com") {
		api.Fail(w, errors.New("请填写原有 Cloudflare Tunnel CNAME"))
		return
	}
	if !a.Demo && ac.ACMEToken == "" {
		api.Fail(w, errors.New("请为该 Zone 配置独立证书 DNS-01 Token"))
		return
	}
	if v.OriginMode == "managed" && !a.Demo {
		if e := a.helper.Call(r.Context(), host.Request{Action: "origin-bind", Binding: &origin.Binding{Key: v.OriginKey, Network: v.Network, IP: origin.IP(v)}}, nil); e != nil {
			api.Fail(w, e)
			return
		}
	}
	v.Updated = time.Now()
	v.Message = "等待节点同步"
	if exists {
		v.Latch = old.Latch
	}
	e := a.store.Update(func(s *store.State) error {
		if exists {
			for i, x := range s.Sites {
				if x.ID == v.ID {
					s.Sites[i] = v
				}
			}
		} else {
			s.Sites = append(s.Sites, v)
		}
		s.Event(v.Domain, "站点配置已保存")
		return nil
	})
	if e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, v)
}

func (a *App) setMode(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	var req struct {
		Mode string `json:"mode"`
		Node string `json:"node"`
	}
	if e := api.Decode(r, &req); e != nil {
		api.Fail(w, e)
		return
	}
	if req.Mode != "cf" && req.Mode != "edge" && req.Mode != "auto" {
		api.Fail(w, errors.New("无效模式"))
		return
	}
	id := r.PathValue("id")
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	e := a.store.Update(func(s *store.State) error {
		for i, x := range s.Sites {
			if x.ID == id {
				if req.Node != "" {
					ok := false
					for _, n := range x.Nodes {
						if n == req.Node {
							ok = true
						}
					}
					if !ok {
						return errors.New("节点不在站点内")
					}
					x.Preferred = req.Node
				}
				x.Mode = req.Mode
				x.Latch = ""
				s.Sites[i] = x
				return nil
			}
		}
		return errors.New("站点不存在")
	})
	if e != nil {
		api.Fail(w, e)
		return
	}
	e = a.reconcile(r.Context(), id, true)
	if e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, map[string]bool{"ok": true})
}

func (a *App) testSite(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	v, ok := a.store.Snapshot().Site(r.PathValue("id"))
	if !ok {
		api.Fail(w, errors.New("站点不存在"))
		return
	}
	var results []map[string]any
	st := a.store.Snapshot()
	for _, id := range v.Nodes {
		n, _ := st.Node(id)
		e := scheduler.Probe(r.Context(), a.Demo, v, n)
		msg := "HTTPS 验证通过"
		if e != nil {
			msg = e.Error()
		}
		results = append(results, map[string]any{"name": n.Name, "ok": e == nil, "message": msg})
	}
	api.Send(w, 200, results)
}

func (a *App) deleteSite(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	id := r.PathValue("id")
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	st := a.store.Snapshot()
	v, ok := st.Site(id)
	if !ok {
		api.Fail(w, errors.New("站点不存在"))
		return
	}
	if !a.Demo {
		ac, ok := st.Account(v.Account)
		if !ok {
			api.Fail(w, errors.New("DNS Zone 不存在"))
			return
		}
		rec, e := a.cf.Get(r.Context(), ac, v.Record)
		if e != nil {
			api.Fail(w, e)
			return
		}
		if !rec.Proxied || !strings.EqualFold(rec.Content, v.Tunnel) {
			api.Fail(w, errors.New("请先切回 Cloudflare Tunnel，再移除站点"))
			return
		}
	}
	if e := a.store.Update(func(s *store.State) error {
		for i, x := range s.Sites {
			if x.ID == id {
				s.Sites = append(s.Sites[:i], s.Sites[i+1:]...)
				return nil
			}
		}
		return nil
	}); e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, map[string]bool{"ok": true})
}
