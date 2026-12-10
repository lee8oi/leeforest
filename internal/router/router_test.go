package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lee8oi/leeforest/internal/config"
)

func baseConfig() *config.Config {
	return &config.Config{
		Domain:     "example.dev",
		StaticRoot: "/tmp/nonexistent-static-root",
		CertCache:  "/tmp/certs",
		Sites:      []config.Site{{Hostname: "app.example.dev", UpstreamPort: 8081}},
		APIRoutes:  []config.APIRoute{{Path: "/api/app/", UpstreamPort: 8081, StripPrefix: true}},
	}
}

func portOf(t *testing.T, rawURL string) int {
	t.Helper()
	// upstream.URL is http://127.0.0.1:PORT
	parts := strings.Split(rawURL, ":")
	port, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		t.Fatalf("parsing %q: %v", rawURL, err)
	}
	return port
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0600)
}

func servePath(t *testing.T, hit *bool, gotPath *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hit = true
		if gotPath != nil {
			*gotPath = r.URL.Path
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAPIRouteStripsPrefix(t *testing.T) {
	var gotPath string
	upstream := servePath(t, new(bool), &gotPath)

	cfg := baseConfig()
	cfg.Sites = nil
	cfg.APIRoutes = []config.APIRoute{{Path: "/api/app/", UpstreamPort: portOf(t, upstream.URL), StripPrefix: true}}

	r := New(cfg)
	req := httptest.NewRequest("GET", "http://example.dev/api/app/status", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if gotPath != "/status" {
		t.Errorf("upstream saw path %q, want /status", gotPath)
	}
}

func TestAPIRouteBoundary(t *testing.T) {
	var hit bool
	var gotPath string
	upstream := servePath(t, &hit, &gotPath)

	cfg := baseConfig()
	cfg.Sites = nil
	cfg.APIRoutes = []config.APIRoute{{Path: "/api/app", UpstreamPort: portOf(t, upstream.URL), StripPrefix: true}}
	r := New(cfg)

	do := func(path string) {
		hit = false
		req := httptest.NewRequest("GET", "http://example.dev"+path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
	}

	do("/api/apple")
	if hit {
		t.Errorf("prefix /api/app incorrectly matched /api/apple")
	}

	do("/api/app")
	if !hit {
		t.Errorf("prefix /api/app did not match exact /api/app")
	}

	do("/api/app/x")
	if !hit {
		t.Errorf("prefix /api/app did not match /api/app/x")
	}
}

func TestAPIRouteNoStrip(t *testing.T) {
	var gotPath string
	upstream := servePath(t, new(bool), &gotPath)

	cfg := baseConfig()
	cfg.Sites = nil
	cfg.APIRoutes = []config.APIRoute{{Path: "/api/app/", UpstreamPort: portOf(t, upstream.URL), StripPrefix: false}}
	r := New(cfg)

	req := httptest.NewRequest("GET", "http://example.dev/api/app/status", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if gotPath != "/api/app/status" {
		t.Errorf("upstream saw path %q, want /api/app/status", gotPath)
	}
}

func TestSubdomainProxy(t *testing.T) {
	var hit bool
	upstream := servePath(t, &hit, nil)

	cfg := baseConfig()
	cfg.Sites = []config.Site{{Hostname: "app.example.dev", UpstreamPort: portOf(t, upstream.URL)}}
	cfg.APIRoutes = nil
	r := New(cfg)

	req := httptest.NewRequest("GET", "http://app.example.dev/anything", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if !hit {
		t.Errorf("subdomain request did not reach upstream")
	}

	// Different host falls through to static 404.
	hit = false
	req = httptest.NewRequest("GET", "http://other.example.dev/", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if hit {
		t.Errorf("unknown host leaked to upstream")
	}
	if rec.Code != 404 {
		t.Errorf("unknown host: code=%d, want 404", rec.Code)
	}
}

func TestStaticFallback(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(filepath.Join(dir, "hello.txt"), "hi"); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig()
	cfg.Sites = nil
	cfg.APIRoutes = nil
	cfg.StaticRoot = dir
	r := New(cfg)

	req := httptest.NewRequest("GET", "http://example.dev/hello.txt", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "hi" {
		t.Errorf("static fallback: code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestReloadStaticRoot(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	writeFile(filepath.Join(dir1, "one.txt"), "one")
	writeFile(filepath.Join(dir2, "two.txt"), "two")

	cfg := baseConfig()
	cfg.Sites = nil
	cfg.APIRoutes = nil
	cfg.StaticRoot = dir1
	r := New(cfg)

	get := func(path string) int {
		req := httptest.NewRequest("GET", "http://example.dev/"+path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	if get("one.txt") != 200 {
		t.Errorf("expected one.txt served from initial static root")
	}

	// Reload with a new static root; cached file server must refresh.
	cfg2 := baseConfig()
	cfg2.Sites = nil
	cfg2.APIRoutes = nil
	cfg2.StaticRoot = dir2
	r.Reload(cfg2)

	if get("two.txt") != 200 {
		t.Errorf("expected two.txt served after reload (cached file server not refreshed)")
	}
	if get("one.txt") != 404 {
		t.Errorf("expected one.txt gone after static root change")
	}
}

func TestXForwardedFor(t *testing.T) {
	var xff string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		xff = r.Header.Get("X-Forwarded-For")
	}))
	t.Cleanup(upstream.Close)

	cfg := baseConfig()
	cfg.Sites = []config.Site{{Hostname: "app.example.dev", UpstreamPort: portOf(t, upstream.URL)}}
	cfg.APIRoutes = nil
	r := New(cfg)

	req := httptest.NewRequest("GET", "http://app.example.dev/", nil)
	req.RemoteAddr = "203.0.113.7:12345"
	// NewSingleHostReverseProxy already appends the client IP to
	// X-Forwarded-For; simulate a pre-existing chain from an earlier hop.
	req.Header.Set("X-Forwarded-For", "198.51.100.9")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if xff != "198.51.100.9, 203.0.113.7" {
		t.Errorf("X-Forwarded-For = %q, want chain preserved + client appended", xff)
	}
}

func TestSubdomainNoPrefixBoundaryIssue(t *testing.T) {
	// A site hostname must match exactly, not as a prefix.
	var hit bool
	upstream := servePath(t, &hit, nil)

	cfg := baseConfig()
	cfg.Sites = []config.Site{{Hostname: "app.example.dev", UpstreamPort: portOf(t, upstream.URL)}}
	cfg.APIRoutes = nil
	r := New(cfg)

	req := httptest.NewRequest("GET", "http://app.example.dev.evil.com/", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if hit {
		t.Errorf("hostname suffix attack: app.example.dev.evil.com reached app upstream")
	}
	_ = fmt.Sprintf
}
