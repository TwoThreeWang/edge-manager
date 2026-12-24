package app

import (
	"context"
	"errors"
	"net/http"

	"edge-manager/internal/api"
	"edge-manager/internal/host"
	"edge-manager/internal/origin"
	"edge-manager/internal/store"
)

func (a *App) originInventory(ctx context.Context, st store.State) (origin.Inventory, error) {
	if a.Demo {
		return origin.DemoInventory(st), nil
	}
	var out host.Result
	if e := a.helper.Call(ctx, host.Request{Action: "origin-inventory"}, &out); e != nil {
		return origin.Inventory{}, e
	}
	if out.Inventory == nil {
		return origin.Inventory{}, errors.New("宿主机助手未返回回源网络信息")
	}
	inv := *out.Inventory
	if inv.Managed != nil {
		inv.Available = origin.AvailableIPs(*inv.Managed, st)
	}
	return inv, nil
}

func (a *App) originNetwork(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	if r.Method == "POST" && !a.Demo {
		a.routeMu.Lock()
		defer a.routeMu.Unlock()
		if e := a.helper.Call(r.Context(), host.Request{Action: "origin-network-init"}, nil); e != nil {
			api.Fail(w, e)
			return
		}
	}
	inv, e := a.originInventory(r.Context(), a.store.Snapshot())
	if e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, inv)
}

func (a *App) originList(w http.ResponseWriter, r *http.Request) {
	if !a.serverOnly(w) {
		return
	}
	if a.Demo {
		api.Send(w, 200, []origin.Choice{
			{Container: "sample-app", Network: "sample-net", IP: "172.18.0.5", Ports: []string{"8080"}},
			{Container: "sample-2", Network: "sample-net", IP: "172.18.0.6", Ports: []string{"8080"}},
		})
		return
	}
	var out host.Result
	if e := a.helper.Call(r.Context(), host.Request{Action: "origins"}, &out); e != nil {
		api.Fail(w, e)
		return
	}
	api.Send(w, 200, out.Origins)
}
