package pingap

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"edge-manager/internal/store"
)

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
}

type Config struct {
	Revision string      `json:"revision"`
	Sites    []ProxySite `json:"sites"`
}

var sectionRE = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func Render(cfg Config) (string, []string, error) {
	var b strings.Builder
	var locs []string
	var routes []string
	fmt.Fprint(&b, "[basic]\nname = \"edge-manager\"\nlog_level = \"INFO\"\n")
	q := strconv.Quote
	for _, s := range cfg.Sites {
		if !sectionRE.MatchString(s.ID) || !store.ValidHost(s.Domain) || s.CertToken == "" {
			return "", nil, fmt.Errorf("站点 %s 配置不完整", s.Domain)
		}
		u, e := url.Parse(s.Origin)
		if e != nil || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsPrivate() {
			return "", nil, errors.New("invalid origin")
		}
		routes = append(routes, u.Hostname()+"/32")
		port := u.Port()
		if port == "" {
			port = "80"
			if u.Scheme == "https" {
				port = "443"
			}
		}
		name := "s_" + s.ID
		fmt.Fprintf(&b, "[certificates.%s]\ndomains = %s\nacme = \"lets_encrypt\"\ndns_challenge = true\ndns_provider = \"cf\"\ndns_service_url = %s\n\n", name, q(s.Domain), q("https://api.cloudflare.com?token="+url.QueryEscape(s.CertToken)))
		fmt.Fprintf(&b, "[upstreams.%s]\naddrs = [%s]\nconnection_timeout = \"5s\"\nread_timeout = \"30s\"\n", name, q(net.JoinHostPort(u.Hostname(), port)))
		if u.Scheme == "https" {
			fmt.Fprintf(&b, "sni = %s\n", q(u.Hostname()))
		}
		fmt.Fprintln(&b)
		if s.Rate > 0 {
			fmt.Fprintf(&b, "[plugins.%s]\ncategory = \"limit\"\ntype = \"rate\"\ntag = \"ip\"\nmax = %d\ninterval = \"10s\"\n\n", name, s.Rate)
		}
		if s.GAID != "" {
			if !store.ValidGAID(s.GAID) || !store.ValidPath(s.GAPath) || s.GAPath == "/" {
				return "", nil, errors.New("invalid GA route")
			}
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
			fmt.Fprintf(&b, "[plugins.%s]\ncategory = \"cache\"\ndirectory = \"memory://edge?max_size=64mb\"\nnamespace = %s\nmax_ttl = \"30d\"\nmax_file_size = \"20mb\"\ncheck_cache_control = true\n\n", cachePlugin, q(name))
			for i, path := range s.CachePaths {
				if !store.ValidPath(path) || path == "/" || !strings.HasSuffix(path, "/") || strings.HasPrefix(s.Health, path) || (s.GAPath != "" && (strings.HasPrefix(s.GAPath+"/", path) || strings.HasPrefix(path, s.GAPath+"/"))) {
					return "", nil, errors.New("invalid cache path")
				}
				loc := fmt.Sprintf("%s_cache%d", name, i)
				locs = append(locs, q(loc))
				plugins := []string{q(cachePlugin)}
				if s.Rate > 0 {
					plugins = append([]string{q(name)}, plugins...)
				}
				fmt.Fprintf(&b, "[locations.%s]\nupstream = %s\nhost = %s\npath = %s\nenable_reverse_proxy_headers = true\nproxy_set_headers = [\"X-Forwarded-For: $remote_addr\", \"CF-Connecting-IP: $remote_addr\"]\nplugins = [%s]\n\n", loc, q(name), q(s.Domain), q(path), strings.Join(plugins, ", "))
			}
		}
		locs = append(locs, q(name))
		fmt.Fprintf(&b, "[locations.%s]\nupstream = %s\nhost = %s\npath = \"/\"\nenable_reverse_proxy_headers = true\nproxy_set_headers = [\"X-Forwarded-For: $remote_addr\", \"CF-Connecting-IP: $remote_addr\"]\n", name, q(name), q(s.Domain))
		if s.Rate > 0 {
			fmt.Fprintf(&b, "plugins = [%s]\n", q(name))
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintln(&b, "[plugins.redirect]\ncategory = \"redirect\"\nhttp_to_https = true\n\n[locations.redirect]\npath = \"/\"\nplugins = [\"redirect\"]\n\n[servers.http]\naddr = \"0.0.0.0:80\"\nlocations = [\"redirect\"]")
	if len(locs) > 0 {
		fmt.Fprintf(&b, "\n[servers.https]\naddr = \"0.0.0.0:443\"\nglobal_certificates = true\nenabled_h2 = true\nlocations = [%s]\naccess_log = \"/opt/pingap/logs/access.log json\"\n", strings.Join(locs, ", "))
	}
	return b.String(), routes, nil
}
