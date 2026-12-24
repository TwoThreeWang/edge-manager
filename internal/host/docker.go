package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"edge-manager/internal/origin"
)

var containerNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

type dockerNetwork struct {
	Name, ID, Driver, Scope string
	Internal                bool
	Labels                  map[string]string
	IPAM                    struct {
		Config []struct{ Subnet, IPRange, Gateway string }
	}
	Containers map[string]struct{ Name, IPv4Address string }
}

type dockerContainer struct {
	ID, Name string
	Config   struct {
		Labels       map[string]string
		ExposedPorts map[string]any
	}
	State           struct{ Running, Paused bool }
	HostConfig      struct{ NetworkMode string }
	NetworkSettings struct {
		Networks map[string]struct {
			NetworkID, IPAddress string
			GwPriority           int
			IPAMConfig           *struct{ IPv4Address string }
		}
	}
}

func networkList(ctx context.Context) ([]dockerNetwork, error) {
	raw, e := command(ctx, "", "docker", "network", "ls", "-q")
	if e != nil {
		return nil, e
	}
	ids := strings.Fields(raw)
	if len(ids) == 0 {
		return []dockerNetwork{}, nil
	}
	raw, e = command(ctx, "", "docker", append([]string{"network", "inspect"}, ids...)...)
	if e != nil {
		return nil, e
	}
	var list []dockerNetwork
	e = json.Unmarshal([]byte(raw), &list)
	return list, e
}

func managedNetwork(list []dockerNetwork) (*origin.Network, error) {
	var result *origin.Network
	for _, n := range list {
		if n.Labels[origin.NetworkLabel] != "origin" {
			continue
		}
		if result != nil || n.Driver != "bridge" || n.Scope != "local" || n.Internal || len(n.IPAM.Config) != 1 {
			return nil, errors.New("专用回源网络配置异常，请检查 Docker 网络")
		}
		c := n.IPAM.Config[0]
		result = &origin.Network{Name: n.Name, ID: n.ID, Subnet: c.Subnet, Pool: c.IPRange, Gateway: c.Gateway, Used: map[string]string{}}
		if _, _, ok := origin.NetworkParts(*result); !ok {
			return nil, errors.New("专用回源网络地址池配置异常")
		}
		for _, c := range n.Containers {
			if ip, e := netip.ParsePrefix(c.IPv4Address); e == nil {
				result.Used[ip.Addr().String()] = "name:" + c.Name
			}
		}
	}
	return result, nil
}

func EnsureOriginNetwork(ctx context.Context) (*origin.Network, error) {
	list, e := networkList(ctx)
	if e != nil {
		return nil, e
	}
	existing, e := managedNetwork(list)
	if e != nil || existing != nil {
		return existing, e
	}
	used := []netip.Prefix{}
	names := map[string]bool{}
	for _, n := range list {
		names[n.Name] = true
		for _, c := range n.IPAM.Config {
			if p, e := netip.ParsePrefix(c.Subnet); e == nil && p.Addr().Is4() {
				used = append(used, p.Masked())
			}
		}
	}
	raw, e := command(ctx, "", "ip", "-j", "-4", "route", "show", "table", "all")
	if e != nil {
		return nil, e
	}
	var routes []struct {
		Dst string `json:"dst"`
	}
	if e = json.Unmarshal([]byte(raw), &routes); e != nil {
		return nil, e
	}
	for _, r := range routes {
		if p, e := netip.ParsePrefix(r.Dst); e == nil && p.Bits() > 0 {
			used = append(used, p.Masked())
		} else if ip, e := netip.ParseAddr(r.Dst); e == nil && ip.Is4() {
			used = append(used, netip.PrefixFrom(ip, 32))
		}
	}
	subnet, e := origin.ChooseSubnet(used)
	if e != nil {
		return nil, e
	}
	base := subnet.Addr().As4()
	base[3] = 128
	pool := netip.PrefixFrom(netip.AddrFrom4(base), 25).String()
	name := origin.NetworkName
	for i := 1; names[name]; i++ {
		name = fmt.Sprintf("%s-%d", origin.NetworkName, i)
	}
	_, e = command(ctx, "", "docker", "network", "create", "--driver", "bridge", "--opt", "com.docker.network.bridge.enable_icc=false", "--label", origin.NetworkLabel+"=origin", "--subnet", subnet.String(), "--ip-range", pool, "--gateway", subnet.Addr().Next().String(), name)
	if e != nil {
		return nil, e
	}
	list, e = networkList(ctx)
	if e != nil {
		return nil, e
	}
	result, e := managedNetwork(list)
	if e != nil {
		return nil, e
	}
	if result == nil {
		return nil, errors.New("回源网络创建后未找到")
	}
	return result, nil
}

