package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/lee8oi/leeforest/internal/config"
	"github.com/lee8oi/leeforest/internal/router"
)

const (
	pidFilePath = "/opt/leeforest/leeforest.pid"
	configPath  = "/opt/leeforest/config.json"
)

// Server manages the HTTPS and HTTP listeners with Autocert.
type Server struct {
	cfg       *config.Config
	router    *router.Router
	apps      map[string]*appInfo
	appCtx    context.Context
	appCancel context.CancelFunc
	manager   *autocert.Manager
	mu        sync.RWMutex
}

type appInfo struct {
	cancel context.CancelFunc
	pid    int
}

// New creates a Server from config.
func New(cfg *config.Config) *Server {
	return &Server{
		cfg:    cfg,
		router: router.New(cfg),
		apps:   make(map[string]*appInfo),
	}
}

// hostPolicy returns a dynamic Autocert HostPolicy that checks against
// the server's current config. Called on every TLS handshake.
func (s *Server) hostPolicy(ctx context.Context, host string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	allowed := map[string]bool{
		s.cfg.Domain:          true,
		"www." + s.cfg.Domain: true,
	}
	for _, site := range s.cfg.Sites {
		if site.Hostname != "" {
			allowed[site.Hostname] = true
		}
	}

	if !allowed[host] {
		return fmt.Errorf("acme/autocert: host %q not in whitelist", host)
	}

	return nil
}

// spawnApp runs a child binary and restarts it if it exits, with exponential
// backoff on repeated failures. It exits when its individual context is cancelled.
func (s *Server) spawnApp(parentCtx context.Context, binary string, wg *sync.WaitGroup) {
	// Each app gets its own cancellable context derived from the parent
	appCtx, appCancel := context.WithCancel(parentCtx)

	info := &appInfo{
		cancel: appCancel,
	}

	s.mu.Lock()
	s.apps[binary] = info
	s.mu.Unlock()

	defer func() {
		appCancel()
		s.mu.Lock()
		delete(s.apps, binary)
		s.mu.Unlock()
		if wg != nil {
			wg.Done()
		}
	}()

	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		select {
		case <-appCtx.Done():
			log.Printf("Stopping app supervisor for %s", binary)
			return
		default:
		}

		cmd := exec.CommandContext(appCtx, binary)

		// Terminate gracefully with SIGTERM on context cancellation,
		// escalating to SIGKILL after gracePeriod if the app ignores it.
		gracePeriod := 5 * time.Second
		cmd.Cancel = func() error {
			log.Printf("Terminating app %s (PID %d)...", binary, cmd.Process.Pid)
			return cmd.Process.Signal(syscall.SIGTERM)
		}
		cmd.WaitDelay = gracePeriod

		stdoutPipe, err := cmd.StdoutPipe()
		if err != nil {
			log.Printf("Failed to create stdout pipe for %s: %v", binary, err)
			sleepWithContext(appCtx, backoff)
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}

		stderrPipe, err := cmd.StderrPipe()
		if err != nil {
			log.Printf("Failed to create stderr pipe for %s: %v", binary, err)
			sleepWithContext(appCtx, backoff)
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}

		go io.Copy(os.Stdout, stdoutPipe)
		go io.Copy(os.Stderr, stderrPipe)

		if err := cmd.Start(); err != nil {
			log.Printf("Failed to start %s: %v", binary, err)
			sleepWithContext(appCtx, backoff)
			backoff = nextBackoff(backoff, maxBackoff)
			continue
		}

		s.mu.Lock()
		info.pid = cmd.Process.Pid
		s.mu.Unlock()
		log.Printf("Started app: %s (PID %d)", binary, cmd.Process.Pid)

		err = cmd.Wait()

		if appCtx.Err() != nil {
			log.Printf("App %s stopped during shutdown", binary)
			return
		}

		if err != nil {
			log.Printf("%s exited with error: %v", binary, err)
		} else {
			log.Printf("%s exited cleanly", binary)
		}

		log.Printf("Restarting %s in %v...", binary, backoff)
		sleepWithContext(appCtx, backoff)
		backoff = nextBackoff(backoff, maxBackoff)
	}
}

// stopApp gracefully terminates a running child app.
func (s *Server) stopApp(binary string) error {
	s.mu.Lock()
	info, ok := s.apps[binary]
	s.mu.Unlock()

	if !ok {
		return fmt.Errorf("app not found: %s", binary)
	}

	s.mu.Lock()
	pid := info.pid
	s.mu.Unlock()
	log.Printf("Stopping app: %s (PID %d)", binary, pid)
	info.cancel()
	return nil
}

// reconcileApps compares config.Sites against running apps and starts/stops as needed.
func (s *Server) reconcileApps(ctx context.Context) error {
	s.mu.RLock()
	runningApps := make(map[string]bool)
	for binary := range s.apps {
		runningApps[binary] = true
	}
	sites := make([]config.Site, len(s.cfg.Sites))
	copy(sites, s.cfg.Sites)
	s.mu.RUnlock()

	requiredApps := make(map[string]bool)

	for _, site := range sites {
		if site.BinaryPath == "" {
			continue
		}
		requiredApps[site.BinaryPath] = true

		if runningApps[site.BinaryPath] {
			continue
		}

		// Start new app
		go s.spawnApp(ctx, site.BinaryPath, nil)
	}

	// Stop removed apps
	for binary := range runningApps {
		if !requiredApps[binary] {
			if err := s.stopApp(binary); err != nil {
				log.Printf("Failed to stop app %s: %v", binary, err)
			}
		}
	}

	// Wait briefly for new apps to start
	time.Sleep(500 * time.Millisecond)

	return nil
}

