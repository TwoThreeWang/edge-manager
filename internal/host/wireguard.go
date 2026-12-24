package host

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"edge-manager/internal/store"
)

func validKey(key string) bool {
	b, e := base64.StdEncoding.DecodeString(key)
	return e == nil && len(b) == 32
}

func (h *hostService) peer(ctx context.Context, v Request) error {
	if !validKey(v.PublicKey) {
		return errors.New("invalid public key")
	}
	p := "/etc/wireguard/" + v.Interface + ".conf"
	original, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	marker := "# edge-manager peer " + v.PublicKey
	content := string(original)
	if v.Action == "peer-add" {
		ip := net.ParseIP(v.Address)
		if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
			return errors.New("invalid peer address")
		}
		if strings.Contains(content, marker) {
			return nil
		}
		if strings.Contains(content, v.PublicKey) || strings.Contains(content, v.Address+"/32") {
			return errors.New("existing peer or IP conflict")
		}
		if !validKey(v.PSK) {
			return errors.New("invalid preshared key")
		}
		next := strings.TrimRight(content, "\n") + "\n\n" + marker + "\n[Peer]\nPublicKey = " + v.PublicKey + "\nPresharedKey = " + v.PSK + "\nAllowedIPs = " + v.Address + "/32\n# end edge-manager peer\n"
		f, e := os.CreateTemp(h.dir, ".psk-")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		if _, e = f.WriteString(v.PSK); e != nil {
			f.Close()
			return e
		}
		f.Close()
		if _, e = command(ctx, "", "wg", "set", v.Interface, "peer", v.PublicKey, "preshared-key", f.Name(), "allowed-ips", v.Address+"/32"); e != nil {
			return e
		}
		if e = store.WriteAtomic(p, []byte(next), 0600); e != nil {
			_, _ = command(ctx, "", "wg", "set", v.Interface, "peer", v.PublicKey, "remove")
			return e
		}
		return nil
	}
	start := strings.Index(content, marker)
	if start < 0 {
		peers, e := command(ctx, "", "wg", "show", v.Interface, "peers")
		if e == nil && !strings.Contains(peers, v.PublicKey) {
			return nil
		}
		return errors.New("peer is not managed by this project")
	}
	end := strings.Index(content[start:], "# end edge-manager peer\n")
	if end < 0 {
		return errors.New("managed peer config malformed")
	}
	next := content[:start] + content[start+end+len("# end edge-manager peer\n"):]
	if e = store.WriteAtomic(p, []byte(next), 0600); e != nil {
		return e
	}
	if _, e = command(ctx, "", "wg", "set", v.Interface, "peer", v.PublicKey, "remove"); e != nil {
		_ = store.WriteAtomic(p, original, 0600)
		return e
	}
	return nil
}

func (h *hostService) updateRoutes(ctx context.Context, key string, allowed, old []string) error {
	if _, e := command(ctx, "", "wg", "set", "wg0", "peer", key, "allowed-ips", strings.Join(allowed, ",")); e != nil {
		return e
	}
	for _, route := range allowed[1:] {
		if _, e := command(ctx, "", "ip", "route", "replace", route, "dev", "wg0"); e != nil {
			return e
		}
	}
	for _, route := range old {
		keep := false
		for _, x := range allowed {
			if x == route {
				keep = true
			}
		}
		if !keep {
			_, _ = command(ctx, "", "ip", "route", "del", route, "dev", "wg0")
		}
	}
	p := "/etc/wireguard/wg0.conf"
	b, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	lines := strings.Split(string(b), "\n")
	found := false
	for i, x := range lines {
		if strings.HasPrefix(strings.TrimSpace(x), "AllowedIPs") {
			lines[i] = "AllowedIPs = " + strings.Join(allowed, ", ")
			found = true
		}
	}
	if !found {
		return errors.New("WireGuard managed config missing AllowedIPs")
	}
	return store.WriteAtomic(p, []byte(strings.Join(lines, "\n")), 0600)
}

