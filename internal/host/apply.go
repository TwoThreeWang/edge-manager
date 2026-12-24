package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"edge-manager/internal/pingap"
	"edge-manager/internal/store"
	"github.com/pelletier/go-toml/v2"
)

// serversChanged reports whether Pingap's listener table changed. Pingap hot
// reloads locations/certs but refuses to add a listener without a restart.
func listenerProfile(raw any) map[string]map[string]any {
	profile := map[string]map[string]any{}
	servers, _ := raw.(map[string]any)
	for name, v := range servers {
		entry, ok := v.(map[string]any)
		if !ok {
			continue
		}
		copied := map[string]any{}
		for k, val := range entry {
			if k != "locations" {
				copied[k] = val
			}
		}
		profile[name] = copied
	}
	return profile
}

func serversChanged(oldData, newData []byte) bool {
	if len(oldData) == 0 {
		return false
	}
	var oldCfg, newCfg map[string]any
	if toml.Unmarshal(oldData, &oldCfg) != nil || toml.Unmarshal(newData, &newCfg) != nil {
		return true
	}
	oldServers, _ := json.Marshal(listenerProfile(oldCfg["servers"]))
	newServers, _ := json.Marshal(listenerProfile(newCfg["servers"]))
	return !bytes.Equal(oldServers, newServers)
}

func (h *hostService) applyNode(ctx context.Context, v Request) error {
	if len(v.Config) > 1<<20 || !strings.Contains(v.Config, "[basic]") {
		return errors.New("invalid proxy config")
	}
	var j store.Join
	b, e := os.ReadFile(filepath.Join(h.dir, "join.json"))
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &j); e != nil {
		return e
	}
	if !validKey(j.ServerKey) || net.ParseIP(j.ServerIP) == nil {
		return errors.New("invalid join profile")
	}
	allowed := []string{j.ServerIP + "/32"}
	seen := map[string]bool{allowed[0]: true}
	for _, route := range v.Routes {
		ip, n, e := net.ParseCIDR(route)
		if e != nil || ip.To4() == nil || !ip.IsPrivate() {
			return errors.New("invalid origin route")
		}
		ones, bits := n.Mask.Size()
		if ones != 32 || bits != 32 {
			return errors.New("origin route must be /32")
		}
		if seen[route] {
			continue
		}
		seen[route] = true
		allowed = append(allowed, route)
	}
	cfgDir := filepath.Join(h.dir, "pingap_data")
	candidate := filepath.Join(cfgDir, "candidate.toml")
	current := filepath.Join(cfgDir, "managed.toml")
	original, e := os.ReadFile(current)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	merged, e := pingap.MergeState([]byte(v.Config), original)
	if e != nil {
		return e
	}
	if e = store.WriteAtomic(candidate, merged, 0600); e != nil {
		return e
	}
	defer os.Remove(candidate)
	if _, e = h.compose(ctx, "run", "--rm", "--no-deps", "pingap", "pingap", "-c", "/opt/pingap/candidate.toml", "-t"); e != nil {
		return errors.New("Pingap 配置校验失败，请检查证书凭据与路由")
	}
	routeFile := filepath.Join(h.dir, "routes.json")
	var previous []string
	if b, e := os.ReadFile(routeFile); e == nil {
		_ = json.Unmarshal(b, &previous)
	}
	localOrigins, e := h.origins(ctx)
	if e != nil {
		return e
	}
	for _, r := range allowed[1:] {
		for _, o := range localOrigins {
			if r == o.IP+"/32" {
				return fmt.Errorf("回源 IP 与本地 Docker 容器 %s 冲突", o.Container)
			}
		}
	}
	for _, r := range allowed[1:] {
		out, e := command(ctx, "", "ip", "-j", "route", "show", "exact", r)
		if e != nil {
			return e
		}
		var entries []struct {
			Dev string `json:"dev"`
		}
		if e = json.Unmarshal([]byte(out), &entries); e != nil {
			return e
		}
		for _, x := range entries {
			if x.Dev != "wg0" {
				return fmt.Errorf("内网路由冲突：%s", r)
			}
		}
	}
	if e = h.updateRoutes(ctx, j.ServerKey, allowed, previous); e != nil {
		_ = h.updateRoutes(ctx, j.ServerKey, append([]string{j.ServerIP + "/32"}, previous...), allowed[1:])
		return e
	}
	latest, err := os.ReadFile(current)
	if err != nil && !os.IsNotExist(err) {
		_ = h.updateRoutes(ctx, j.ServerKey, append([]string{j.ServerIP + "/32"}, previous...), allowed[1:])
		return err
	}
	if !bytes.Equal(latest, original) {
		original = latest
		merged, e = pingap.MergeState([]byte(v.Config), original)
		if e != nil {
			_ = h.updateRoutes(ctx, j.ServerKey, append([]string{j.ServerIP + "/32"}, previous...), allowed[1:])
			return e
		}
	}
	if e = store.WriteAtomic(current, merged, 0600); e != nil {
		_ = h.updateRoutes(ctx, j.ServerKey, append([]string{j.ServerIP + "/32"}, previous...), allowed[1:])
		return e
	}
	restartNeeded := serversChanged(original, merged)
	_, e = h.compose(ctx, "up", "-d", "pingap", "crowdsec")
	if e == nil && restartNeeded {
		_, e = h.compose(ctx, "restart", "pingap")
	}
	if e != nil {
		if len(original) > 0 {
			_ = store.WriteAtomic(current, original, 0600)
		} else {
			_ = os.Remove(current)
		}
		_ = h.updateRoutes(ctx, j.ServerKey, append([]string{j.ServerIP + "/32"}, previous...), allowed[1:])
		if restartNeeded {
			_, _ = h.compose(ctx, "restart", "pingap")
		}
		return e
	}
	b, _ = json.Marshal(allowed[1:])
	if e := store.WriteAtomic(routeFile, b, 0600); e != nil {
		return e
	}
	if _, e := command(ctx, "", "systemctl", "is-active", "crowdsec-firewall-bouncer"); e != nil {
		if _, e = command(ctx, "", "systemctl", "restart", "crowdsec-firewall-bouncer"); e != nil {
			return errors.New("CrowdSec nftables 封禁器未就绪")
		}
	}
	return nil
}
