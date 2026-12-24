package host

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"edge-manager/internal/security"
)

func TestCrowdSecCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	ctx := context.Background()
	h := &hostService{dir: dir}
	v := Request{Action: "security-read", View: "decisions"}
	t.Setenv("EDGE_HOST_ROLE", "server")
	if _, e := h.run(ctx, v); e == nil {
		t.Fatal("source may not call cscli")
	}
	t.Setenv("EDGE_HOST_ROLE", "node")
	fake := `#!/bin/sh
set -eu
[ "$1" = compose ]
shift 3
[ "$1 $2 $3 $4" = 'exec -T crowdsec cscli' ]
shift 4
echo "warning to stderr" >&2
case "$*" in
 "decisions list -l 100 -o json --type ban --no-simu"|"alerts list -l 100 -o json")
 echo '[{"id":32,"scenario":"http-probing","events":[{"meta":"private"}],"source":{"value":"203.0.113.4"},"events_count":6,"decisions":[{"value":"203.0.113.4","type":"ban","duration":"1h"},{"value":"simulated","type":"ban","simulated":true},{"type":"captcha"}]}]';;
 "allowlists list -o json")
 echo '[{"name":"unmanaged","items":[{"value":"private"}]},{"name":"edge-manager","items":[{"value":"192.0.2.8"}]}]';;
 "allowlists add edge-manager 203.0.113.9 -e 24h"|"allowlists remove edge-manager 203.0.113.9"|"decisions add --ip 203.0.113.9 --duration 24h --reason Edge Manager"|"decisions delete --scope Ip --value 203.0.113.9 --type ban") exit 0;;
 *) exit 1;;
esac`
	if e := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0700); e != nil {
		t.Fatal(e)
	}
	for _, view := range []string{"decisions", "alerts", "allow"} {
		v.View = view
		out, e := h.run(ctx, v)
		if e != nil {
			t.Fatal(e)
		}
		s, _ := json.Marshal(out)
		if strings.Contains(string(s), "private") {
			t.Fatal("untrusted context leaked")
		}
		d := out.Security
		if view == "alerts" && (len(d.Alerts) != 1 || !d.Alerts[0].HadDecision || d.Alerts[0].Count != 6) {
			t.Fatal(d)
		}
		if view == "decisions" && (len(d.Bans) != 1 || d.Bans[0].Value != "203.0.113.4") {
			t.Fatal(d)
		}
		if view == "allow" && (len(d.Allow) != 1 || d.Allow[0].Value != "192.0.2.8") {
			t.Fatal(d)
		}
	}
	for _, action := range []string{"ban", "unban", "allow", "revoke"} {
		if _, e := h.run(ctx, Request{Action: "security-" + action, Address: "203.0.113.9", Duration: "24h"}); e != nil {
			t.Fatal(action, e)
		}
	}
}

func TestProfileTransaction(t *testing.T) {
	// Run the container script in a temporary directory, with all system effects stubbed.
	dir := t.TempDir()
	profile := filepath.Join(dir, "profiles.yaml.local")
	script := strings.NewReplacer("/etc/crowdsec/", dir+"/", "$(cat /proc/1/comm)", "crowdsec", "kill -HUP 1", "true", "sleep 1", ":", "crowdsec -t -c "+"/etc/crowdsec/config.yaml", "validation", "cscli lapi status", "readiness").Replace(applyProfileScript)
	if strings.Contains(script, "kill ") || strings.Contains(script, "/etc/crowdsec") || strings.Contains(script, "cscli ") {
		t.Fatal("unexpected external action")
	}
	run := func(old, new, validation, ready, want string) {
		t.Helper()
		cmd := exec.Command("sh", "-ec", "validation(){ "+validation+"; }\nreadiness(){ "+ready+"; }\n"+script, "test", old, new)
		b, e := cmd.CombinedOutput()
		if want == "locked" {
			if e == nil {
				t.Fatal("overrode operator policy")
			}
			return
		}
		if e != nil || strings.TrimSpace(string(b)) != want {
			t.Fatalf("profile result %v %q", e, b)
		}
	}
	first := security.PolicyFile("4h")
	run("", first, "true", "true", "ready")
	run(first, security.PolicyFile("24h"), "false", "true", "invalid")
	run(first, security.PolicyFile("24h"), "true", "false", "restored")
	run("not-managed", security.PolicyFile("24h"), "true", "true", "locked")
	if b, e := os.ReadFile(profile); e != nil || string(b) != first {
		t.Fatal("lost original profile")
	}
	run(first, "", "true", "true", "ready")
	if _, e := os.Stat(profile); !os.IsNotExist(e) {
		t.Fatal("default not restored")
	}
}
