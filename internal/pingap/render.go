package pingap

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"edge-manager/internal/store"
	"golang.org/x/net/publicsuffix"
)

const defaultDiskCacheMaxMB = 4096

type ProxySite struct {
	ID         string   `json:"id"`
	Domain     string   `json:"domain"`
	Origin     string   `json:"origin"`
	Health     string   `json:"health"`
	GAID       string   `json:"ga_id"`
	GAPath     string   `json:"ga_path"`
	Rate       int      `json:"rate"`
	CachePaths []string `json:"cache_paths,omitempty"`
	CertToken  string   `json:"cert_token,omitempty"`
	CertGroup  string   `json:"cert_group,omitempty"`
}

type Config struct {
	Revision  string      `json:"revision"`
	NodeLabel string      `json:"node_label,omitempty"`
	Sites     []ProxySite `json:"sites"`
}

var sectionRE = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// wildcardBase uses the Public Suffix List to find the registrable zone root and
// returns it only when domain is the apex or a direct subdomain of that root, so
// *.root is guaranteed to cover the site's Host and never a public suffix.
func wildcardBase(domain string) (string, bool) {
	d := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	root, err := publicsuffix.EffectiveTLDPlusOne(d)
	if err != nil || root == "" || strings.Contains(root, "*") {
		return "", false
	}
	if d != root && !strings.HasSuffix(d, "."+root) {
		return "", false
	}
	if strings.Count(d, ".") != strings.Count(root, ".") && strings.Count(d, ".") != strings.Count(root, ".")+1 {
		return "", false
	}
	return root, true
}

// nodeHeaderLabel percent-encodes UTF-8 bytes outside RFC 3986 unreserved ASCII.
// The result is injective (for labels up to 32 runes), printable ASCII, and safe
// in HTTP header values while keeping Chinese node names distinguishable.
func nodeHeaderLabel(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) == 0 {
		return "edge"
	}
	if len(runes) > 32 {
		runes = runes[:32]
	}
	var b strings.Builder
	const hexDigits = "0123456789ABCDEF"
	for _, c := range []byte(string(runes)) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

type certGroup struct {
	name    string
	domains string
	token   string
}

