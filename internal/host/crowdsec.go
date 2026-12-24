package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"edge-manager/internal/security"
)

var durations = []string{"15m", "1h", "4h", "12h", "24h", "72h", "168h"}

const allowName = "edge-manager"

func ValidateSecurity(v Request) error {
	switch v.Action {
	case "security-read":
		if slices.Contains([]string{"alerts", "decisions", "engine", "bouncer", "access", "metrics", "allow", "policy"}, v.View) {
			return nil
		}
	case "security-policy":
		if v.Duration == "default" || slices.Contains(durations, v.Duration) {
			return nil
		}
	case "security-ban", "security-unban", "security-allow", "security-revoke":
		ip, e := netip.ParseAddr(v.Address)
		if e != nil || ip.Zone() != "" {
			return errors.New("请输入单个 IPv4 或 IPv6 地址")
		}
		if v.Action == "security-ban" {
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() {
				return errors.New("禁止手动封禁内网、回环及非单播地址")
			}
			if !slices.Contains(durations, v.Duration) {
				return errors.New("无效的封禁时长")
			}
		}
		if v.Action == "security-allow" && !slices.Contains([]string{"24h", "168h", "permanent"}, v.Duration) {
			return errors.New("无效的白名单期限")
		}
		return nil
	}
	return errors.New("不支持的 CrowdSec 操作或时长")
}

// Keep stderr (Compose diagnostics) out of JSON and never forward raw command errors.
type boundedOutput struct{ buf bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > 4<<20 {
		return 0, errors.New("CrowdSec 输出过大")
	}
	return b.buf.Write(p)
}

func (h *hostService) csRun(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "-f", filepath.Join(h.dir, "compose.yml")}, args...)...)
	cmd.Dir = h.dir
	var b boundedOutput
	cmd.Stdout = &b
	if args[0] == "logs" {
		cmd.Stderr = &b
	}
	if e := cmd.Run(); e != nil {
		return "", errors.New("CrowdSec 命令失败，请检查引擎日志和本机 API 状态")
	}
	return b.buf.String(), nil
}

func (h *hostService) cli(ctx context.Context, args ...string) (string, error) {
	return h.csRun(ctx, append([]string{"exec", "-T", "crowdsec", "cscli"}, args...)...)
}

func (h *hostService) allows(ctx context.Context) ([]security.AllowItem, bool, error) {
	raw, e := h.cli(ctx, "allowlists", "list", "-o", "json")
	if e != nil {
		return nil, false, e
	}
	var lists []struct {
		Name    string
		Items   []security.AllowItem
		Console bool `json:"console_managed"`
	}
	if json.Unmarshal([]byte(raw), &lists) != nil {
		return nil, false, errors.New("无法解析 CrowdSec 白名单")
	}
	for _, list := range lists {
		if list.Name == allowName {
			if list.Console {
				return nil, false, errors.New("同名白名单由 CrowdSec Console 托管")
			}
			return list.Items, true, nil
		}
	}
	return nil, false, nil
}

func (h *hostService) crowdsec(ctx context.Context, v Request) (Result, error) {
	var out Result
	if e := ValidateSecurity(v); e != nil {
		return out, e
	}
	switch v.Action {
	case "security-read":
		data, e := h.readSecurity(ctx, v.View)
		out.Security = &data
		return out, e
	case "security-policy":
		return out, h.changePolicy(ctx, v.Duration)
	case "security-allow":
		items, found, e := h.allows(ctx)
		if e != nil {
			return out, e
		}
		if !found {
			if _, e = h.cli(ctx, "allowlists", "create", allowName, "-d", "Edge Manager"); e != nil {
				return out, e
			}
		}
		for _, i := range items {
			if i.Value == v.Address {
				return out, errors.New("地址已在白名单中")
			}
		}
		args := []string{"allowlists", "add", allowName, v.Address}
		if v.Duration != "permanent" {
			args = append(args, "-e", v.Duration)
		}
		_, e = h.cli(ctx, args...)
		return out, e
	case "security-revoke":
		_, e := h.cli(ctx, "allowlists", "remove", allowName, v.Address)
		return out, e
	case "security-ban":
		_, e := h.cli(ctx, "decisions", "add", "--ip", v.Address, "--duration", v.Duration, "--reason", "Edge Manager")
		if e != nil {
			return out, errors.New("封禁失败，请检查白名单和引擎日志")
		}
		return out, nil
	case "security-unban":
		_, e := h.cli(ctx, "decisions", "delete", "--scope", "Ip", "--value", v.Address, "--type", "ban")
		return out, e
	}
	return out, errors.New("未知操作")
}

