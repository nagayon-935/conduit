package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nagayon-935/conduit/internal/control"
	"github.com/nagayon-935/conduit/internal/sshconn"
	"github.com/nagayon-935/conduit/internal/vault"
	"golang.org/x/crypto/ssh"
)

func cliRequest(t *testing.T, routes http.Handler, token, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, "http://conduit.test"+path, bytes.NewReader(data))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	return w
}

type signingVault struct {
	caSigner ssh.Signer
	ttl      time.Duration
}

func newSigningVault(t *testing.T, ttl time.Duration) *signingVault {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return &signingVault{caSigner: signer, ttl: ttl}
}

func (v *signingVault) SignPublicKey(_ context.Context, publicKey, principal string, opts vault.SignOptions) (string, error) {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(publicKey))
	if err != nil {
		return "", err
	}
	now := uint64(time.Now().Unix())
	cert := &ssh.Certificate{
		Key:             pub,
		Serial:          1,
		CertType:        ssh.UserCert,
		KeyId:           opts.KeyID,
		ValidPrincipals: []string{principal},
		ValidAfter:      now - 60,
		ValidBefore:     now + uint64(v.ttl.Seconds()),
	}
	if err := cert.SignCert(rand.Reader, v.caSigner); err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(cert))), nil
}

func TestCLI_LoginRateLimitAndMustChange(t *testing.T) {
	f := newFixture(t)

	// Valid CLI login succeeds.
	w := cliRequest(t, f.Routes, "", "POST", "/api/cli/login", map[string]string{
		"login":    "alice",
		"password": "test-password-123",
	})
	expectStatus(t, w, 200)
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control=no-store, got %q", cc)
	}
	loginResp := value[struct {
		Token     string       `json:"token"`
		ExpiresAt int64        `json:"expires_at"`
		User      control.User `json:"user"`
	}](t, w)
	if loginResp.Token == "" || loginResp.User.Login != "alice" || loginResp.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("unexpected CLI login response: %+v", loginResp)
	}

	// MustChange user is rejected with 403 PASSWORD_CHANGE_REQUIRED and no token.
	hash, _ := control.HashPassword("temp-password-123")
	if err := f.Store.SaveUser("admin", control.User{
		ID:         "tempuser",
		Login:      "tempuser",
		Name:       "Temp",
		Role:       "user",
		Enabled:    true,
		MustChange: true,
		Hash:       hash,
	}); err != nil {
		t.Fatal(err)
	}
	w = cliRequest(t, f.Routes, "", "POST", "/api/cli/login", map[string]string{
		"login":    "tempuser",
		"password": "temp-password-123",
	})
	expectStatus(t, w, 403)
	errBody := value[map[string]string](t, w)
	if errBody["code"] != "PASSWORD_CHANGE_REQUIRED" {
		t.Fatalf("expected PASSWORD_CHANGE_REQUIRED, got %+v", errBody)
	}

	// 10 failed login attempts trigger 429 RATE_LIMITED.
	for i := 0; i < 10; i++ {
		expectStatus(t, cliRequest(t, f.Routes, "", "POST", "/api/cli/login", map[string]string{
			"login":    "bob",
			"password": "wrong-password",
		}), 401)
	}
	expectStatus(t, cliRequest(t, f.Routes, "", "POST", "/api/cli/login", map[string]string{
		"login":    "bob",
		"password": "test-password-123",
	}), 429)
}

func TestCLI_TargetsExcludePubkeyJump(t *testing.T) {
	f := newFixture(t)

	// Add a pubkey jump account on f.Target (cannot have grants) and a second non-granted vault account.
	jumpAcct := control.Account{ID: "jump-pubkey", TargetID: f.Target.ID, Username: "bastion", AuthType: "pubkey", Enabled: true}
	otherAcct := control.Account{ID: "other-vault", TargetID: f.Target.ID, Username: "other", AuthType: "vault", Enabled: true}
	if err := f.Store.Save("admin", "account", jumpAcct.ID, f.Target.ID, jumpAcct); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "account", otherAcct.ID, f.Target.ID, otherAcct); err != nil {
		t.Fatal(err)
	}
	// Grant view-only on otherAcct to alice (not can_connect).
	if err := f.Store.Save("admin", "grant", "alice:"+otherAcct.ID, "alice", control.Grant{UserID: "alice", AccountID: otherAcct.ID, View: true}); err != nil {
		t.Fatal(err)
	}

	tok, err := f.Store.NewCLILogin(f.Alice.User)
	if err != nil {
		t.Fatal(err)
	}
	w := cliRequest(t, f.Routes, tok, "GET", "/api/cli/targets", nil)
	expectStatus(t, w, 200)
	items := value[[]struct {
		Target  control.Target  `json:"target"`
		Account control.Account `json:"account"`
	}](t, w)
	if len(items) != 1 || items[0].Account.ID != f.Account.ID {
		t.Fatalf("expected only granted vault account %q, got %+v", f.Account.ID, items)
	}
}