func Render(cfg Config) (string, []string, error) {
	q := strconv.Quote
	label := nodeHeaderLabel(cfg.NodeLabel)

	// Group certificates deterministically by Zone (or derived root), root and
	// ACME token. A stable domains string lets MergeState reuse one wildcard cert
	// when more subdomains of the same zone are added later.
	groups := map[string]*certGroup{}
	groupOrder := []string{}
	routes := []string{}
	for _, s := range cfg.Sites {
		if !sectionRE.MatchString(s.ID) || !store.ValidHost(s.Domain) || s.CertToken == "" {
			return "", nil, fmt.Errorf("站点 %s 配置不完整", s.Domain)
		}
		u, e := url.Parse(s.Origin)
		if e != nil || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsPrivate() {
			return "", nil, errors.New("invalid origin")
		}
		routes = append(routes, u.Hostname()+"/32")
		for _, path := range s.CachePaths {
			if !store.ValidPath(path) || path == "/" || !strings.HasSuffix(path, "/") || strings.HasPrefix(s.Health, path) || (s.GAPath != "" && (strings.HasPrefix(s.GAPath+"/", path) || strings.HasPrefix(path, s.GAPath+"/"))) {
				return "", nil, errors.New("invalid cache path")
			}
		}
		if s.GAID != "" && (!store.ValidGAID(s.GAID) || !store.ValidPath(s.GAPath) || s.GAPath == "/") {
			return "", nil, errors.New("invalid GA route")
		}

		var identity, domains string
		if root, ok := wildcardBase(s.Domain); ok {
			scope := s.CertGroup
			if scope == "" {
				scope = root
			}
			identity = "wild\x00" + scope + "\x00" + root + "\x00" + s.CertToken
			domains = "*." + root + "," + root
		} else {
			identity = "single\x00" + s.Domain + "\x00" + s.CertToken
			domains = s.Domain
		}
		sum := sha256.Sum256([]byte(identity))
		section := "cert_" + hex.EncodeToString(sum[:])[:12]
		if groups[identity] == nil {
			groups[identity] = &certGroup{name: section, domains: domains, token: s.CertToken}
			groupOrder = append(groupOrder, identity)
		}
	}

	var b strings.Builder
	var locs []string
	fmt.Fprint(&b, "[basic]\nname = \"edge-manager\"\nlog_level = \"INFO\"\n")
	for _, identity := range groupOrder {
		g := groups[identity]
		fmt.Fprintf(&b, "[certificates.%s]\ndomains = %s\nacme = \"lets_encrypt\"\ndns_challenge = true\ndns_provider = \"cf\"\ndns_service_url = %s\n\n", g.name, q(g.domains), q("https://api.cloudflare.com?token="+url.QueryEscape(g.token)))
	}
	if label != "" {
		fmt.Fprintf(&b, "[plugins.edge_node]\ncategory = \"response_headers\"\nset_headers = [%s]\n\n", q("X-Edge-Node: "+label))
	}

	for _, s := range cfg.Sites {
		u, _ := url.Parse(s.Origin)
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		name := "s_" + s.ID
		fmt.Fprintf(&b, "[upstreams.%s]\naddrs = [%s]\nconnection_timeout = \"5s\"\nread_timeout = \"30s\"\n", name, q(net.JoinHostPort(u.Hostname(), port)))
		if u.Scheme == "https" {
			fmt.Fprintf(&b, "sni = %s\n", q(u.Hostname()))
		}
		fmt.Fprintln(&b)
		if s.Rate > 0 {
			fmt.Fprintf(&b, "[plugins.%s]\ncategory = \"limit\"\ntype = \"rate\"\ntag = \"ip\"\nmax = %d\ninterval = \"10s\"\n\n", name, s.Rate)
		}
		if s.GAID != "" {
			gtg := strings.ToLower(s.GAID) + ".fps.goog"
			fmt.Fprintf(&b, "[upstreams.%s_ga]\naddrs = [%s]\ndiscovery = \"dns\"\nsni = %s\n\n", name, q(gtg+":443"), q(gtg))
			for i, path := range []string{"=" + strings.TrimRight(s.GAPath, "/"), strings.TrimRight(s.GAPath, "/") + "/"} {
				loc := fmt.Sprintf("%s_ga%d", name, i)
				locs = append(locs, q(loc))
				fmt.Fprintf(&b, "[locations.%s]\nupstream = %s\nhost = %s\npath = %s\nenable_reverse_proxy_headers = true\nproxy_set_headers = [%s, \"X-Forwarded-For: $remote_addr\"]\n\n", loc, q(name+"_ga"), q(s.Domain), q(path), q("Host: "+gtg))
			}
		}
		if len(s.CachePaths) > 0 {
			cachePlugin := name + "_cache"
			// The cache directory is created and mounted by the installer; file-backend
			// budgets are configured via directory query parameters (pingap-cache).
			fmt.Fprintf(&b, "[plugins.%s]\ncategory = \"cache\"\ndirectory = %s\nnamespace = %s\nmax_ttl = \"30d\"\nmax_file_size = \"20mb\"\ncheck_cache_control = true\n\n", cachePlugin, q(fmt.Sprintf("/opt/pingap/cache?max_size=%dmb&inactive=30d", defaultDiskCacheMaxMB)), q(name))
			for i, path := range s.CachePaths {
				loc := fmt.Sprintf("%s_cache%d", name, i)
				locs = append(locs, q(loc))
				plugins := []string{}
				if s.Rate > 0 {
					plugins = append(plugins, q(name))
				}
				plugins = append(plugins, q(cachePlugin))
				if label != "" {
					plugins = append(plugins, `"edge_node"`)
				}
				fmt.Fprintf(&b, "[locations.%s]\nupstream = %s\nhost = %s\npath = %s\nenable_reverse_proxy_headers = true\nproxy_set_headers = [\"X-Forwarded-For: $remote_addr\", \"CF-Connecting-IP: $remote_addr\"]\nplugins = [%s]\n\n", loc, q(name), q(s.Domain), q(path), strings.Join(plugins, ", "))
			}
		}
		locs = append(locs, q(name))
		fmt.Fprintf(&b, "[locations.%s]\nupstream = %s\nhost = %s\npath = \"/\"\nenable_reverse_proxy_headers = true\nproxy_set_headers = [\"X-Forwarded-For: $remote_addr\", \"CF-Connecting-IP: $remote_addr\"]\n", name, q(name), q(s.Domain))
		plugins := []string{}
		if s.Rate > 0 {
			plugins = append(plugins, q(name))
		}
		if label != "" {
			plugins = append(plugins, `"edge_node"`)
		}
		if len(plugins) > 0 {
			fmt.Fprintf(&b, "plugins = [%s]\n", strings.Join(plugins, ", "))
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintln(&b, "[plugins.redirect]\ncategory = \"redirect\"\nhttp_to_https = true\n\n[locations.redirect]\npath = \"/\"\nplugins = [\"redirect\"]\n\n[servers.http]\naddr = \"0.0.0.0:80\"\nlocations = [\"redirect\"]")
	if len(locs) > 0 {
		fmt.Fprintf(&b, "\n[servers.https]\naddr = \"0.0.0.0:443\"\nglobal_certificates = true\nenabled_h2 = true\nlocations = [%s]\naccess_log = \"/opt/pingap/logs/access.log json\"\n", strings.Join(locs, ", "))
	}
	return b.String(), routes, nil
}