func containerIdentity(c dockerContainer) (string, string) {
	labels := c.Config.Labels
	project, service, number := labels["com.docker.compose.project"], labels["com.docker.compose.service"], labels["com.docker.compose.container-number"]
	if project != "" && service != "" && number != "" && !strings.EqualFold(labels["com.docker.compose.oneoff"], "true") {
		return "compose:" + project + "/" + service + "/" + number, service
	}
	return "name:" + strings.TrimPrefix(c.Name, "/"), ""
}

func inspectOriginInventory(ctx context.Context) (origin.Inventory, error) {
	result := origin.Inventory{Containers: []origin.Container{}}
	list, e := networkList(ctx)
	if e != nil {
		return result, e
	}
	result.Managed, e = managedNetwork(list)
	if e != nil {
		return result, e
	}
	bridges := map[string]bool{}
	for _, n := range list {
		if n.Driver == "bridge" && n.Scope == "local" && !n.Internal {
			bridges[n.ID] = true
		}
	}
	raw, e := command(ctx, "", "docker", "ps", "-aq", "--no-trunc")
	if e != nil {
		return result, e
	}
	ids := strings.Fields(raw)
	if len(ids) == 0 {
		return result, nil
	}
	raw, e = command(ctx, "", "docker", append([]string{"container", "inspect"}, ids...)...)
	if e != nil {
		return result, e
	}
	var containers []dockerContainer
	if e = json.Unmarshal([]byte(raw), &containers); e != nil {
		return result, e
	}
	for _, c := range containers {
		name := strings.TrimPrefix(c.Name, "/")
		key, service := containerIdentity(c)
		entry := origin.Container{Name: name, Key: key, ID: c.ID, Service: service, Ports: []string{}, Networks: []origin.Attachment{}}
		for p := range c.Config.ExposedPorts {
			if strings.HasSuffix(p, "/tcp") {
				entry.Ports = append(entry.Ports, strings.TrimSuffix(p, "/tcp"))
			}
		}
		sort.Strings(entry.Ports)
		for name, ep := range c.NetworkSettings.Networks {
			if ep.GwPriority < entry.LowestGatewayPriority {
				entry.LowestGatewayPriority = ep.GwPriority
			}
			staticIP := ""
			if ep.IPAMConfig != nil {
				staticIP = ep.IPAMConfig.IPv4Address
			}
			if result.Managed != nil && name == result.Managed.Name && ep.NetworkID == result.Managed.ID {
				for _, ip := range []string{ep.IPAddress, staticIP} {
					if ip != "" {
						previous := result.Managed.Used[ip]
						if previous != "" && previous != key && previous != "name:"+entry.Name {
							result.Managed.Used[ip] = "conflict"
						} else {
							result.Managed.Used[ip] = key
						}
					}
				}
			}
			ip := net.ParseIP(ep.IPAddress)
			if bridges[ep.NetworkID] && ip != nil && ip.To4() != nil && ip.IsPrivate() {
				entry.Networks = append(entry.Networks, origin.Attachment{Network: name, IP: ip.String(), Static: staticIP == ip.String()})
			}
		}
		mode := c.HostConfig.NetworkMode
		if c.State.Running && !c.State.Paused && mode != "host" && mode != "none" && !strings.HasPrefix(mode, "container:") && containerNameRE.MatchString(name) {
			sort.Slice(entry.Networks, func(i, j int) bool { return entry.Networks[i].Network < entry.Networks[j].Network })
			result.Containers = append(result.Containers, entry)
		}
	}
	sort.Slice(result.Containers, func(i, j int) bool { return result.Containers[i].Name < result.Containers[j].Name })
	return result, nil
}

