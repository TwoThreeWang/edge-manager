package app

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"edge-manager/internal/host"
	"edge-manager/internal/node"
	"edge-manager/internal/origin"
	"edge-manager/internal/scheduler"
	"edge-manager/internal/store"
)

func (a *App) scheduler(ctx context.Context) {
	if a.Demo {
		return
	}
	scheduleTick := time.NewTicker(2 * time.Minute)
	originTick := time.NewTicker(15 * time.Second)
	defer scheduleTick.Stop()
	defer originTick.Stop()
	all := true
	for {
		a.routeMu.Lock()
		changed := a.refreshOrigins(ctx)
		a.routeMu.Unlock()
		if all {
			for _, s := range a.store.Snapshot().Sites {
				a.routeMu.Lock()
				_ = a.reconcile(ctx, s.ID, false)
				a.routeMu.Unlock()
			}
		} else {
			for _, id := range changed {
				a.routeMu.Lock()
				_ = a.reconcile(ctx, id, false)
				a.routeMu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-scheduleTick.C:
			all = true
		case <-originTick.C:
			all = false
		}
	}
}

// A managed binding never follows a changed IP. It restores the reserved address
// on a uniquely identified replacement container, or marks the origin unavailable.
func (a *App) checkFixedOrigin(ctx context.Context, s store.Site, inv origin.Inventory) (string, error) {
	c, e := origin.FindContainer(inv, s.OriginKey)
	if e != nil {
		return "", e
	}
	ip := origin.IP(s)
	if s.OriginMode == "managed" {
		network := inv.Managed
		if network == nil || network.Name != s.Network || !origin.IsStaticAddress(*network, ip) {
			return c.Name, errors.New("专用回源网络或固定 IP 不匹配")
		}
		if owner := network.Used[ip]; owner != "" && owner != s.OriginKey {
			return c.Name, errors.New("固定 IP 已被其他容器占用")
		}
	}
	current, ok := origin.FindAttachment(c, s.Network)
	if ok {
		if current.IP != ip || !current.Static {
			return c.Name, errors.New("容器固定 IP 与网站配置不一致")
		}
		return c.Name, nil
	}
	if s.OriginMode != "managed" {
		return c.Name, errors.New("已有固定网络未接入，请恢复业务容器的原网络配置")
	}
	e = a.helper.Call(ctx, host.Request{Action: "origin-bind", Binding: &origin.Binding{Key: s.OriginKey, Network: s.Network, IP: ip}}, nil)
	return c.Name, e
}

func (a *App) refreshOrigins(ctx context.Context) []string {
	st := a.store.Snapshot()
	fixed, dynamic := false, false
	for _, s := range st.Sites {
		if s.OriginMode != "" {
			fixed = true
		} else if s.Container != "" {
			dynamic = true
		}
	}
	if !fixed && !dynamic {
		return nil
	}
	var inv origin.Inventory
	var inventoryErr error
	if fixed {
		inv, inventoryErr = a.originInventory(ctx, st)
	}
	var legacy host.Result
	var legacyErr error
	if dynamic {
		legacyErr = a.helper.Call(ctx, host.Request{Action: "origins"}, &legacy)
	}
	updates := map[string]store.Site{}
	changed := []string{}
	affected := map[string]bool{}
	for _, s := range st.Sites {
		old := s
		if s.OriginMode != "" {
			err := inventoryErr
			if err == nil {
				var name string
				name, err = a.checkFixedOrigin(ctx, s, inv)
				if name != "" {
					s.Container = name
				}
			}
			s.OriginUnavailable = err != nil
			s.OriginError = ""
			if err != nil {
				s.OriginError = err.Error()
			}
		} else if s.Container != "" && legacyErr == nil {
			origin, ok := origin.Resolve(s, legacy.Origins)
			s.OriginUnavailable = !ok
			s.OriginError = ""
			if ok {
				s.Origin = origin
			} else {
				s.OriginError = "关联容器当前未运行"
			}
		}
		if s.Origin != old.Origin || s.OriginUnavailable != old.OriginUnavailable || s.OriginError != old.OriginError || s.Container != old.Container {
			updates[s.ID] = s
			if s.Origin != old.Origin || s.OriginUnavailable != old.OriginUnavailable {
				changed = append(changed, s.ID)
				for _, id := range s.Nodes {
					affected[id] = true
				}
			}
		}
	}
	if len(updates) == 0 {
		return nil
	}
	// Serialize authorization with node sync so an unavailable address is removed
	// from the remote peer's allowed destinations as soon as the change is recorded.
	a.nodeMu.Lock()
	defer a.nodeMu.Unlock()
	if e := a.store.Update(func(next *store.State) error {
		for i, s := range next.Sites {
			v, ok := updates[s.ID]
			if !ok {
				continue
			}
			next.Sites[i] = v
			if v.OriginUnavailable != s.OriginUnavailable || v.Origin != s.Origin {
				message := "容器回源地址已确认"
				if v.OriginUnavailable {
					message = "回源不可用：" + v.OriginError
				}
				next.Event(v.Domain, message)
			}
		}
		return nil
	}); e != nil {
		log.Print("回源状态保存失败: ", e)
		return nil
	}
	latest := a.store.Snapshot()
	for _, n := range latest.Nodes {
		if affected[n.ID] && !n.Disabled {
			if e := a.authorizeNode(ctx, latest, n, node.ConfigFor(latest, n.ID)); e != nil {
				log.Print("回源 ACL 同步失败: ", e)
			}
		}
	}
	return changed
}

func (a *App) reconcile(ctx context.Context, id string, manual bool) error {
	st := a.store.Snapshot()
	s, ok := st.Site(id)
	if !ok {
		return errors.New("站点不存在")
	}
	ac, ok := st.Account(s.Account)
	if !ok {
		return errors.New("DNS Zone 不存在")
	}
	now := time.Now()
	tz, e := time.LoadLocation(st.Settings.Timezone)
	if e != nil {
		tz = time.FixedZone("Asia/Shanghai", 8*3600)
	}
	inside, slot := scheduler.Window(now.In(tz), s.Start, s.End)
	wantEdge := !s.OriginUnavailable && (s.Mode == "edge" || (s.Mode == "auto" && inside && s.Latch != slot))
	target := s.Tunnel
	proxy := true
	message := "Cloudflare Tunnel"
	if s.OriginUnavailable {
		message = "关联源站容器不可用，保持 Tunnel"
	}
	latch := s.Latch
	if wantEdge {
		var candidates []store.Node
		for _, id := range append([]string{s.Preferred}, s.Nodes...) {
			n, ok := st.Node(id)
			if !ok || n.Disabled {
				continue
			}
			dup := false
			for _, x := range candidates {
				if x.ID == id {
					dup = true
				}
			}
			if !dup {
				candidates = append(candidates, n)
			}
		}
		for _, n := range candidates {
			if !a.Demo && (n.Applied != node.Revision(st, n.ID) || n.Error != "" || (s.Current != n.Target && time.Since(n.Seen) > 3*time.Minute)) {
				continue
			}
			if e = scheduler.Probe(ctx, a.Demo, s, n); e != nil {
				if s.Current == n.Target && !manual {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(5 * time.Second):
					}
					e = scheduler.Probe(ctx, a.Demo, s, n)
				}
				if e != nil {
					continue
				}
			}
			target = n.Target
			proxy = false
			message = "前置机 · " + n.Name
			break
		}
		if proxy {
			message = "前置机未通过验证，保持 Tunnel"
			if s.Current != s.Tunnel && s.Mode == "auto" {
				latch = slot
				message = "前置机故障，已熔断至 Tunnel"
			}
			if manual && s.Mode == "edge" {
				a.recordOutcome(s, "", message, latch)
				return errors.New(message)
			}
		}
	}
	if !a.Demo {
		_, e = a.cf.SwitchRecord(ctx, ac, s, target, proxy)
		if e != nil {
			a.recordOutcome(s, "", "DNS 更新失败: "+e.Error(), latch)
			return e
		}
	}
	a.recordOutcome(s, target, message, latch)
	return nil
}

func (a *App) recordOutcome(s store.Site, target, message, latch string) {
	_ = a.store.Update(func(st *store.State) error {
		for i, x := range st.Sites {
			if x.ID == s.ID {
				changed := x.Message != message || (target != "" && !strings.EqualFold(x.Current, target))
				if target != "" {
					x.Current = target
				}
				x.Message = message
				x.Latch = latch
				if changed {
					x.Updated = time.Now()
					st.Event(x.Domain, message)
				}
				st.Sites[i] = x
				return nil
			}
		}
		return nil
	})
}