func TestCLI_IssueCertValidationSigningKnownHostsAndLogging(t *testing.T) {
	f := newFixture(t)

	// Use non-loopback private IPs so h.pin permits them even with DevHTTP=false.
	f.H.config.AllowedCIDRs = []string{"10.0.0.0/8"}
	f.Target.Host = "10.0.1.10"
	if err := f.Store.Save("admin", "target", f.Target.ID, "", f.Target); err != nil {
		t.Fatal(err)
	}

	khPath := filepath.Join(t.TempDir(), "known_hosts")
	khContent := strings.Join([]string{
		"# comment",
		"10.0.1.10,app.internal ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockTargetHostKey",
		"[10.0.2.20]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockJumpHostKey",
		"@cert-authority *.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockCAKey",
		"other.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockOtherKey",
	}, "\n")
	if err := os.WriteFile(khPath, []byte(khContent), 0600); err != nil {
		t.Fatal(err)
	}
	f.H.config.KnownHostsPath = khPath
	f.H.config.DevHTTP = false

	tok, err := f.Store.NewCLILogin(f.Alice.User)
	if err != nil {
		t.Fatal(err)
	}

	_, pub, err := sshconn.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	// 1. Invalid public key -> 400.
	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        "not-a-valid-key",
	}), 400)

	// 2. Certificate passed as public_key -> 400.
	sv := newSigningVault(t, 12*time.Hour)
	certAsPub, err := sv.SignPublicKey(context.Background(), pub, "ubuntu", vault.SignOptions{KeyID: "x", TTL: "12h"})
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        certAsPub,
	}), 400)

	// 3. jump_public_key provided when target has no jump -> 400.
	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        pub,
		"jump_public_key":   pub,
	}), 400)

	// 4. Unauthorized account -> 404.
	unauthAcct := control.Account{ID: "unauth", TargetID: f.Target.ID, Username: "root", AuthType: "vault", Enabled: true}
	if err := f.Store.Save("admin", "account", unauthAcct.ID, f.Target.ID, unauthAcct); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": unauthAcct.ID,
		"public_key":        pub,
	}), 404)

	// 5. Valid issuance records Vault key_id, ttl=12h, known_hosts, and CLI log.
	w := cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        pub,
	})
	expectStatus(t, w, 201)
	resp := value[cliCertResponse](t, w)
	if resp.Certificate == "" || resp.Target.ID != f.Target.ID || resp.Target.SSHUsername != "ubuntu" {
		t.Fatalf("unexpected cert response: %+v", resp)
	}
	if !strings.Contains(resp.KnownHosts, "10.0.1.10,app.internal ssh-ed25519") || strings.Contains(resp.KnownHosts, "other.example.com") {
		t.Fatalf("unexpected known_hosts extracted: %q", resp.KnownHosts)
	}
	calls := f.Vault.Calls()
	if len(calls) != 1 || calls[0].Opts.KeyID != "conduit:alice:cli" || calls[0].Opts.TTL != "12h" || calls[0].Principal != "ubuntu" {
		t.Fatalf("unexpected vault sign call: %+v", calls)
	}
	logs, err := f.Store.Logs(f.Alice.User.ID, "")
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected 1 CLI log, got %+v err=%v", logs, err)
	}
	if logs[0].Source != "cli" || logs[0].Reason != "cli_cert_issued" || logs[0].Ended == nil {
		t.Fatalf("unexpected CLI log entry: %+v", logs[0])
	}

	// 6. Vault jump target requires jump_public_key and signs both with 12h + cli key_id.
	jt := control.Target{ID: "jt", Name: "Bastion", Host: "10.0.2.20", Port: 2222, Enabled: true}
	ja := control.Account{ID: "ja", TargetID: jt.ID, Username: "jumpuser", AuthType: "vault", Enabled: true}
	if err := f.Store.Save("admin", "target", jt.ID, "", jt); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "account", ja.ID, jt.ID, ja); err != nil {
		t.Fatal(err)
	}
	tWithJump := f.Target
	tWithJump.JumpAccountID = ja.ID
	if err := f.Store.Save("admin", "target", tWithJump.ID, "", tWithJump); err != nil {
		t.Fatal(err)
	}

	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        pub,
	}), 400)

	_, jpub, err := sshconn.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	f.H.vault = sv
	w = cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        pub,
		"jump_public_key":   jpub,
	})
	expectStatus(t, w, 201)
	jumpResp := value[cliCertResponse](t, w)
	if jumpResp.Jump == nil || jumpResp.Jump.Certificate == "" || jumpResp.Jump.Port != 2222 {
		t.Fatalf("expected jump cert in response, got %+v", jumpResp.Jump)
	}
	if !strings.Contains(jumpResp.KnownHosts, "[10.0.2.20]:2222 ssh-ed25519") {
		t.Fatalf("expected jump known_hosts line, got %q", jumpResp.KnownHosts)
	}
	if jumpResp.ExpiresAt < time.Now().Unix()+11*3600 {
		t.Fatalf("expected ValidBefore ~12h from real cert, got %d", jumpResp.ExpiresAt)
	}

	// 7. Missing host key in !DevHTTP mode returns error.
	tNoKey := control.Target{ID: "nokey", Name: "NoKey", Host: "10.0.3.30", Port: 22, Enabled: true}
	aNoKey := control.Account{ID: "anokey", TargetID: tNoKey.ID, Username: "ubuntu", AuthType: "vault", Enabled: true}
	if err := f.Store.Save("admin", "target", tNoKey.ID, "", tNoKey); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "account", aNoKey.ID, tNoKey.ID, aNoKey); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "grant", "alice:"+aNoKey.ID, "alice", control.Grant{UserID: "alice", AccountID: aNoKey.ID, Connect: true}); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": aNoKey.ID,
		"public_key":        pub,
	}), 502)

	// 8. Fail-closed: if AddLog fails, cert issuance must fail with 503.
	if _, err := f.Store.DB.Exec("DROP TABLE ssh_session_records"); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, tok, "POST", "/api/cli/certs", map[string]any{
		"target_account_id": f.Account.ID,
		"public_key":        pub,
		"jump_public_key":   jpub,
	}), 503)
}

