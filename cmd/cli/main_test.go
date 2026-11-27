package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nagayon-935/conduit/internal/cli"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestCLI_LoginListCacheSSHAndLogout(t *testing.T) {
	var certCalls atomic.Int32
	var logoutCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/cli/login":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["login"] != "alice" || req["password"] != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid login","code":"INVALID_LOGIN"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":      "cli-token-123",
				"expires_at": time.Now().Unix() + 24*3600,
				"user": map[string]any{
					"id": "alice", "login": "alice", "display_name": "Alice", "role": "user", "enabled": true,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/cli/targets":
			if r.Header.Get("Authorization") != "Bearer cli-token-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode([]cli.Destination{
				{
					Target:  cli.Target{ID: "t1", Name: "app-prod", Host: "10.0.1.50", Port: 22, Environment: "prod", Enabled: true},
					Account: cli.Account{ID: "a1", TargetID: "t1", Username: "ubuntu", AuthType: "vault", Enabled: true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/cli/certs":
			if r.Header.Get("Authorization") != "Bearer cli-token-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			certCalls.Add(1)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(cli.CertResponse{
				Certificate: "ssh-ed25519-cert-v01@openssh.com AAAAC3MockCert",
				ExpiresAt:   time.Now().Unix() + 12*3600,
				Target: cli.CertTarget{
					ID: "t1", Name: "app-prod", Host: "10.0.1.50", Port: 22, SSHUsername: "ubuntu", Environment: "prod",
				},
				KnownHosts: "10.0.1.50 ssh-ed25519 AAAAC3MockHostKey",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/cli/logout":
			logoutCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfgDir := t.TempDir()
	t.Setenv("CONDUIT_CONFIG", cfgDir)
	t.Setenv("CONDUIT_SERVER_URL", srv.URL)
	viper.Reset()
	cli.RegisterEnvBindings()

	// 1. Login
	loginOut := &bytes.Buffer{}
	loginErr := &bytes.Buffer{}
	loginCmd.SetIn(strings.NewReader("secret\n"))
	loginCmd.SetOut(loginOut)
	loginCmd.SetErr(loginErr)
	_ = loginCmd.Flags().Set("user", "alice")
	if err := runLogin(loginCmd, nil); err != nil {
		t.Fatalf("runLogin failed: %v", err)
	}
	if !strings.Contains(loginOut.String(), "Logged in as alice") {
		t.Fatalf("unexpected login output: %q", loginOut.String())
	}
	sessInfo, err := os.Stat(cli.SessionPath(cfgDir))
	if err != nil || sessInfo.Mode().Perm() != 0600 {
		t.Fatalf("session.json permission error: %v", err)
	}

	// 2. List targets
	listOut := &bytes.Buffer{}
	listCmd.SetOut(listOut)
	if err := runList(listCmd, nil); err != nil {
		t.Fatalf("runList failed: %v", err)
	}
	if !strings.Contains(listOut.String(), "app-prod") || !strings.Contains(listOut.String(), "ubuntu@10.0.1.50:22") {
		t.Fatalf("unexpected list output:\n%s", listOut.String())
	}

	// 3. SSH cache miss -> calls /api/cli/certs; cache hit -> does NOT call /api/cli/certs; --no-cache -> calls again.
	cfg, err := cli.LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	sess, client, err := loadActiveSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dests, err := client.Targets(context.Background(), sess.Token)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := cli.ResolveTarget(dests, "app-prod", "")
	if err != nil {
		t.Fatal(err)
	}

	mat1, hit1, err := prepareCertMaterial(context.Background(), client, cfg, sess, dest, false, newLogger("silent"))
	if err != nil || hit1 || certCalls.Load() != 1 {
		t.Fatalf("expected cache miss + 1 cert call, got hit=%v calls=%d err=%v", hit1, certCalls.Load(), err)
	}
	mat2, hit2, err := prepareCertMaterial(context.Background(), client, cfg, sess, dest, false, newLogger("silent"))
	if err != nil || !hit2 || certCalls.Load() != 1 || mat2.Certificate != mat1.Certificate {
		t.Fatalf("expected cache hit with no extra cert call, got hit=%v calls=%d err=%v", hit2, certCalls.Load(), err)
	}
	_, hit3, err := prepareCertMaterial(context.Background(), client, cfg, sess, dest, true, newLogger("silent"))
	if err != nil || hit3 || certCalls.Load() != 2 {
		t.Fatalf("expected --no-cache to force cert call, got hit=%v calls=%d err=%v", hit3, certCalls.Load(), err)
	}

	// Verify runner executes fake ssh with generated ssh_config.
	fakeSSHArgsFile := filepath.Join(t.TempDir(), "ssh_args")
	fakeSSH := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\nprintf '%s\n' \"$@\" > " + fakeSSHArgsFile + "\nexit 0\n"
	if err := os.WriteFile(fakeSSH, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(fakeSSH)+":"+os.Getenv("PATH"))
	runner, err := cli.NewRunner(cfg, newLogger("silent"))
	if err != nil {
		t.Fatal(err)
	}
	code, err := runner.Run(context.Background(), cli.SSHArgs{Material: mat2, SSHExtraArgs: []string{"uname", "-a"}})
	if err != nil || code != 0 {
		t.Fatalf("runner.Run failed: code=%d err=%v", code, err)
	}
	argsData, _ := os.ReadFile(fakeSSHArgsFile)
	if !strings.Contains(string(argsData), "target") || !strings.Contains(string(argsData), "uname") {
		t.Fatalf("unexpected ssh args:\n%s", string(argsData))
	}

	// 4. Logout calls /api/cli/logout and wipes session.json & cache/.
	logoutOut := &bytes.Buffer{}
	logoutCmd.SetOut(logoutOut)
	if err := runLogout(logoutCmd, nil); err != nil {
		t.Fatalf("runLogout failed: %v", err)
	}
	if logoutCalls.Load() != 1 {
		t.Fatalf("expected 1 logout call, got %d", logoutCalls.Load())
	}
	if _, err := os.Stat(cli.SessionPath(cfgDir)); !os.IsNotExist(err) {
		t.Fatalf("expected session.json wiped, got %v", err)
	}
	cacheFiles, _ := os.ReadDir(cli.CacheDir(cfgDir))
	if len(cacheFiles) != 0 {
		t.Fatalf("expected cache dir empty after logout, got %d files", len(cacheFiles))
	}
}

func TestClassifyErrorAndFlags(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"api 401", &cli.APIError{StatusCode: 401, Message: "unauth"}, exitAuthError},
		{"key generation", errors.New("generate key pair failed"), exitKeyError},
		{"ssh not found", errors.New("ssh command not found in PATH"), exitSSHNotFound},
		{"context canceled", context.Canceled, exitInterrupted},
		{"other", errors.New("some other error"), exitConfigError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ee := classifyError(tt.err)
			var got *exitError
			if !errors.As(ee, &got) || got.code != tt.want {
				t.Fatalf("got %+v, want code %d", got, tt.want)
			}
		})
	}

	v := viper.New()
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().String("foo", "", "")
	bindPFlag(v, cmd, "test.key", "foo")
	_ = cmd.Flags().Set("foo", "bar")
	if v.GetString("test.key") != "bar" {
		t.Fatalf("expected bar, got %q", v.GetString("test.key"))
	}

	var buf bytes.Buffer
	printTargets(&buf, nil)
	if !strings.Contains(buf.String(), "No authorized targets") {
		t.Fatalf("unexpected empty targets output: %q", buf.String())
	}
	_ = io.Discard
}
