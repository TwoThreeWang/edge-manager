package web

import (
	"bytes"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

// Check the old URLs and catch new fragments omitted from the bundle lists.
func TestConsoleAssets(t *testing.T) {
	handler := Handler()
	get := func(path string) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s: status %d, size %d", path, w.Code, w.Body.Len())
		}
		return w.Body.Bytes()
	}
	index, login := get("/"), get("/login.html")
	for _, path := range []string{"/logo.svg", "/style.css", "/login.js", "/icons.js", "/help.js", "/origin.js", "/security.js", "/topology.js", "/app.js"} {
		if !bytes.Contains(index, []byte(path)) && !bytes.Contains(login, []byte(path)) {
			t.Errorf("unreferenced URL %s", path)
		}
		get(path)
	}
	for dir, url := range map[string]string{"js": "/app.js", "css": "/style.css"} {
		bundle := get(url)
		paths, err := fs.Glob(files, dir+"/*."+dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			short := strings.TrimPrefix(path, dir)
			target := bundle
			if short != url && (bytes.Contains(index, []byte(short)) || bytes.Contains(login, []byte(short))) {
				target = get(short)
			}
			part, err := files.ReadFile(path)
			if err != nil || bytes.Count(target, part) != 1 {
				t.Errorf("%s missing or duplicated in served assets", path)
			}
		}
	}
}
