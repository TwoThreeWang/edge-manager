package node

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"edge-manager/internal/host"
	"edge-manager/internal/security"
)

func (n *Runtime) DemoSecurity(v host.Request) (*security.Data, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if n.preview == nil {
		d := &security.Data{Policy: "default", Allow: []security.AllowItem{{Value: "192.0.2.9"}}}
		for i, scenario := range []string{"crowdsecurity/http-probing", "crowdsecurity/http-bad-user-agent", "crowdsecurity/http-crawl-non_statics"} {
			ip := fmt.Sprintf("203.0.113.%d", 41+i)
			a := security.Alert{ID: int64(310 - i), Scenario: scenario, Created: now.Add(-time.Duration(i*7+2) * time.Minute).Format(time.RFC3339), Count: []int{18, 3, 52}[i]}
			a.Source.Value = ip
			a.HadDecision = i != 1
			d.Alerts = append(d.Alerts, a)
			if i != 1 {
				d.Bans = append(d.Bans, security.Decision{Value: ip, Scope: "Ip", Type: "ban", Duration: []string{"3h58m", "", "3h44m"}[i], Origin: "crowdsec", Scenario: scenario})
			}
		}
		n.preview = d
	}
	d := n.preview
	match := func(b security.Decision) bool { return b.Value == v.Address }
	safe := func(i security.AllowItem) bool { return i.Value == v.Address }
	switch v.Action {
	case "security-policy":
		d.Policy = v.Duration
	case "security-unban":
		d.Bans = slices.DeleteFunc(d.Bans, match)
	case "security-ban":
		if slices.ContainsFunc(d.Allow, safe) {
			return nil, errors.New("地址已在白名单中")
		}
		d.Bans = append(slices.DeleteFunc(d.Bans, match), security.Decision{Value: v.Address, Origin: "cscli", Type: "ban", Scenario: "Edge Manager", Duration: v.Duration, Scope: "Ip"})
	case "security-allow":
		if slices.ContainsFunc(d.Allow, safe) {
			return nil, errors.New("地址已在白名单中")
		}
		item := security.AllowItem{Value: v.Address}
		if span, e := time.ParseDuration(v.Duration); e == nil {
			item.Expiration = now.Add(span).Format(time.RFC3339)
		}
		d.Allow = append(d.Allow, item)
		d.Bans = slices.DeleteFunc(d.Bans, match)
	case "security-revoke":
		d.Allow = slices.DeleteFunc(d.Allow, safe)
	case "security-read":
		switch v.View {
		case "alerts":
			return &security.Data{Alerts: slices.Clone(d.Alerts)}, nil
		case "decisions":
			return &security.Data{Bans: slices.Clone(d.Bans)}, nil
		case "allow":
			return &security.Data{Allow: slices.Clone(d.Allow)}, nil
		case "policy":
			return &security.Data{Policy: d.Policy}, nil
		}
		logs := map[string][]string{
			"engine":  {"19:42:11  INFO   203.0.113.41  crowdsecurity/http-probing  ban 4h", "19:40:06  WARN   1 unparsed line in access.log", "19:39:54  INFO   Reading /var/log/pingap/access.log"},
			"access":  {"19:42:10  203.0.113.41  demo.example.com  GET /admin  404", "19:42:08  192.0.2.9  demo.example.com  GET /health  200"},
			"bouncer": {"19:42:18  INFO   1 decision added to nftables", "19:39:59  INFO   Connected to local API"},
			"metrics": {"Source                               Lines read   Parsed   Unparsed", "file:/var/log/pingap/access.log           1,283    1,282          1"},
		}
		return &security.Data{Lines: logs[v.View]}, nil
	}
	return nil, nil
}
