package monitor

import (
	"encoding/json"
	"net/http"
	"strings"
)

// The files that make the page installable (docs/monitor.md, "Install it as an app"). They are
// public, like the page itself: a browser fetches the manifest and the service worker without the
// login, and they hold nothing but the static shell and the build version.

func (monitor *Monitor) servePWA(mux *http.ServeMux) {
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, web, "web/manifest.webmanifest")
	})
	mux.HandleFunc("GET /sw.js", monitor.serveServiceWorker)
	mux.HandleFunc("GET /icons/{name}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, web, "web/icons/"+r.PathValue("name"))
	})
}

// serveServiceWorker answers the worker with the monitor's build in it, so that a new build is a
// new worker and the browser replaces the old cache. The scope is the worker's own directory, the
// whole monitor, so no Service-Worker-Allowed header is needed.
func (monitor *Monitor) serveServiceWorker(w http.ResponseWriter, _ *http.Request) {
	script, err := web.ReadFile("web/sw.js")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	version := monitor.config.Version
	if version == "" {
		version = "dev"
	}
	quoted, _ := json.Marshal(version)
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(strings.Replace(string(script), `"__VERSION__"`, string(quoted), 1)))
}