func TestCLI_RevocationLogoutAndRetention(t *testing.T) {
	f := newFixture(t)

	tok, err := f.Store.NewCLILogin(f.Alice.User)
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, tok, "GET", "/api/cli/targets", nil), 200)

	// Disabling user immediately revokes CLI token -> 401.
	disabled := false
	expectStatus(t, f.request(&f.Admin, "PATCH", "/api/admin/users/alice", map[string]any{"enabled": &disabled}), 200)
	expectStatus(t, cliRequest(t, f.Routes, tok, "GET", "/api/cli/targets", nil), 401)

	// Re-enable alice, create new CLI token, reset password -> immediately revokes CLI token -> 401.
	enabled := true
	expectStatus(t, f.request(&f.Admin, "PATCH", "/api/admin/users/alice", map[string]any{"enabled": &enabled}), 200)
	aliceUser, _ := f.Store.User("alice")
	tok2, err := f.Store.NewCLILogin(aliceUser)
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, tok2, "GET", "/api/cli/targets", nil), 200)
	expectStatus(t, f.request(&f.Admin, "POST", "/api/admin/users/alice/reset-password", map[string]any{}), 200)
	expectStatus(t, cliRequest(t, f.Routes, tok2, "GET", "/api/cli/targets", nil), 401)

	// Test logout revokes token, and retention keeps <24h CLI token (even >60m idle) while purging >=24h CLI token.
	bobTok, err := f.Store.NewCLILogin(f.Bob.User)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := f.Store.DB.Exec("UPDATE login_sessions SET created=?, active=? WHERE hash=?", now.Unix()-2*3600, now.Unix()-2*3600, control.TokenHash(bobTok)); err != nil {
		t.Fatal(err)
	}
	if err := f.H.retain(); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, bobTok, "GET", "/api/cli/targets", nil), 200)

	// Explicit logout -> 204, then 401.
	expectStatus(t, cliRequest(t, f.Routes, bobTok, "POST", "/api/cli/logout", nil), 204)
	expectStatus(t, cliRequest(t, f.Routes, bobTok, "GET", "/api/cli/targets", nil), 401)

	// Retention purges CLI token older than 24h.
	bobTokOld, err := f.Store.NewCLILogin(f.Bob.User)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.DB.Exec("UPDATE login_sessions SET created=? WHERE hash=?", now.Unix()-25*3600, control.TokenHash(bobTokOld)); err != nil {
		t.Fatal(err)
	}
	if err := f.H.retain(); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, cliRequest(t, f.Routes, bobTokOld, "GET", "/api/cli/targets", nil), 401)
}

func TestCLI_ExtractKnownHostsErrorOnMissingFile(t *testing.T) {
	_, err := extractKnownHosts(filepath.Join(t.TempDir(), "does-not-exist"), false, []hostPort{{Host: "127.0.0.1", Port: 22}})
	if err == nil || errors.Is(err, os.ErrExist) {
		t.Fatalf("expected missing known_hosts file error, got %v", err)
	}
}
