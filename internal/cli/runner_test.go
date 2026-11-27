package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

func TestWriteSSHConfig_DirectAndKnownHosts(t *testing.T) {
	cfg := &Config{KnownHosts: "/fallback/known_hosts"}
	r := &Runner{cfg: cfg, logger: newTestLogger()}

	tmpDir := t.TempDir()
	cfgPath, err := r.writeSSHConfig(tmpDir, SSHArgs{
		Material: &CertCache{
			Host:          "10.0.1.5",
			Port:          2222,
			SSHUsername:   "ubuntu",
			PrivateKeyPEM: "PRIVATE-KEY",
			Certificate:   "ssh-ed25519-cert-v01@openssh.com AAAAC3...",
			KnownHosts:    "[10.0.1.5]:2222 ssh-ed25519 AAAAC3...",
		},
	})
	if err != nil {
		t.Fatalf("writeSSHConfig: %v", err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	for _, want := range []string{
		"Host target",
		"HostName 10.0.1.5",
		"Port 2222",
		"User ubuntu",
		"IdentityFile " + filepath.Join(tmpDir, "target_key"),
		"CertificateFile " + filepath.Join(tmpDir, "target_cert"),
		"UserKnownHostsFile " + filepath.Join(tmpDir, "known_hosts"),
		"StrictHostKeyChecking yes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ssh_config missing %q:\n%s", want, out)
		}
	}
	khRaw, err := os.ReadFile(filepath.Join(tmpDir, "known_hosts"))
	if err != nil || !strings.Contains(string(khRaw), "[10.0.1.5]:2222") {
		t.Fatalf("unexpected temp known_hosts: %q err=%v", string(khRaw), err)
	}
}

func TestWriteSSHConfig_JumpVaultAndPubkey(t *testing.T) {
	cfg := &Config{KnownHosts: "/fallback/known_hosts"}
	r := &Runner{cfg: cfg, logger: newTestLogger()}

	// Vault jump
	tmpDir := t.TempDir()
	cfgPath, err := r.writeSSHConfig(tmpDir, SSHArgs{
		Material: &CertCache{
			Host:            "10.0.2.5",
			Port:            22,
			SSHUsername:     "app",
			PrivateKeyPEM:   "TARGET-KEY",
			Certificate:     "TARGET-CERT",
			JumpHost:        "bastion.example.com",
			JumpPort:        2222,
			JumpUsername:    "jump",
			JumpAuthType:    "vault",
			JumpPrivateKey:  "JUMP-KEY",
			JumpCertificate: "JUMP-CERT",
		},
	})
	if err != nil {
		t.Fatalf("writeSSHConfig vault jump: %v", err)
	}
	raw, _ := os.ReadFile(cfgPath)
	out := string(raw)
	if !strings.Contains(out, "ProxyJump conduit-jump-0") || !strings.Contains(out, "CertificateFile "+filepath.Join(tmpDir, "conduit-jump-0_cert")) {
		t.Fatalf("unexpected vault jump config:\n%s", out)
	}
	if !strings.Contains(out, "UserKnownHostsFile /fallback/known_hosts") {
		t.Fatalf("expected fallback known_hosts when server known_hosts is empty:\n%s", out)
	}
	if strings.Contains(out, "StrictHostKeyChecking yes") {
		t.Fatalf("unexpected StrictHostKeyChecking yes when server known_hosts is empty:\n%s", out)
	}

	// Vault jump with server-distributed known_hosts sets StrictHostKeyChecking yes on both jump and target blocks
	tmpDirStrict := t.TempDir()
	cfgPathStrict, err := r.writeSSHConfig(tmpDirStrict, SSHArgs{
		Material: &CertCache{
			Host:            "10.0.2.5",
			Port:            22,
			SSHUsername:     "app",
			PrivateKeyPEM:   "TARGET-KEY",
			Certificate:     "TARGET-CERT",
			JumpHost:        "bastion.example.com",
			JumpPort:        2222,
			JumpUsername:    "jump",
			JumpAuthType:    "vault",
			JumpPrivateKey:  "JUMP-KEY",
			JumpCertificate: "JUMP-CERT",
			KnownHosts:      "10.0.2.5 ssh-ed25519 AAAA\n[bastion.example.com]:2222 ssh-ed25519 BBBB",
		},
	})
	if err != nil {
		t.Fatalf("writeSSHConfig strict jump: %v", err)
	}
	rawStrict, _ := os.ReadFile(cfgPathStrict)
	outStrict := string(rawStrict)
	partsStrict := strings.Split(outStrict, "Host target")
	if len(partsStrict) != 2 {
		t.Fatalf("expected jump and target sections:\n%s", outStrict)
	}
	for idx, sec := range partsStrict {
		if !strings.Contains(sec, "UserKnownHostsFile "+filepath.Join(tmpDirStrict, "known_hosts")) || !strings.Contains(sec, "StrictHostKeyChecking yes") {
			t.Fatalf("section %d missing temp known_hosts or StrictHostKeyChecking yes:\n%s", idx, sec)
		}
	}

	// Pubkey jump without --jump-identity: omits IdentityFile on jump block (delegates to ssh-agent/default keys)
	tmpDir2 := t.TempDir()
	cfgPath2, err := r.writeSSHConfig(tmpDir2, SSHArgs{
		Material: &CertCache{
			Host:          "10.0.2.5",
			Port:          22,
			SSHUsername:   "app",
			PrivateKeyPEM: "TARGET-KEY",
			Certificate:   "TARGET-CERT",
			JumpHost:      "bastion.example.com",
			JumpPort:      22,
			JumpUsername:  "ec2-user",
			JumpAuthType:  "pubkey",
		},
	})
	if err != nil {
		t.Fatalf("writeSSHConfig pubkey jump default agent: %v", err)
	}
	raw2, _ := os.ReadFile(cfgPath2)
	jumpSection := strings.Split(string(raw2), "Host target")[0]
	if strings.Contains(jumpSection, "IdentityFile") || strings.Contains(jumpSection, "CertificateFile") {
		t.Fatalf("pubkey jump without --jump-identity should omit IdentityFile:\n%s", jumpSection)
	}
}

