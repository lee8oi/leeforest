package router

import (
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"

	"github.com/lee8oi/leeforest/internal/config"
)

// Router wraps an http.ServeMux with vhost and API route awareness.
type Router struct {
	mux        *http.ServeMux
	staticRoot string
	mu         sync.RWMutex
	sites      map[string]*httputil.ReverseProxy
	apiRoutes  []apiEntry
	fileServer http.Handler
}

type apiEntry struct {
	prefix      string
	proxy       *httputil.ReverseProxy
	stripPrefix bool
}

// New creates a Router configured from the given Config.
func New(cfg *config.Config) *Router {
	r := &Router{
		mux:   http.NewServeMux(),
		sites: make(map[string]*httputil.ReverseProxy),
	}

	r.build(cfg)
	r.mux.HandleFunc("/", r.handle)

	return r
}

// build constructs the proxy map and API routes from config.
func (r *Router) build(cfg *config.Config) {
	// Build new state outside the lock, then swap atomically.
	type state struct {
		staticRoot string
		sites      map[string]*httputil.ReverseProxy
		apiRoutes  []apiEntry
	}

	newState := state{
		staticRoot: cfg.StaticRoot,
		sites:      make(map[string]*httputil.ReverseProxy),
	}

	// Build subdomain proxy map
	for _, site := range cfg.Sites {
		target, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", site.UpstreamPort))
		if err != nil {
			log.Printf("Router: skipping site %s: invalid upstream target: %v", site.Hostname, err)
			continue
		}
		newState.sites[site.Hostname] = newProxy(target)
	}

	// Build API route entries
	for _, route := range cfg.APIRoutes {
		target, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", route.UpstreamPort))
		if err != nil {
			log.Printf("Router: skipping api route %s: invalid upstream target: %v", route.Path, err)
			continue
		}
		newState.apiRoutes = append(newState.apiRoutes, apiEntry{
			prefix:      route.Path,
			proxy:       newProxy(target),
			stripPrefix: route.StripPrefix,
		})
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.staticRoot = newState.staticRoot
	r.sites = newState.sites
	r.apiRoutes = newState.apiRoutes

	// Cache the file server instance; rebuilt on every config reload
	// when static_root may change (Task 5 fix).
	r.fileServer = http.FileServer(http.Dir(r.staticRoot))
}

// Reload updates the router with new config. Thread-safe.
func (r *Router) Reload(cfg *config.Config) {
	r.build(cfg)
}

// newProxy creates a ReverseProxy for the given target.
//
// X-Forwarded-For: Go's ReverseProxy already appends the immediate client
// IP to any existing chain, and with Go 1.26's default Rewrite handling it
// also sanitizes inbound X-Forwarded-* headers. Adding a manual append in
// a custom Director caused the client IP to appear twice, so we rely on
// the stdlib behavior.
func newProxy(target *url.URL) *httputil.ReverseProxy {
	return httputil.NewSingleHostReverseProxy(target)
}

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mux.ServeHTTP(w, req)
}

// pathMatches reports whether path begins with prefix at a component
// boundary: "/api/app/" matches "/api/app/" and "/api/app/x", but
// "/api/app" (no trailing slash) does not match "/api/apple".
func pathMatches(path, prefix string) bool {
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	if prefix == "/" || strings.HasSuffix(prefix, "/") {
		return true
	}
	// Prefix is a path segment without trailing slash: require an exact
	// match or a following component boundary.
	return len(path) == len(prefix) || path[len(prefix)] == '/'
}

func (r *Router) handle(w http.ResponseWriter, req *http.Request) {
	// 1. Check subdomain proxies first
	host := strings.SplitN(req.Host, ":", 2)[0]

	r.mu.RLock()
	proxy, ok := r.sites[host]
	if ok {
		r.mu.RUnlock()
		proxy.ServeHTTP(w, req)
		return
	}
	r.mu.RUnlock()

	// 2. Check API path routes
	r.mu.RLock()
	apiRoutes := make([]apiEntry, len(r.apiRoutes))
	copy(apiRoutes, r.apiRoutes)
	r.mu.RUnlock()

	for _, entry := range apiRoutes {
		if pathMatches(req.URL.Path, entry.prefix) {
			if entry.stripPrefix {
				req.URL.Path = strings.TrimPrefix(req.URL.Path, entry.prefix)
			}
			entry.proxy.ServeHTTP(w, req)
			return
		}
	}

	// 3. Fall back to cached static file server
	r.mu.RLock()
	fs := r.fileServer
	r.mu.RUnlock()
	if fs == nil {
		http.NotFound(w, req)
		return
	}
	fs.ServeHTTP(w, req)
}
