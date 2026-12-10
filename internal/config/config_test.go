package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const validConfig = `
{
  "domain": "example.dev",
  "static_root": "/srv/www",
  "cert_cache": "/srv/certs",
  "sites": [
    { "hostname": "app.example.dev", "upstream_port": 8081 }
  ],
  "api_routes": [
    { "path": "/api/app/", "upstream_port": 8081, "strip_prefix": true }
  ]
}
`

func TestLoadValid(t *testing.T) {
	cfg, err := Load(writeTestConfig(t, validConfig))
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if cfg.Domain != "example.dev" {
		t.Errorf("domain = %q, want example.dev", cfg.Domain)
	}
	if len(cfg.Sites) != 1 || cfg.Sites[0].Hostname != "app.example.dev" {
		t.Errorf("sites = %+v", cfg.Sites)
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := Load(writeTestConfig(t, `
{
  "domain": "example.dev",
  "static_root": "/srv/www",
  "cert_cache": "/srv/certs"
}`))
	if err != nil {
		t.Fatalf("minimal config rejected: %v", err)
	}
	if cfg.ListenHTTPS != ":443" {
		t.Errorf("ListenHTTPS default = %q, want :443", cfg.ListenHTTPS)
	}
	if cfg.ListenHTTP != ":80" {
		t.Errorf("ListenHTTP default = %q, want :80", cfg.ListenHTTP)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{"bad json", "{", "parsing config"},
		{"empty domain", `{"static_root": "/w", "cert_cache": "/c"}`, "domain is required"},
		{"empty static_root", `{"domain": "d.dev", "cert_cache": "/c"}`, "static_root is required"},
		{"empty cert_cache", `{"domain": "d.dev", "static_root": "/w"}`, "cert_cache is required"},
		{"empty site hostname", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"sites": [{"upstream_port": 80}]}`, "hostname is required"},
		{"site port zero", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"sites": [{"hostname": "a.d.dev", "upstream_port": 0}]}`, "must be between 1 and 65535"},
		{"site port too high", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"sites": [{"hostname": "a.d.dev", "upstream_port": 65536}]}`, "must be between 1 and 65535"},
		{"duplicate site hostname", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"sites": [{"hostname": "a.d.dev", "upstream_port": 80}, {"hostname": "a.d.dev", "upstream_port": 81}]}`,
			"duplicate hostname"},
		{"empty api path", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"api_routes": [{"upstream_port": 80}]}`, "path is required"},
		{"api port invalid", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"api_routes": [{"path": "/a/", "upstream_port": 70000}]}`, "must be between 1 and 65535"},
		{"duplicate api path", `{"domain": "d.dev", "static_root": "/w", "cert_cache": "/c",
			"api_routes": [{"path": "/a/", "upstream_port": 80}, {"path": "/a/", "upstream_port": 81}]}`,
			"duplicate path"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeTestConfig(t, tt.json))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.want)
			}
			if !contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.want)
			}
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load("/nonexistent/path/config.json")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}