func TestWriteSSHConfig_RejectsInjection(t *testing.T) {
	cfg := &Config{KnownHosts: "/tmp/known_hosts"}
	r := &Runner{cfg: cfg, logger: newTestLogger()}

	for _, tc := range []struct{ user, host string }{
		{"alice\nProxyCommand evil", "host.example.com"},
		{"-oProxyCommand=evil", "host.example.com"},
		{"alice", "host.example.com\nProxyCommand evil"},
		{"alice", "-oProxyCommand=evil"},
	} {
		tmpDir := t.TempDir()
		_, err := r.writeSSHConfig(tmpDir, SSHArgs{
			Material: &CertCache{
				Host:          tc.host,
				Port:          22,
				SSHUsername:   tc.user,
				PrivateKeyPEM: "k",
				Certificate:   "c",
			},
		})
		if err == nil {
			t.Errorf("expected error for user=%q host=%q, got nil", tc.user, tc.host)
		}
	}
}

func TestDecryptPrivateKey(t *testing.T) {
	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}

	passphrase := []byte("test-passphrase")
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(privKey, "", passphrase)
	if err != nil {
		t.Fatalf("marshal encrypted private key: %v", err)
	}
	keyData := pem.EncodeToMemory(pemBlock)

	decrypted, err := decryptPrivateKey(keyData, passphrase)
	if err != nil {
		t.Fatalf("decryptPrivateKey: unexpected error: %v", err)
	}

	if _, err := ssh.ParseRawPrivateKey(decrypted); err != nil {
		t.Errorf("parsed decrypted key: %v", err)
	}
	if _, err := decryptPrivateKey(keyData, []byte("wrong")); err == nil {
		t.Fatal("expected error for wrong passphrase")
	}
}