// writePIDFile writes the current process PID to the PID file.
func (s *Server) writePIDFile() error {
	return os.WriteFile(pidFilePath, []byte(fmt.Sprintf("%d", os.Getpid())), 0644)
}

// reload loads a fresh config and reconciles child apps.
func (s *Server) reload() error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()

	// Hot-swap router with new config (thread-safe, no pointer replacement)
	s.router.Reload(cfg)

	// Reconcile child apps using the existing app context
	s.mu.RLock()
	ctx := s.appCtx
	s.mu.RUnlock()

	if err := s.reconcileApps(ctx); err != nil {
		return fmt.Errorf("reconciling apps: %w", err)
	}

	log.Printf("Config reloaded. Active sites:")
	for _, site := range cfg.Sites {
		if site.Hostname != "" {
			log.Printf("  - %s (port %d)", site.Hostname, site.UpstreamPort)
		}
	}

	return nil
}

// sleepWithContext blocks for d, but returns early if ctx is cancelled.
func sleepWithContext(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// nextBackoff doubles the backoff duration up to max.
func nextBackoff(current, max time.Duration) time.Duration {
	next := current * 2
	if next > max {
		return max
	}
	return next
}

// Start launches both HTTP and HTTPS listeners. Blocks until stopped.
func (s *Server) Start() error {
	// Write PID file
	if err := s.writePIDFile(); err != nil {
		return fmt.Errorf("writing PID file: %w", err)
	}
	defer os.Remove(pidFilePath)

	// Ensure cert cache directory exists
	if err := os.MkdirAll(s.cfg.CertCache, 0700); err != nil {
		return fmt.Errorf("creating cert cache dir: %w", err)
	}

	// Configure Autocert manager with dynamic host policy
	manager := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(s.cfg.CertCache),
		HostPolicy: s.hostPolicy,
	}
	s.manager = manager

	// Create app context that lives for the server lifetime
	appCtx, appCancel := context.WithCancel(context.Background())
	s.appCtx = appCtx
	s.appCancel = appCancel

	// HTTPS server with Autocert TLS config
	httpsServer := &http.Server{
		Addr:         s.cfg.ListenHTTPS,
		Handler:      s.router,
		TLSConfig:    manager.TLSConfig(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// HTTP server: ACME challenges pass through, everything else redirects
	var httpHandler http.Handler
	if s.cfg.RedirectHTTP {
		httpHandler = manager.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			target := "https://" + r.Host + r.URL.RequestURI()
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		}))
	} else {
		httpHandler = manager.HTTPHandler(nil)
	}

	httpServer := &http.Server{
		Addr:         s.cfg.ListenHTTP,
		Handler:      httpHandler,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
	}

	// Spawn initial child apps (deduplicated by binary path)
	var initialWg sync.WaitGroup
	spawned := make(map[string]bool)
	for _, site := range s.cfg.Sites {
		if site.BinaryPath != "" && !spawned[site.BinaryPath] {
			spawned[site.BinaryPath] = true
			initialWg.Add(1)
			go s.spawnApp(appCtx, site.BinaryPath, &initialWg)
		}
	}

	// Setup shutdown signal handling
	shutdownChan := make(chan os.Signal, 1)
	signal.Notify(shutdownChan, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	// Shared error channel for server errors
	errChan := make(chan error, 2)

	// Start HTTP listener
	go func() {
		log.Printf("HTTP listening on %s", s.cfg.ListenHTTP)
		err := httpServer.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errChan <- fmt.Errorf("HTTP server error: %w", err)
		}
	}()

	// Start HTTPS listener
	go func() {
		log.Printf("HTTPS listening on %s", s.cfg.ListenHTTPS)
		err := httpsServer.ListenAndServeTLS("", "")
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errChan <- fmt.Errorf("HTTPS server error: %w", err)
		}
	}()

	// Wait for signals or fatal listener errors in a loop for SIGHUP
	for {
		select {
		case sig := <-shutdownChan:
			switch sig {
			case syscall.SIGHUP:
				log.Println("Received SIGHUP, reloading config...")
				if err := s.reload(); err != nil {
					log.Printf("Config reload failed: %v", err)
				}
			case syscall.SIGINT, syscall.SIGTERM:
				log.Printf("Received signal %v, shutting down...", sig)
				goto shutdown
			}
		case err := <-errChan:
			// A listener died (port stolen, bind failure, etc.).
			// Exit so systemd Restart=always recovers the gateway.
			log.Printf("Fatal: %v", err)
			goto shutdown
		}
	}

shutdown:
	if shutdownErr := s.shutdown(&initialWg, httpServer, httpsServer); shutdownErr != nil {
		return shutdownErr
	}
	return nil
}

// shutdown stops child apps and both HTTP listeners gracefully.
func (s *Server) shutdown(wg *sync.WaitGroup, httpServer, httpsServer *http.Server) error {
	// Cancel child apps
	s.appCancel()
	wg.Wait()
	log.Println("All child apps stopped.")

	// Shut down HTTP servers with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	httpServer.Shutdown(ctx)
	httpsServer.Shutdown(ctx)

	log.Println("Shutdown complete.")
	return nil
}
