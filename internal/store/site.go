package store

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var hostRE = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)
var gaRE = regexp.MustCompile(`^(G|GTM|AW)-[A-Z0-9]+$`)

func ValidHost(h string) bool {
	return len(h) <= 253 && strings.Contains(h, ".") && hostRE.MatchString(h) && !strings.Contains(h, "..")
}

func ValidPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.ContainsAny(p, "?#\r\n\t ")
}

func NormalizeSite(v *Site, st State) error {
	v.Domain = strings.ToLower(strings.TrimSpace(v.Domain))
	if !ValidHost(v.Domain) {
		return errors.New("域名无效")
	}
	u, e := url.Parse(v.Origin)
	if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("回源地址需为 http(s)://私网地址:端口")
	}
	if net.ParseIP(u.Hostname()) == nil {
		return errors.New("首版回源使用明确的内网 IP")
	}
	if p := net.ParseIP(u.Hostname()); !p.IsPrivate() || p.To4() == nil {
		return errors.New("回源目标必须是私有地址")
	}
	if u.Port() != "" {
		p, e := strconv.Atoi(u.Port())
		if e != nil || p < 1 || p > 65535 {
			return errors.New("回源端口无效")
		}
	}
	if _, ok := st.Account(v.Account); !ok {
		return errors.New("请选择 Cloudflare Zone")
	}
	if len(v.Nodes) == 0 {
		return errors.New("至少选择一个前置机")
	}
	seen := map[string]bool{}
	for _, id := range v.Nodes {
		if _, ok := st.Node(id); !ok || seen[id] {
			return errors.New("前置机列表无效")
		}
		seen[id] = true
	}
	if v.Preferred == "" {
		v.Preferred = v.Nodes[0]
	}
	if !seen[v.Preferred] {
		return errors.New("首选节点不在站点节点列表")
	}
	if v.Health == "" {
		v.Health = "/"
	}
	if !ValidPath(v.Health) {
		return errors.New("探活路径无效")
	}
	v.GAID = strings.ToUpper(strings.TrimSpace(v.GAID))
	if v.GAID != "" {
		if !ValidGAID(v.GAID) {
			return errors.New("GA/GTM ID 格式无效")
		}
		if v.GAPath == "" {
			v.GAPath = "/mg"
		}
		v.GAPath = strings.TrimRight(v.GAPath, "/")
		if !ValidPath(v.GAPath) || v.GAPath == "" || v.GAPath == v.Health || strings.HasPrefix(v.Health, v.GAPath+"/") {
			return errors.New("统计路径须为独立非根路径，且不能与探活路径冲突")
		}
	} else {
		v.GAPath = ""
	}
	if v.Start == "" {
		v.Start = "19:30"
	}
	if v.End == "" {
		v.End = "00:30"
	}
	if _, e = time.Parse("15:04", v.Start); e != nil {
		return errors.New("开始时间无效")
	}
	if _, e = time.Parse("15:04", v.End); e != nil {
		return errors.New("结束时间无效")
	}
	if v.Start == v.End {
		return errors.New("开始和结束时间不能相同")
	}
	if v.Mode == "" {
		v.Mode = "auto"
	}
	if v.Mode != "auto" && v.Mode != "cf" && v.Mode != "edge" {
		return errors.New("模式无效")
	}
	seenCache := map[string]bool{}
	for i, p := range v.CachePaths {
		p = strings.TrimSpace(p)
		if !ValidPath(p) || p == "/" || !strings.HasSuffix(p, "/") || strings.HasPrefix(v.Health, p) || (v.GAPath != "" && (strings.HasPrefix(v.GAPath+"/", p) || strings.HasPrefix(p, v.GAPath+"/"))) || seenCache[p] {
			return errors.New("缓存目录必须为独立的静态路径，不能包含探活和统计路径")
		}
		seenCache[p] = true
		v.CachePaths[i] = p
	}
	if v.Rate < 0 || v.Rate > 100000 {
		return errors.New("限流值无效")
	}
	for _, x := range st.Sites {
		if x.Domain == v.Domain && x.ID != v.ID {
			return fmt.Errorf("域名 %s 已存在", v.Domain)
		}
	}
	return nil
}

func ValidGAID(id string) bool { return gaRE.MatchString(id) }
