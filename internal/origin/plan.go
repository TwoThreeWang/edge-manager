package origin

import (
	"errors"
	"net"
	"net/url"
	"strconv"

	"edge-manager/internal/store"
)

func IP(s store.Site) string {
	u, e := url.Parse(s.Origin)
	if e != nil {
		return ""
	}
	return u.Hostname()
}

func reservedOriginIPs(st store.State, network Network, excludeID string) map[string]string {
	out := map[string]string{}
	for _, s := range st.Sites {
		if s.ID == excludeID && excludeID != "" {
			continue
		}
		ip := IP(s)
		if !IsStaticAddress(network, ip) {
			continue
		}
		owner := s.OriginKey
		if owner == "" {
			owner = "reserved-site:" + s.ID
		}
		if previous := out[ip]; previous != "" && previous != owner {
			out[ip] = "conflict"
		} else {
			out[ip] = owner
		}
	}
	return out
}

func AvailableIPs(n Network, st store.State) []string {
	out := []string{}
	subnet, _, ok := NetworkParts(n)
	if !ok {
		return out
	}
	reserved := reservedOriginIPs(st, n, "")
	for ip := subnet.Addr().Next().Next(); IsStaticAddress(n, ip.String()); ip = ip.Next() {
		if n.Used[ip.String()] == "" && reserved[ip.String()] == "" {
			out = append(out, ip.String())
		}
	}
	return out
}

type SiteRequest struct {
	store.Site
	FixedIP      string `json:"fixed_ip,omitempty"`
	OriginPort   int    `json:"origin_port,omitempty"`
	OriginScheme string `json:"origin_scheme,omitempty"`
}

func Plan(v *SiteRequest, st store.State, inv Inventory) error {
	if v.OriginMode != "managed" && v.OriginMode != "fixed" {
		return errors.New("无效回源模式")
	}
	c, e := FindContainer(inv, v.OriginKey)
	if e != nil {
		return e
	}
	if v.OriginScheme != "http" && v.OriginScheme != "https" {
		return errors.New("请选择 HTTP 或 HTTPS 回源")
	}
	if v.OriginPort < 1 || v.OriginPort > 65535 {
		return errors.New("回源端口无效")
	}
	v.Container = c.Name
	if v.OriginMode == "managed" {
		n := inv.Managed
		if n == nil {
			return errors.New("请先初始化专用回源网络")
		}
		v.Network = n.Name
		reserved := reservedOriginIPs(st, *n, v.ID)
		for _, s := range st.Sites {
			if s.OriginMode == "managed" && s.Network == n.Name && s.OriginKey == v.OriginKey {
				if v.FixedIP != "" && v.FixedIP != IP(s) {
					return errors.New("同一容器应复用已分配的固定 IP")
				}
				v.FixedIP = IP(s)
			}
		}
		if current, ok := FindAttachment(c, n.Name); ok {
			if !current.Static || !IsStaticAddress(*n, current.IP) {
				return errors.New("容器在专用网络中使用了非静态地址，请先调整原部署")
			}
			if v.FixedIP != "" && v.FixedIP != current.IP {
				return errors.New("容器已分配固定 IP，请复用原地址")
			}
			v.FixedIP = current.IP
		}
		if v.FixedIP == "" {
			available := AvailableIPs(*n, st)
			if len(available) == 0 {
				return errors.New("固定地址池已满")
			}
			v.FixedIP = available[0]
		}
		if !IsStaticAddress(*n, v.FixedIP) {
			return errors.New("请选择静态地址池中的 IPv4 地址")
		}
		if owner := reserved[v.FixedIP]; owner != "" && owner != v.OriginKey {
			return errors.New("固定 IP 已分配给其他业务容器")
		}
		if owner := n.Used[v.FixedIP]; owner != "" && owner != v.OriginKey {
			return errors.New("固定 IP 已被其他容器占用")
		}
	} else {
		current, ok := FindAttachment(c, v.Network)
		if !ok || !current.Static {
			return errors.New("请选择 Docker 已声明固定 IP 的现有网络")
		}
		if v.FixedIP != "" && v.FixedIP != current.IP {
			return errors.New("现有网络固定地址已变更，请重新选择")
		}
		v.FixedIP = current.IP
	}
	v.Origin = v.OriginScheme + "://" + net.JoinHostPort(v.FixedIP, strconv.Itoa(v.OriginPort))
	return nil
}

func DemoInventory(st store.State) Inventory {
	n := &Network{Name: NetworkName, Subnet: "10.200.0.0/24", Pool: "10.200.0.128/25", Gateway: "10.200.0.1", Used: map[string]string{}}
	list := []Container{{Name: "sample-app", Key: "name:sample-app", Ports: []string{"8080"}, Networks: []Attachment{{"sample-net", "172.18.0.5", false}}}, {Name: "sample-2", Key: "name:sample-2", Ports: []string{"8080"}, Networks: []Attachment{{"sample-net", "172.18.0.6", false}}}, {Name: "existing-app", Key: "name:existing-app", Ports: []string{"80"}, Networks: []Attachment{{"existing-origin", "10.201.0.10", true}}}}
	for _, s := range st.Sites {
		if s.OriginMode == "managed" {
			for i := range list {
				if list[i].Key == s.OriginKey {
					if _, ok := FindAttachment(list[i], n.Name); !ok {
						list[i].Networks = append(list[i].Networks, Attachment{n.Name, IP(s), true})
					}
					n.Used[IP(s)] = s.OriginKey
				}
			}
		}
	}
	return Inventory{Managed: n, Containers: list, Available: AvailableIPs(*n, st)}
}

func Resolve(site store.Site, origins []Choice) (string, bool) {
	for _, o := range origins {
		if o.Container != site.Container || o.Network != site.Network {
			continue
		}
		u, e := url.Parse(site.Origin)
		if e != nil {
			return "", false
		}
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		u.Host = net.JoinHostPort(o.IP, port)
		return u.String(), true
	}
	return "", false
}