func (h *hostService) readSecurity(ctx context.Context, view string) (security.Data, error) {
	var d security.Data
	var raw string
	var err error
	switch view {
	case "decisions", "alerts":
		args := []string{view, "list", "-l", "100", "-o", "json"}
		if view == "decisions" {
			args = append(args, "--type", "ban", "--no-simu")
		}
		raw, err = h.cli(ctx, args...)
		if err != nil {
			return d, err
		}
		return security.ParseEvents(raw, view)
	case "allow":
		d.Allow, _, err = h.allows(ctx)
		return d, err
	case "policy":
		d.Policy, err = h.readPolicy(ctx)
		return d, err
	case "engine":
		raw, err = h.csRun(ctx, "logs", "--no-color", "--no-log-prefix", "--tail", "200", "--timestamps", "crowdsec")
	case "bouncer":
		raw, err = security.ReadLogTail("/var/log/crowdsec-firewall-bouncer.log")
	case "access":
		raw, err = security.ReadLogTail(filepath.Join(h.dir, "pingap_data/logs/access.log"))
	case "metrics":
		raw, err = h.cli(ctx, "metrics", "--color", "no")
	default:
		return d, errors.New("无效日志来源")
	}
	if err != nil {
		return d, err
	}
	d.Lines = security.LogLines(raw, view)
	return d, nil
}

// The helper opens only fixed, regular files. Never read arbitrary paths from the UI.
const readProfileScript = `p=/etc/crowdsec/profiles.yaml.local
test ! -L "$p"
if test -e "$p"; then test -f "$p"; printf 'file\n'; cat "$p"; else printf 'default\n'; fi`

func (h *hostService) readPolicy(ctx context.Context) (string, error) {
	raw, e := h.csRun(ctx, "exec", "-T", "crowdsec", "sh", "-ec", readProfileScript)
	if e != nil {
		return "", e
	}
	if raw == "default\n" {
		return "default", nil
	}
	for _, d := range durations {
		if raw == "file\n"+security.PolicyFile(d) {
			return d, nil
		}
	}
	return "", errors.New("检测到自定义 profiles.yaml.local，已保留原文件并锁定自动时长设置")
}

// Positional arguments are fixed templates, never shell fragments. Validate before
// signalling CrowdSec and restore the old file on validation or reload failure.
const applyProfileScript = `
p=/etc/crowdsec/profiles.yaml.local
test ! -L "$p"
test "$(cat /proc/1/comm)" = crowdsec
if test -n "$1"; then
 test -f "$p"
 test "$(cat "$p"; printf x)" = "${1}x"
else
 test ! -e "$p"
fi
umask 077
replace() {
 if test -z "$1"; then rm -f "$p"; else
  tmp=$(mktemp /etc/crowdsec/.edge-profile.XXXXXX)
  printf '%s' "$1" >"$tmp"
  mv -f "$tmp" "$p"
 fi
}
replace "$2"
if ! crowdsec -t -c /etc/crowdsec/config.yaml >/dev/null 2>&1; then
 replace "$1"
 echo invalid
 exit 0
fi
if kill -HUP 1; then
 for i in 1 2 3 4 5; do
  sleep 1
  if cscli lapi status >/dev/null 2>&1; then echo ready; exit 0; fi
 done
fi
replace "$1"
kill -HUP 1
echo restored
`

func (h *hostService) changePolicy(ctx context.Context, d string) error {
	old, e := h.readPolicy(ctx)
	if e != nil || old == d {
		return e
	}
	// Finish the transaction if the browser disconnects.
	result, e := h.csRun(context.WithoutCancel(ctx), "exec", "-T", "crowdsec", "sh", "-ec", applyProfileScript, "edge-policy", security.PolicyFile(old), security.PolicyFile(d))
	if e == nil {
		switch strings.TrimSpace(result) {
		case "ready":
			return nil
		case "invalid":
			return errors.New("CrowdSec 配置校验失败，已恢复原文件")
		case "restored":
			return errors.New("本地 API 未就绪，已恢复原文件并请求重载，请检查服务状态")
		}
	}
	return errors.New("未能确认策略生效，请刷新并检查引擎日志和 profiles.yaml.local")
}
