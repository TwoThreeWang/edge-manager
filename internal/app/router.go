package app

import (
	"errors"
	"net/http"

	"edge-manager/internal/api"
	"edge-manager/web"
)

func (a *App) handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /login", web.LoginPage)
	m.HandleFunc("POST /api/auth/login", a.Login)
	m.HandleFunc("POST /api/auth/logout", a.Logout)
	m.HandleFunc("GET /api/auth/session", func(w http.ResponseWriter, r *http.Request) {
		api.Send(w, http.StatusOK, map[string]bool{"ok": true})
	})
	m.HandleFunc("GET /api/state", a.getState)
	m.HandleFunc("GET /api/origins", a.originList)
	m.HandleFunc("GET /api/origin-network", a.originNetwork)
	m.HandleFunc("POST /api/origin-network", a.originNetwork)
	m.HandleFunc("POST /api/settings", a.settings)
	m.HandleFunc("POST /api/accounts", a.account)
	m.HandleFunc("POST /api/nodes", a.addNode)
	m.HandleFunc("GET /api/nodes/{id}/join", a.downloadJoin)
	m.HandleFunc("POST /api/nodes/{id}/join/reset", a.resetJoin)
	m.HandleFunc("POST /api/nodes/{id}/disable", a.disableNode)
	m.HandleFunc("DELETE /api/nodes/{id}", a.removeNode)
	m.HandleFunc("POST /api/sites", a.saveSite)
	m.HandleFunc("POST /api/sites/{id}/mode", a.setMode)
	m.HandleFunc("POST /api/sites/{id}/test", a.testSite)
	m.HandleFunc("DELETE /api/sites/{id}", a.deleteSite)
	m.HandleFunc("POST /api/security/{operation}", a.security)
	m.HandleFunc("GET /api/security", a.security)
	m.Handle("/", web.Handler())
	root := http.NewServeMux()
	if a.Demo {
		root.HandleFunc("POST /api/node/sync", a.syncNode)
	}
	root.Handle("/", a.Protect(m))
	return root
}

func (a *App) serverOnly(w http.ResponseWriter) bool {
	if a.Mode != "server" {
		api.Fail(w, errors.New("请在服务端操作"))
		return false
	}
	return true
}

func (a *App) getState(w http.ResponseWriter, r *http.Request) {
	if a.Mode == "node" {
		v := a.node.View()
		v["auth_required"] = a.Required()
		api.Send(w, 200, v)
		return
	}
	v := a.store.Snapshot().Public()
	api.Send(w, 200, map[string]any{"mode": "server", "demo": a.Demo, "auth_required": a.Required(), "state": v})
}
