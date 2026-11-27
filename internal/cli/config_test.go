package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

func resetViper(t *testing.T) {
	t.Helper()
	viper.Reset()
	RegisterEnvBindings()
}

func TestLoadConfig_DefaultsAndEnv(t *testing.T) {
	resetViper(t)
	cfgDir := t.TempDir()
	t.Setenv("CONDUIT_CONFIG", cfgDir)
	t.Setenv("CONDUIT_SERVER_URL", "https://conduit.example.com/")
	t.Setenv("CONDUIT_CA_CERT", "/etc/conduit/ca.pem")
	t.Setenv("CONDUIT_INSECURE", "true")
	t.Setenv("CONDUIT_JUMP_IDENTITY", "/home/user/.ssh/id_bastion")

	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig: unexpected error: %v", err)
	}

	if cfg.ServerURL != "https://conduit.example.com" {
		t.Errorf("ServerURL = %q, want %q", cfg.ServerURL, "https://conduit.example.com")
	}
	if cfg.CACert != "/etc/conduit/ca.pem" {
		t.Errorf("CACert = %q, want /etc/conduit/ca.pem", cfg.CACert)
	}
	if !cfg.Insecure {
		t.Errorf("Insecure = false, want true")
	}
	if cfg.JumpIdentity != "/home/user/.ssh/id_bastion" {
		t.Errorf("JumpIdentity = %q", cfg.JumpIdentity)
	}
	if cfg.LogLevel != "silent" {
		t.Errorf("LogLevel = %q, want silent", cfg.LogLevel)
	}
	if cfg.KnownHosts == "" {
		t.Error("KnownHosts should have a default value")
	}
	if cfg.ConfigDir != cfgDir {
		t.Errorf("ConfigDir = %q, want %q", cfg.ConfigDir, cfgDir)
	}
}

func TestLoadConfig_FromFile(t *testing.T) {
	resetViper(t)
	tmpDir := t.TempDir()
	t.Setenv("CONDUIT_CONFIG", tmpDir)
	configPath := filepath.Join(tmpDir, "config.yaml")
	content := `
server:
  url: "https://conduit.file.example.com:8443/"
  ca_cert: "$HOME/ca.crt"
  insecure: false
ssh:
  known_hosts: "$HOME/.ssh/known_hosts"
  jump_identity: "$HOME/.ssh/id_jump"
log:
  level: "debug"
`
	if err := os.WriteFile(configPath, []byte(content), 0600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig: unexpected error: %v", err)
	}

	if cfg.ServerURL != "https://conduit.file.example.com:8443" {
		t.Errorf("ServerURL = %q", cfg.ServerURL)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug", cfg.LogLevel)
	}
	if cfg.JumpIdentity == "" {
		t.Error("JumpIdentity should be set from config.yaml")
	}
}

func TestResolveConfigDir_Priority(t *testing.T) {
	t.Setenv("CONDUIT_CONFIG", "/tmp/custom-conduit")
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")
	dir, err := ResolveConfigDir()
	if err != nil || dir != "/tmp/custom-conduit" {
		t.Fatalf("got %q, %v; want /tmp/custom-conduit", dir, err)
	}

	t.Setenv("CONDUIT_CONFIG", "")
	dir, err = ResolveConfigDir()
	if err != nil || dir != filepath.Join("/tmp/xdg", "conduit") {
		t.Fatalf("got %q, %v; want /tmp/xdg/conduit", dir, err)
	}
}
