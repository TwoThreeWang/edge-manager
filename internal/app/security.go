package app

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"edge-manager/internal/api"
	"edge-manager/internal/host"
)

func (a *App) security(w http.ResponseWriter, r *http.Request) {
	if a.Mode != "node" {
		http.Error(w, "node only", http.StatusForbidden)
		return
	}
	v := host.Request{Action: "security-read", View: r.URL.Query().Get("view")}
	if v.View == "" {
		v.View = "decisions"
	}
	if r.Method == "POST" {
		var d struct {
			IP       string `json:"ip"`
			Duration string `json:"duration"`
			Remove   bool   `json:"remove"`
		}
		if e := api.Decode(r, &d); e != nil {
			api.Fail(w, e)
			return
		}
		v = host.Request{Action: "security-" + r.PathValue("operation"), Address: strings.TrimSpace(d.IP), Duration: d.Duration}
		if v.Action == "security-ban" {
			if d.Remove {
				v.Action = "security-unban"
			} else if d.Duration == "" {
				v.Duration = "4h"
			}
		}
	}
	if e := host.ValidateSecurity(v); e != nil {
		api.Fail(w, e)
		return
	}
	if v.Address != "" {
		addr, err := netip.ParseAddr(v.Address)
		if err != nil || v.Action == "security-policy" {
			api.Fail(w, errors.New("无效的 IP 参数"))
			return
		}
		addr = addr.Unmap()
		v.Address = addr.String()
		if v.Action == "security-ban" {
			peer, e := netip.ParseAddrPort(r.RemoteAddr)
			if (e == nil && peer.Addr().Unmap() == addr) || v.Address == a.node.Join.IP || v.Address == a.node.Join.ServerIP {
				api.Fail(w, errors.New("无法封禁当前管理连接或隧道地址"))
				return
			}
		}
	}
	var out host.Result
	var err error
	if a.Demo {
		out.Security, err = a.node.DemoSecurity(v)
	} else {
		err = a.helper.Call(r.Context(), v, &out)
	}
	if err != nil {
		api.Fail(w, err)
		return
	}
	if out.Security == nil {
		api.Send(w, 200, map[string]bool{"ok": true})
		return
	}
	api.Send(w, 200, out.Security)
}
