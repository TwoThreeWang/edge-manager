package origin

import (
	"errors"
	"net/netip"
)

const NetworkLabel = "io.edge-manager.role"
const NetworkName = "edge-origin"

// The managed /24 separates the static addresses from Docker's dynamic pool.
// This keeps Docker automatic allocations away from reserved static addresses.
type Network struct {
	Name    string            `json:"name"`
	ID      string            `json:"id,omitempty"`
	Subnet  string            `json:"subnet"`
	Pool    string            `json:"pool"`
	Gateway string            `json:"gateway"`
	Used    map[string]string `json:"used,omitempty"`
}

type Attachment struct {
	Network string `json:"network"`
	IP      string `json:"ip"`
	Static  bool   `json:"static"`
}

type Container struct {
	Name                  string       `json:"name"`
	Key                   string       `json:"key"`
	ID                    string       `json:"-"`
	Service               string       `json:"service,omitempty"`
	Ports                 []string     `json:"ports"`
	Networks              []Attachment `json:"networks"`
	LowestGatewayPriority int          `json:"-"`
}

type Inventory struct {
	Managed    *Network    `json:"managed,omitempty"`
	Containers []Container `json:"containers"`
	Available  []string    `json:"available"`
}

type Binding struct {
	Key     string `json:"key"`
	Network string `json:"network"`
	IP      string `json:"ip"`
}

func NetworkParts(n Network) (netip.Prefix, netip.Prefix, bool) {
	subnet, e := netip.ParsePrefix(n.Subnet)
	pool, pe := netip.ParsePrefix(n.Pool)
	if e != nil || pe != nil || !subnet.Addr().Is4() || !subnet.Addr().IsPrivate() || subnet.Bits() != 24 || subnet != subnet.Masked() {
		return netip.Prefix{}, netip.Prefix{}, false
	}
	base := subnet.Addr().As4()
	base[3] = 128
	gateway := subnet.Addr().Next().String()
	return subnet, pool, pool == netip.PrefixFrom(netip.AddrFrom4(base), 25) && n.Gateway == gateway
}

func IsStaticAddress(n Network, address string) bool {
	subnet, pool, ok := NetworkParts(n)
	ip, e := netip.ParseAddr(address)
	return ok && e == nil && ip.Is4() && subnet.Contains(ip) && !pool.Contains(ip) && ip != subnet.Addr() && ip.String() != n.Gateway
}

func ChooseSubnet(used []netip.Prefix) (netip.Prefix, error) {
	for _, base := range [][2]byte{{10, 200}, {10, 201}, {172, 30}, {192, 168}} {
		for i := 0; i < 256; i++ {
			p := netip.PrefixFrom(netip.AddrFrom4([4]byte{base[0], base[1], byte(i), 0}), 24)
			conflict := false
			for _, u := range used {
				if p.Overlaps(u) {
					conflict = true
					break
				}
			}
			if !conflict {
				return p, nil
			}
		}
	}
	return netip.Prefix{}, errors.New("未找到不冲突的回源网段，请检查 Docker 和宿主机路由")
}

func FindContainer(inv Inventory, key string) (Container, error) {
	var found Container
	for _, c := range inv.Containers {
		if c.Key == key {
			if found.Key != "" {
				return Container{}, errors.New("检测到重复容器身份，等待容器重建完成")
			}
			found = c
		}
	}
	if found.Key == "" {
		return found, errors.New("业务容器未运行或身份已变更")
	}
	return found, nil
}

func FindAttachment(c Container, network string) (Attachment, bool) {
	for _, n := range c.Networks {
		if n.Network == network {
			return n, true
		}
	}
	return Attachment{}, false
}

type Choice struct {
	Container string   `json:"container"`
	Network   string   `json:"network"`
	IP        string   `json:"ip"`
	Ports     []string `json:"ports"`
}
