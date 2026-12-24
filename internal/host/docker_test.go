package host

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edge-manager/internal/origin"
)

func TestOriginHostCreateAndRestore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("EM_ORIGIN_TEST", dir)
	write := func(name, content string, mode os.FileMode) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(dir, name), []byte(content), mode); e != nil {
			t.Fatal(e)
		}
	}
	write("ip", `#!/bin/sh
printf '[{"dst":"10.200.0.0/24"},{"dst":"default"}]'`, 0700)
	write("network-old.json", `[{"Name":"edge-origin","Id":"other","Driver":"bridge","Scope":"local","IPAM":{"Config":[{"Subnet":"172.18.0.0/16"}]}}]`, 0600)
	write("network-new.json", `[{"Name":"edge-origin","Id":"other","Driver":"bridge","Scope":"local","IPAM":{"Config":[{"Subnet":"172.18.0.0/16"}]}},{"Name":"edge-origin-1","Id":"managed","Driver":"bridge","Scope":"local","Labels":{"io.edge-manager.role":"origin"},"IPAM":{"Config":[{"Subnet":"10.200.1.0/24","IPRange":"10.200.1.128/25","Gateway":"10.200.1.1"}]}}]`, 0600)
	write("container-empty.json", `[{"Id":"container-id","Name":"/app","State":{"Running":true},"Config":{"Labels":{"com.docker.compose.project":"p","com.docker.compose.service":"web","com.docker.compose.container-number":"1"},"ExposedPorts":{"8080/tcp":{}}},"HostConfig":{"NetworkMode":"edge-origin"},"NetworkSettings":{"Networks":{"edge-origin":{"NetworkID":"other","IPAddress":"172.18.0.2"}}}}]`, 0600)
	write("container-attached.json", `[{"Id":"container-id","Name":"/app-new","State":{"Running":true},"Config":{"Labels":{"com.docker.compose.project":"p","com.docker.compose.service":"web","com.docker.compose.container-number":"1"}},"HostConfig":{"NetworkMode":"edge-origin"},"NetworkSettings":{"Networks":{"edge-origin":{"NetworkID":"other","IPAddress":"172.18.0.2"},"edge-origin-1":{"NetworkID":"managed","IPAddress":"10.200.1.2","IPAMConfig":{"IPv4Address":"10.200.1.2"}}}}}]`, 0600)
	write("docker", `#!/bin/sh
set -eu
cd "$EM_ORIGIN_TEST"
case "$1 $2" in
 'network ls') echo other;;
 'network inspect') if test -f created;then cat network-new.json;else cat network-old.json;fi;;
 'network create') echo "$*" >> calls; touch created;echo managed;;
 'ps -aq') echo container-id;;
 'container inspect') if test -f attached;then cat container-attached.json;else cat container-empty.json;fi;;
 'network connect') if test "$3" = '--help';then echo '--gw-priority';else echo "$*" >> calls;touch attached;fi;;
 *) exit 1;;
esac`, 0700)
	ctx := context.Background()
	n, e := EnsureOriginNetwork(ctx)
	if e != nil || n.Name != "edge-origin-1" || n.Subnet != "10.200.1.0/24" {
		t.Fatal(n, e)
	}
	if _, e = EnsureOriginNetwork(ctx); e != nil {
		t.Fatal(e)
	}
	b := origin.Binding{Key: "compose:p/web/1", Network: n.Name, IP: "10.200.1.2"}
	if e = ensureOriginBinding(ctx, b); e != nil {
		t.Fatal(e)
	}
	if e = ensureOriginBinding(ctx, b); e != nil {
		t.Fatal(e)
	}
	// Simulate recreation without the manually attached network.
	if e = os.Remove(filepath.Join(dir, "attached")); e != nil {
		t.Fatal(e)
	}
	if e = ensureOriginBinding(ctx, b); e != nil {
		t.Fatal(e)
	}
	b.IP = "10.200.1.3"
	if e = ensureOriginBinding(ctx, b); e == nil {
		t.Fatal("attempted to change live container attachment")
	}
	calls, e := os.ReadFile(filepath.Join(dir, "calls"))
	if e != nil {
		t.Fatal(e)
	}
	if strings.Count(string(calls), "network create") != 1 || strings.Count(string(calls), "network connect") != 2 || !strings.Contains(string(calls), "--gw-priority=-1 --ip 10.200.1.2 managed container-id") {
		t.Fatal(string(calls))
	}
	t.Setenv("EDGE_HOST_ROLE", "node")
	if _, e = (&hostService{}).run(ctx, Request{Action: "origin-network-init"}); e == nil {
		t.Fatal("node accepted source-only operation")
	}
}
