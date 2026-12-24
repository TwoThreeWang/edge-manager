package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"

	"edge-manager/internal/api"
	"edge-manager/internal/host"
	"edge-manager/internal/node"
	"edge-manager/internal/pingap"
	"edge-manager/internal/store"
)

func (a *App) addNode(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	var n store.Node
	if e := api.Decode(r, &n); e != nil {
		api.Fail(w, e)
		return
	}
	if strings.TrimSpace(n.Name) == "" || net.ParseIP(n.IP) == nil || !store.ValidHost(n.Target) || net.ParseIP(n.IP).To4() == nil {
		api.Fail(w, errors.New("名称、IPv4 公网 IP、灰云目标域名必填"))
		return
	}
	n = store.Node{Name: strings.TrimSpace(n.Name), IP: n.IP, Target: n.Target, DNSAccount: n.DNSAccount}
	st := a.store.Snapshot()
	if st.Settings.Endpoint == "" || st.Settings.PublicKey == "" {
		api.Fail(w, errors.New("先配置源站 WireGuard 设置"))
		return
	}
	_, cidr, e := net.ParseCIDR(st.Settings.WGAddress)
	if e != nil {
		api.Fail(w, e)
		return
	}
	base, _, _ := net.ParseCIDR(st.Settings.WGAddress)
	for _, x := range st.Nodes {
		if x.Target == n.Target || x.IP == n.IP {
			api.Fail(w, errors.New("节点 IP 或辅助域名已存在"))
			return
		}
	}
	usedExisting := map[string]bool{}
	if !a.Demo {
		var out host.Result
		if e := a.helper.Call(r.Context(), host.Request{Action: "wg-peers", Interface: st.Settings.Interface}, &out); e != nil {
			api.Fail(w, e)
			return
		}
		for _, line := range strings.Split(out.Output, "\n") {
			for _, field := range strings.Fields(line) {
				if p, _, e := net.ParseCIDR(strings.TrimSuffix(field, ",")); e == nil {
					usedExisting[p.String()] = true
				}
			}
		}
	}
	var ip net.IP
	for x := 2; x < 255; x++ {
		v := append(net.IP(nil), cidr.IP.To4()...)
		v[3] = byte(x)
		if !cidr.Contains(v) || v.Equal(base) {
			continue
		}
		used := false
		for _, p := range st.Nodes {
			if p.TunnelIP == v.String() {
				used = true
			}
		}
		if !used && !usedExisting[v.String()] {
			ip = v
			break
		}
	}
	if ip == nil {
		api.Fail(w, errors.New("WireGuard 网段没有可用地址（首版 /24）"))
		return
	}
	n.ID = store.RandomID()
	n.TunnelIP = ip.String()
	j, e := node.NewJoin(st, &n)
	if e != nil {
		api.Fail(w, e)
		return
	}
	psk := j.PSK
	n.Enrollment = &j
	if !a.Demo {
		ac, ok := st.Account(n.DNSAccount)
		if !ok {
			api.Fail(w, errors.New("请选择辅助域名的 Cloudflare Zone"))
			return
		}
		if e = a.cf.EnsureEdgeRecord(r.Context(), ac, n); e != nil {
			api.Fail(w, e)
			return
		}
		var out host.Result
		if e = a.helper.Call(r.Context(), host.Request{Action: "peer-add", Interface: st.Settings.Interface, PublicKey: n.PublicKey, Address: n.TunnelIP, PSK: psk}, &out); e != nil {
			api.Fail(w, e)
			return
		}
		if e = a.authorizeNode(r.Context(), st, n, pingap.Config{}); e != nil {
			_ = a.helper.Call(context.Background(), host.Request{Action: "peer-remove", Interface: st.Settings.Interface, PublicKey: n.PublicKey}, nil)
			api.Fail(w, e)
			return
		}
	}
	if e = a.store.Update(func(s *store.State) error {
		s.Nodes = append(s.Nodes, n)
		s.Event("", "添加节点 "+n.Name)
		return nil
	}); e != nil {
		if !a.Demo {
			_ = a.helper.Call(context.Background(), host.Request{Action: "peer-remove", Interface: st.Settings.Interface, PublicKey: n.PublicKey}, nil)
		}
		api.Fail(w, e)
		return
	}
	api.Send(w, 201, j)
}

func (a *App) disableNode(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	id := r.PathValue("id")
	e := a.store.Update(func(s *store.State) error {
		for i, n := range s.Nodes {
			if n.ID == id {
				for _, site := range s.Sites {
					if site.Current == n.Target {
						return errors.New("先切回 Tunnel 或其他节点")
					}
				}
				s.Nodes[i].Disabled = !n.Disabled
				return nil
			}
		}
		return errors.New("节点不存在")
	})
	if e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, map[string]bool{"ok": true})
}

func (a *App) removeNode(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	id := r.PathValue("id")
	st := a.store.Snapshot()
	n, ok := st.Node(id)
	if !ok {
		api.Fail(w, errors.New("节点不存在"))
		return
	}
	if !n.Disabled {
		api.Fail(w, errors.New("先停用节点"))
		return
	}
	for _, s := range st.Sites {
		for _, nodeID := range s.Nodes {
			if nodeID == id {
				api.Fail(w, errors.New("请先从所有网站解除该节点分配"))
				return
			}
		}
	}
	if !a.Demo {
		if e := a.helper.Call(r.Context(), host.Request{Action: "peer-remove", Interface: st.Settings.Interface, PublicKey: n.PublicKey}, nil); e != nil {
			api.Fail(w, e)
			return
		}
		if e := a.helper.Call(r.Context(), host.Request{Action: "revoke", Interface: st.Settings.Interface, Address: n.TunnelIP}, nil); e != nil {
			api.Fail(w, e)
			return
		}
	}
	if e := a.store.Update(func(st *store.State) error {
		for i, x := range st.Nodes {
			if x.ID == id {
				st.Nodes = append(st.Nodes[:i], st.Nodes[i+1:]...)
				st.Event("", "节点已退役："+n.Name)
				break
			}
		}
		return nil
	}); e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, map[string]bool{"ok": true})
}
