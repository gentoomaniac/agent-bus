package monitor

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestInstallFilesArePublicWithTheirContentTypes(t *testing.T) {
	server, _ := serveWithPassword(t, Access{})
	for _, file := range []struct{ path, contentType string }{
		{"/manifest.webmanifest", "application/manifest+json"},
		{"/sw.js", "text/javascript"},
		{"/icons/icon-192.png", "image/png"},
		{"/icons/icon-512.png", "image/png"},
		{"/icons/icon-maskable-512.png", "image/png"},
		{"/icons/apple-touch-icon.png", "image/png"},
	} {
		response, body := call(t, server, "GET", file.path, "", nil)
		if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), file.contentType) || body == "" {
			t.Errorf("GET %s without login: %d %q, %d bytes", file.path, response.StatusCode, response.Header.Get("Content-Type"), len(body))
		}
		if file.path == "/sw.js" || file.path == "/manifest.webmanifest" {
			if response.Header.Get("Cache-Control") != "no-cache" {
				t.Errorf("GET %s: Cache-Control = %q, want no-cache so that updates arrive", file.path, response.Header.Get("Cache-Control"))
			}
		}
	}
}

func TestOnlyTheInstallFilesAreOutsideTheLogin(t *testing.T) {
	server, _ := serveWithPassword(t, Access{})
	for _, path := range []string{"/icons/", "/icons/missing.png", "/web/sw.js", "/web/manifest.webmanifest", "/api/v1/status", "/api/v1/events"} {
		if response, _ := call(t, server, "GET", path, "", nil); response.StatusCode == http.StatusOK {
			t.Errorf("GET %s answers 200 without login", path)
		}
	}
	if response, _ := call(t, server, "POST", "/sw.js", "", nil); response.StatusCode == http.StatusOK {
		t.Error("POST /sw.js answers 200")
	}
}

func TestInstallFilesAnswerOnlyAcceptedHosts(t *testing.T) {
	server, _ := serveWithPassword(t, Access{})
	for _, path := range []string{"/manifest.webmanifest", "/sw.js", "/icons/icon-192.png"} {
		if response, _ := call(t, server, "GET", path, "", map[string]string{"Host": "evil.example"}); response.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s with a foreign Host: %d, want 403", path, response.StatusCode)
		}
	}
}

func TestManifestPointsAtItsIconsRelativeToItself(t *testing.T) {
	server, _ := serveWithPassword(t, Access{})
	_, body := call(t, server, "GET", "/manifest.webmanifest", "", nil)
	var manifest struct {
		Name     string `json:"name"`
		StartURL string `json:"start_url"`
		Scope    string `json:"scope"`
		Display  string `json:"display"`
		Icons    []struct{ Src, Sizes, Purpose string }
	}
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "Agent Bus" || manifest.Display != "standalone" || manifest.StartURL != "./" || manifest.Scope != "./" {
		t.Errorf("manifest = %+v", manifest)
	}
	purposes := map[string]bool{}
	for _, icon := range manifest.Icons {
		purposes[icon.Sizes+" "+icon.Purpose] = true
		if response, _ := call(t, server, "GET", "/"+icon.Src, "", nil); response.StatusCode != http.StatusOK {
			t.Errorf("icon %s: %d", icon.Src, response.StatusCode)
		}
	}
	for _, want := range []string{"192x192 any", "512x512 any", "512x512 maskable"} {
		if !purposes[want] {
			t.Errorf("no %s icon in %v", want, purposes)
		}
	}
}

func TestServiceWorkerCarriesTheBuildAndKeepsToTheShell(t *testing.T) {
	monitor := New(Config{Version: "0.3.3 (81c25a6)"})
	server := serve(monitor)
	defer server.Close()
	_, script := call(t, server, "GET", "/sw.js", "", nil)
	if !strings.Contains(script, `const VERSION = "0.3.3 (81c25a6)";`) || strings.Contains(script, "__VERSION__") {
		t.Errorf("the worker does not carry the build:\n%s", script)
	}
	// The worker answers requests for the shell only: an API path in it would cache authenticated data.
	if strings.Contains(script, "/api") {
		t.Error("the worker mentions the API")
	}

	_, script = call(t, serve(New(Config{})), "GET", "/sw.js", "", nil)
	if !strings.Contains(script, `const VERSION = "dev";`) {
		t.Errorf("a build without a version is dev:\n%s", script)
	}
}