func ensureOriginBinding(ctx context.Context, b origin.Binding) error {
	inv, e := inspectOriginInventory(ctx)
	if e != nil {
		return e
	}
	c, e := origin.FindContainer(inv, b.Key)
	if e != nil {
		return e
	}
	n := inv.Managed
	if n == nil || n.Name != b.Network || !origin.IsStaticAddress(*n, b.IP) {
		return errors.New("固定 IP 不属于专用回源网络的静态地址池")
	}
	if current, ok := origin.FindAttachment(c, b.Network); ok {
		if current.IP == b.IP && current.Static {
			return nil
		}
		return errors.New("容器已接入专用网络，但 IP 不一致，请在原部署中调整")
	}
	if owner := n.Used[b.IP]; owner != "" && owner != b.Key {
		return errors.New("固定 IP 已被其他容器占用")
	}
	// Prefer the application's existing default gateway. Require this Docker capability
	// before a live attachment rather than silently changing internet connectivity.
	help, e := command(ctx, "", "docker", "network", "connect", "--help")
	if e != nil || !strings.Contains(help, "--gw-priority") {
		return errors.New("当前 Docker 不支持安全的网关优先级设置，请升级 Docker 或通过 Compose 配置固定 IP")
	}
	if len(c.Networks) == 0 {
		return errors.New("容器没有现有可保留的桥接网络，请通过业务 Compose 配置固定回源网络")
	}
	if c.LowestGatewayPriority <= -2147483648 {
		return errors.New("无法设置更低的网关优先级，请通过业务 Compose 配置固定回源网络")
	}
	priority := "--gw-priority=" + strconv.Itoa(c.LowestGatewayPriority-1)
	if _, e = command(ctx, "", "docker", "network", "connect", priority, "--ip", b.IP, n.ID, c.ID); e != nil {
		return fmt.Errorf("固定 IP 接入失败: %w", e)
	}
	// Re-read the live endpoint after attaching to the inspected container ID.
	inv, e = inspectOriginInventory(ctx)
	if e != nil {
		return e
	}
	c, e = origin.FindContainer(inv, b.Key)
	if e != nil {
		return e
	}
	current, ok := origin.FindAttachment(c, b.Network)
	if !ok || current.IP != b.IP || !current.Static {
		return errors.New("固定 IP 接入后未确认，等待重试")
	}
	return nil
}

func (h *hostService) origins(ctx context.Context) ([]origin.Choice, error) {
	names, e := command(ctx, "", "docker", "ps", "--format", "{{.Names}}")
	if e != nil {
		return nil, e
	}
	result := []origin.Choice{}
	for _, name := range strings.Fields(names) {
		if !containerNameRE.MatchString(name) {
			continue
		}
		raw, e := command(ctx, "", "docker", "inspect", "--format", "{{json .NetworkSettings.Networks}}|{{json .Config.ExposedPorts}}", name)
		if e != nil {
			continue
		}
		parts := strings.SplitN(raw, "|", 2)
		if len(parts) != 2 {
			continue
		}
		var networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		}
		var ports map[string]any
		if json.Unmarshal([]byte(parts[0]), &networks) != nil {
			continue
		}
		_ = json.Unmarshal([]byte(parts[1]), &ports)
		ps := []string{}
		for port := range ports {
			if strings.HasSuffix(port, "/tcp") {
				ps = append(ps, strings.TrimSuffix(port, "/tcp"))
			}
		}
		sort.Strings(ps)
		for netName, network := range networks {
			if ip := net.ParseIP(network.IPAddress); ip != nil && ip.IsPrivate() && ip.To4() != nil {
				result = append(result, origin.Choice{Container: name, Network: netName, IP: ip.String(), Ports: ps})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Container+result[i].Network < result[j].Container+result[j].Network
	})
	return result, nil
}