func TestRunner_Run_SSHNotFoundAndExitCodeAndPubkeyPassphrase(t *testing.T) {
	t.Run("ssh not found", func(t *testing.T) {
		t.Setenv("PATH", "/nonexistent")
		if _, err := NewRunner(&Config{}, newTestLogger()); err == nil {
			t.Fatal("expected error when ssh is not found")
		}
	})

	fakeSSH := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(fakeSSH, []byte("#!/bin/sh\nexit 42\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeSSH)+":"+os.Getenv("PATH"))

	_, privKey, _ := ed25519.GenerateKey(rand.Reader)
	pemBlock, _ := ssh.MarshalPrivateKeyWithPassphrase(privKey, "", []byte("secret"))
	idPath := filepath.Join(t.TempDir(), "id_jump")
	if err := os.WriteFile(idPath, pem.EncodeToMemory(pemBlock), 0600); err != nil {
		t.Fatal(err)
	}

	r, err := NewRunner(&Config{KnownHosts: filepath.Join(t.TempDir(), "kh")}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	code, err := r.Run(context.Background(), SSHArgs{
		Material: &CertCache{
			Host:          "10.0.0.10",
			Port:          22,
			SSHUsername:   "ubuntu",
			PrivateKeyPEM: "TARGET-KEY",
			Certificate:   "TARGET-CERT",
			JumpHost:      "bastion",
			JumpPort:      22,
			JumpUsername:  "ec2-user",
			JumpAuthType:  "pubkey",
			KnownHosts:    "10.0.0.10 ssh-ed25519 AAAA",
		},
		JumpIdentity:   idPath,
		JumpPassphrase: "secret",
	})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if code != 42 {
		t.Errorf("exit code = %d, want 42", code)
	}
}

func TestResolveTargetAndCertCacheAndWipe(t *testing.T) {
	dests := []Destination{
		{
			Target:  Target{ID: "t1", Name: "web-prod", Host: "10.0.1.10", Port: 22},
			Account: Account{ID: "a1", TargetID: "t1", Username: "ubuntu", AuthType: "vault"},
		},
		{
			Target:  Target{ID: "t1", Name: "web-prod", Host: "10.0.1.10", Port: 22},
			Account: Account{ID: "a2", TargetID: "t1", Username: "deploy", AuthType: "vault"},
		},
		{
			Target:  Target{ID: "t2", Name: "db", Host: "10.0.2.20", Port: 2222},
			Account: Account{ID: "a3", TargetID: "t2", Username: "postgres", AuthType: "vault"},
		},
	}

	// (a) exact account_id
	d, err := ResolveTarget(dests, "a3", "")
	if err != nil || d.Account.ID != "a3" {
		t.Fatalf("expected a3, got %+v err=%v", d, err)
	}
	// (b) user@target_name and user@host:port
	d, err = ResolveTarget(dests, "deploy@web-prod", "")
	if err != nil || d.Account.ID != "a2" {
		t.Fatalf("expected a2, got %+v err=%v", d, err)
	}
	d, err = ResolveTarget(dests, "postgres@10.0.2.20:2222", "")
	if err != nil || d.Account.ID != "a3" {
		t.Fatalf("expected a3, got %+v err=%v", d, err)
	}
	// (c) target_name with multiple accounts fails with candidates unless --account is given
	if _, err := ResolveTarget(dests, "web-prod", ""); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous error, got %v", err)
	}
	d, err = ResolveTarget(dests, "web-prod", "ubuntu")
	if err != nil || d.Account.ID != "a1" {
		t.Fatalf("expected a1 with --account ubuntu, got %+v err=%v", d, err)
	}

	// Cache hit/expiry/wipe
	cfgDir := t.TempDir()
	now := time.Now().Unix()
	entry := &CertCache{
		AccountID:     "a1",
		TargetID:      "t1",
		TargetName:    "web-prod",
		Host:          "10.0.1.10",
		Port:          22,
		SSHUsername:   "ubuntu",
		PrivateKeyPEM: "SECRET-PEM",
		Certificate:   "CERT",
		KnownHosts:    "10.0.1.10 ssh-ed25519 AAAA",
		ExpiresAt:     now + 12*3600,
	}
	if err := SaveSession(cfgDir, Session{ServerURL: "https://conduit.test", Token: "tok", ExpiresAt: now + 3600, Login: "alice"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveCertCache(cfgDir, "https://conduit.test", "alice", "a1", entry); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(CachePath(cfgDir, "https://conduit.test", "alice", "a1"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 cache file, got %v err=%v", info.Mode().Perm(), err)
	}

	// Hit when expires_at > now + 60
	if got, ok := LoadValidCertCache(cfgDir, "https://conduit.test", "alice", "a1", &dests[0], now); !ok || got.Certificate != "CERT" {
		t.Fatalf("expected cache hit, got ok=%v", ok)
	}
	// Miss within 60s margin
	if _, ok := LoadValidCertCache(cfgDir, "https://conduit.test", "alice", "a1", &dests[0], entry.ExpiresAt-30); ok {
		t.Fatal("expected cache miss within 60s expiry margin")
	}

	// WipeSessionAndCache removes session.json and cache files
	if err := WipeSessionAndCache(cfgDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(SessionPath(cfgDir)); !os.IsNotExist(err) {
		t.Fatalf("expected session.json removed, got %v", err)
	}
	if _, err := os.Stat(CachePath(cfgDir, "https://conduit.test", "alice", "a1")); !os.IsNotExist(err) {
		t.Fatalf("expected cache file removed, got %v", err)
	}
	_ = bytes.Contains
}