// authorize creates source-specific chains. The only raw-table exception is
// an authorized application destination; all other forwarded traffic returns
// to the existing Docker rules while the filter chain rejects it for this peer.
func (h *hostService) authorize(ctx context.Context, v Request) error {
	ip := net.ParseIP(v.Address)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return errors.New("invalid peer address")
	}
	chain := "EMWG_" + strings.ReplaceAll(ip.String(), ".", "_")
	targetRules := []string{}
	for _, target := range v.Routes {
		host, port, e := net.SplitHostPort(target)
		if e != nil {
			return errors.New("invalid application endpoint")
		}
		p := net.ParseIP(host)
		num, e := strconv.Atoi(port)
		if p == nil || p.To4() == nil || !p.IsPrivate() || e != nil || num < 1 || num > 65535 {
			return errors.New("invalid application endpoint")
		}
		targetRules = append(targetRules, "-d "+p.String()+"/32 -p tcp --dport "+strconv.Itoa(num)+" -j ACCEPT")
	}
	for _, table := range []string{"raw", "filter"} {
		if _, e := command(ctx, "", "iptables", "-w", "-t", table, "-S", chain); e != nil {
			if _, e = command(ctx, "", "iptables", "-w", "-t", table, "-N", chain); e != nil {
				return e
			}
		}
		rules := append([]string(nil), targetRules...)
		if table == "filter" {
			rules = append(rules, "-j DROP")
		}
		var script strings.Builder
		fmt.Fprintf(&script, "*%s\n-F %s\n", table, chain)
		for _, rule := range rules {
			fmt.Fprintf(&script, "-A %s %s\n", chain, rule)
		}
		script.WriteString("COMMIT\n")
		cmd := exec.CommandContext(ctx, "iptables-restore", "-w", "--noflush")
		cmd.Stdin = strings.NewReader(script.String())
		if e := cmd.Run(); e != nil {
			return fmt.Errorf("应用 %s 精确转发规则失败: %w", table, e)
		}
		hooks := []string{"PREROUTING"}
		if table == "filter" {
			hooks = []string{"INPUT", "DOCKER-USER"}
		}
		for _, hook := range hooks {
			args := []string{"-w", "-t", table, "-C", hook, "-i", v.Interface, "-s", ip.String() + "/32", "-j", chain}
			if _, e := command(ctx, "", "iptables", args...); e != nil {
				args[3] = "-I"
				args = append(args[:5], append([]string{"1"}, args[5:]...)...)
				if _, e = command(ctx, "", "iptables", args...); e != nil {
					return fmt.Errorf("无法配置 %s 链，请检查 Docker iptables 防火墙后端: %w", hook, e)
				}
			}
		}
	}
	b, _ := json.Marshal(v)
	return store.WriteAtomic(filepath.Join(h.dir, "acl", ip.String()+".json"), b, 0600)
}

func (h *hostService) revokeACL(ctx context.Context, v Request) error {
	ip := net.ParseIP(v.Address)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return errors.New("invalid peer address")
	}
	chain := "EMWG_" + strings.ReplaceAll(ip.String(), ".", "_")
	for _, table := range []string{"raw", "filter"} {
		hooks := []string{"PREROUTING"}
		if table == "filter" {
			hooks = []string{"INPUT", "DOCKER-USER"}
		}
		for _, hook := range hooks {
			args := []string{"-w", "-t", table, "-D", hook, "-i", v.Interface, "-s", ip.String() + "/32", "-j", chain}
			_, _ = command(ctx, "", "iptables", args...)
		}
		_, _ = command(ctx, "", "iptables", "-w", "-t", table, "-F", chain)
		_, _ = command(ctx, "", "iptables", "-w", "-t", table, "-X", chain)
	}
	e := os.Remove(filepath.Join(h.dir, "acl", ip.String()+".json"))
	if os.IsNotExist(e) {
		return nil
	}
	return e
}

func (h *hostService) restoreACL() {
	entries, e := os.ReadDir(filepath.Join(h.dir, "acl"))
	if e != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		b, e := os.ReadFile(filepath.Join(h.dir, "acl", entry.Name()))
		if e != nil {
			continue
		}
		var v Request
		if json.Unmarshal(b, &v) == nil {
			if e := h.authorize(context.Background(), v); e != nil {
				fmt.Fprintln(os.Stderr, "恢复 ACL 失败:", e)
			}
		}
	}
}
