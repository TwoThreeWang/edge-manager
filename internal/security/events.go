package security

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

type Decision struct {
	Value     string `json:"value"`
	Scope     string `json:"scope"`
	Origin    string `json:"origin"`
	Scenario  string `json:"scenario"`
	Duration  string `json:"duration"`
	Type      string `json:"type"`
	Simulated bool   `json:"simulated"`
}

type Alert struct {
	ID        int64  `json:"id"`
	Created   string `json:"created_at"`
	Scenario  string `json:"scenario"`
	Count     int    `json:"events_count"`
	Simulated bool   `json:"simulated"`
	Source    struct {
		Value string `json:"value"`
		IP    string `json:"ip"`
	} `json:"source"`
	Decisions   []Decision `json:"decisions,omitempty"`
	HadDecision bool       `json:"had_decision,omitempty"`
}

type AllowItem struct {
	Value      string `json:"value"`
	Expiration string `json:"expiration,omitempty"`
}

type Data struct {
	Alerts []Alert     `json:"alerts,omitempty"`
	Bans   []Decision  `json:"bans,omitempty"`
	Allow  []AllowItem `json:"allow,omitempty"`
	Policy string      `json:"policy,omitempty"`
	Lines  []string    `json:"lines,omitempty"`
}

func ParseEvents(raw string, view string) (Data, error) {
	var d Data
	var alerts []Alert
	if json.Unmarshal([]byte(raw), &alerts) != nil {
		return d, errors.New("无法解析 CrowdSec 事件")
	}
	for _, a := range alerts {
		if len(d.Bans) >= 100 || len(d.Alerts) >= 100 {
			break
		}
		if view == "alerts" {
			a.HadDecision = len(a.Decisions) > 0 && !a.Simulated
			a.Decisions = nil
			d.Alerts = append(d.Alerts, a)
			continue
		}
		for _, b := range a.Decisions {
			if !b.Simulated && !a.Simulated && b.Type == "ban" && len(d.Bans) < 100 {
				d.Bans = append(d.Bans, b)
			}
		}
	}
	return d, nil
}

func ReadLogTail(path string) (string, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return "", errors.New("未找到日志或无法读取，请检查日志路径及权限")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		return "", errors.New("日志文件类型无效")
	}
	start := max(0, st.Size()-(512<<10))
	b, e := io.ReadAll(io.NewSectionReader(f, start, st.Size()-start))
	if e != nil {
		return "", errors.New("读取日志失败")
	}
	s := string(b)
	if start > 0 {
		_, s, _ = strings.Cut(s, "\n")
	}
	return s, nil
}

var secretLine = regexp.MustCompile(`(?i)authorization|bearer\s|cookie|secret|passw|token|api[ _-]?key|bouncer[ _-]?key|credentials?|[a-zA-Z0-9_-]{40,}`)
var controls = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|[\x00-\x08\x0b-\x1f\x7f]`)
var queryString = regexp.MustCompile(`\?[^ \t"]+`)

func LogLines(raw, view string) []string {
	raw = strings.TrimRight(raw, "\r\n")
	if raw == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	if view != "metrics" {
		lines = lines[max(0, len(lines)-200):]
		slices.Reverse(lines)
	}
	var out []string
	size := 0
	for _, s := range lines {
		if view == "access" {
			var a struct {
				When, Remote, Host, Method, URI string
				Status                          json.RawMessage
			}
			if json.Unmarshal([]byte(s), &a) != nil || a.Remote == "" || a.URI == "" {
				s = "[无法解析此行，请核对 Pingap JSON 日志格式]"
			} else {
				path, _, _ := strings.Cut(a.URI, "?")
				s = fmt.Sprintf("%s  %s  %s  %s %s  %s", a.When, a.Remote, a.Host, a.Method, path, a.Status)
			}
		}
		s = controls.ReplaceAllString(s, "")
		if secretLine.MatchString(s) {
			s = "[已隐藏可能含凭据的日志行]"
		} else {
			s = queryString.ReplaceAllString(s, "?…")
		}
		if len(s) > 2048 {
			s = strings.ToValidUTF8(s[:2048], "") + "…"
		}
		size += len(s) + 1
		if size > 128<<10 {
			out = append(out, "[输出已截断]")
			break
		}
		out = append(out, s)
	}
	return out
}

// Only recognize the exact template we generated. A local operator's file wins.
func PolicyFile(duration string) string {
	if duration == "default" {
		return ""
	}
	return `# Managed by Edge Manager
name: edge_manager_ip
filters:
 - Alert.Remediation == true && Alert.GetScope() == "Ip"
decisions:
 - type: ban
   duration: ` + duration + `
on_success: break
`
}
