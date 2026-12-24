package app

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"edge-manager/internal/api"
	"edge-manager/internal/host"
	"edge-manager/internal/store"
)

func (a *App) settings(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	var v store.Settings
	if e := api.Decode(r, &v); e != nil {
		api.Fail(w, e)
		return
	}
	if v.Interface == "" {
		v.Interface = "wg0"
	}
	if !host.ValidInterface(v.Interface) {
		api.Fail(w, errors.New("WG 接口名无效"))
		return
	}
	ip, network, e := net.ParseCIDR(v.WGAddress)
	if e != nil || ip.To4() == nil || !ip.IsPrivate() || network.Mask.String() != "ffffff00" {
		api.Fail(w, errors.New("请输入私有 IPv4 /24 WireGuard 地址"))
		return
	}
	endpointHost, endpointPort, e := net.SplitHostPort(v.Endpoint)
	if e != nil {
		api.Fail(w, errors.New("Endpoint 需为 host:port"))
		return
	}
	portNumber, e := strconv.Atoi(endpointPort)
	if e != nil || portNumber < 1 || portNumber > 65535 || (net.ParseIP(endpointHost) == nil && !store.ValidHost(endpointHost)) {
		api.Fail(w, errors.New("Endpoint 地址或端口无效"))
		return
	}
	if _, e = time.LoadLocation(v.Timezone); e != nil {
		api.Fail(w, errors.New("时区无效"))
		return
	}
	if v.SyncURL == "" {
		v.SyncURL = "http://" + ip.String() + ":18788"
	}
	if v.SyncURL != "http://"+ip.String()+":18788" {
		api.Fail(w, errors.New("同步地址应与 WireGuard 地址一致，使用 HTTP 18788（隧道内）"))
		return
	}
	if !a.Demo {
		var result host.Result
		e = a.helper.Call(r.Context(), host.Request{Action: "wg-key", Interface: v.Interface}, &result)
		if e != nil {
			api.Fail(w, e)
			return
		}
		v.PublicKey = result.Output
	}
	if e = a.store.Update(func(s *store.State) error {
		if len(s.Nodes) > 0 && (v.Interface != s.Settings.Interface || v.WGAddress != s.Settings.WGAddress) {
			return errors.New("已有节点时不能直接变更隧道网络")
		}
		s.Settings = v
		return nil
	}); e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, v)
}

func (a *App) account(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	var v store.Account
	if e := api.Decode(r, &v); e != nil {
		api.Fail(w, e)
		return
	}
	v.Name = strings.TrimSpace(v.Name)
	v.Zone = strings.TrimSpace(v.Zone)
	if v.Name == "" || v.Zone == "" {
		api.Fail(w, errors.New("名称和 Zone ID 必填"))
		return
	}
	e := a.store.Update(func(s *store.State) error {
		if v.ID == "" {
			v.ID = store.RandomID()
			if v.Token == "" && !a.Demo {
				return errors.New("DNS API Token 必填")
			}
			s.Accounts = append(s.Accounts, v)
			return nil
		}
		for i, x := range s.Accounts {
			if x.ID == v.ID {
				if x.Zone != v.Zone {
					return errors.New("请新增 Zone，已有 Zone 不允许更换 ID")
				}
				if v.Token == "" {
					v.Token = x.Token
				}
				if v.ACMEToken == "" {
					v.ACMEToken = x.ACMEToken
				}
				s.Accounts[i] = v
				return nil
			}
		}
		return errors.New("账号不存在")
	})
	if e != nil {
		api.Fail(w, e)
		return
	}
	v.Token = ""
	v.ACMEToken = ""
	api.Send(w, 200, v)
}
