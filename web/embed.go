// Package web serves the embedded console at its original public URLs.
package web

import (
	"embed"
	"net/http"
	"strings"
	"time"
)

//go:embed index.html login.html assets/logo.svg js/*.js css/*.css
var files embed.FS

func LoginPage(w http.ResponseWriter, r *http.Request) {
	http.ServeFileFS(w, r, files, "login.html")
}

// Assemble once when registering routes. Order matters for classic scripts
// and CSS overrides. Keep the existing URLs without a separate build step.
func bundle(paths ...string) http.HandlerFunc {
	var b strings.Builder
	for _, path := range paths {
		data, err := files.ReadFile(path)
		if err != nil {
			panic(err)
		}
		b.Write(data)
	}
	body := b.String()
	return func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, r.URL.Path, time.Time{}, strings.NewReader(body))
	}
}

func Handler() http.Handler {
	m := http.NewServeMux()
	pages := http.FileServerFS(files)
	m.Handle("/{$}", pages)
	m.Handle("/index.html", pages)
	m.Handle("/login.html", pages)
	m.HandleFunc("/app.js", bundle(
		"js/api.js", "js/ui.js", "js/dashboard.js", "js/node-view.js", "js/render.js", "js/forms.js",
		"js/sites.js", "js/accounts.js", "js/nodes.js", "js/settings.js", "js/switch.js", "js/app.js",
	))
	m.HandleFunc("/style.css", bundle(
		"css/base.css", "css/layout.css", "css/dashboard.css", "css/components.css", "css/forms.css",
		"css/security.css", "css/responsive.css", "css/configuration.css", "css/login.css",
	))
	for _, name := range []string{"login", "help", "icons", "origin", "security", "topology"} {
		m.HandleFunc("/"+name+".js", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, files, "js/"+name+".js")
		})
	}
	m.HandleFunc("/logo.svg", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, files, "assets/logo.svg")
	})
	return m
}
