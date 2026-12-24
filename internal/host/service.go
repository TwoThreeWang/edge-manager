package host

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"edge-manager/internal/api"
)

var ifname = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)

func ValidInterface(name string) bool { return ifname.MatchString(name) }

type hostService struct {
	dir string
	mu  sync.Mutex
}

func Serve(socket, dir string) error {
	if os.Geteuid() != 0 {
		return errors.New("host helper requires root")
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0750); err != nil {
		return err
	}
	if _, e := os.Lstat(socket); e == nil {
		if l, e := net.DialTimeout("unix", socket, time.Second); e == nil {
			l.Close()
			return errors.New("helper already running")
		}
		_ = os.Remove(socket)
	}
	listener, e := net.Listen("unix", socket)
	if e != nil {
		return e
	}
	defer listener.Close()
	if e = os.Chmod(socket, 0660); e != nil {
		return e
	}
	h := &hostService{dir: dir}
	h.restoreACL()
	if os.Getenv("EDGE_HOST_ROLE") == "server" {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				h.mu.Lock()
				h.restoreACL()
				h.mu.Unlock()
			}
		}()
	}
	m := http.NewServeMux()
	m.HandleFunc("POST /operation", func(w http.ResponseWriter, r *http.Request) {
		var v Request
		if e := api.Decode(r, &v); e != nil {
			api.Send(w, 400, Result{Error: "invalid request"})
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		result, e := h.run(r.Context(), v)
		if e != nil {
			api.Send(w, 400, Result{Error: e.Error()})
			return
		}
		api.Send(w, 200, result)
	})
	server := http.Server{Handler: m, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 90 * time.Second}
	return server.Serve(listener)
}

func command(ctx context.Context, dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, e := cmd.CombinedOutput()
	if e != nil {
		return "", fmt.Errorf("%s 执行失败 (%v)", name, e)
	}
	return strings.TrimSpace(string(out)), nil
}

func (h *hostService) compose(ctx context.Context, args ...string) (string, error) {
	return command(ctx, h.dir, "docker", append([]string{"compose", "-f", filepath.Join(h.dir, "compose.yml")}, args...)...)
}

func (h *hostService) run(ctx context.Context, v Request) (Result, error) {
	var out Result
	if v.Interface == "" {
		v.Interface = "wg0"
	}
	if !ifname.MatchString(v.Interface) {
		return out, errors.New("invalid interface")
	}
	role := os.Getenv("EDGE_HOST_ROLE")
	if strings.HasPrefix(v.Action, "security-") {
		if role != "node" {
			return out, errors.New("仅节点端可操作 CrowdSec")
		}
		return h.crowdsec(ctx, v)
	}
	if role == "server" && v.Action == "apply-node" {
		return out, errors.New("operation not permitted on source")
	}
	if role == "node" && (v.Action == "peer-add" || v.Action == "peer-remove" || v.Action == "authorize" || v.Action == "revoke") {
		return out, errors.New("operation not permitted on node")
	}
	switch v.Action {
	case "origin-network-init", "origin-inventory", "origin-bind":
		if role != "server" {
			return out, errors.New("operation only available on source")
		}
		switch v.Action {
		case "origin-network-init":
			_, e := EnsureOriginNetwork(ctx)
			return out, e
		case "origin-bind":
			if v.Binding == nil {
				return out, errors.New("missing origin binding")
			}
			return out, ensureOriginBinding(ctx, *v.Binding)
		default:
			inventory, e := inspectOriginInventory(ctx)
			out.Inventory = &inventory
			return out, e
		}
	case "origins":
		list, e := h.origins(ctx)
		out.Origins = list
		return out, e
	case "authorize":
		return out, h.authorize(ctx, v)
	case "revoke":
		return out, h.revokeACL(ctx, v)
	case "wg-peers":
		x, e := command(ctx, "", "wg", "show", v.Interface, "allowed-ips")
		out.Output = x
		return out, e
	case "wg-key":
		x, e := command(ctx, "", "wg", "show", v.Interface, "public-key")
		out.Output = x
		return out, e
	case "peer-add", "peer-remove":
		return out, h.peer(ctx, v)
	case "status":
		out.Output, _ = command(ctx, "", "wg", "show", v.Interface)
		out.Services = map[string]string{}
		for _, p := range []string{"wg-quick@" + v.Interface, "firewalld", "crowdsec-firewall-bouncer"} {
			s, e := command(ctx, "", "systemctl", "is-active", p)
			if e != nil {
				s = "inactive"
			}
			out.Services[p] = s
		}
		for _, p := range []string{"pingap", "crowdsec"} {
			s, e := h.compose(ctx, "ps", "--status", "running", "--services", p)
			if e != nil || s == "" {
				s = "inactive"
			} else {
				s = "active"
			}
			out.Services[p] = s
		}
		return out, nil
	case "apply-node":
		return out, h.applyNode(ctx, v)
	default:
		return out, errors.New("unsupported operation")
	}
}
