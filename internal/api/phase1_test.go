package api

import (
	"context"
	"io"
	"testing"

	"github.com/nagayon-935/conduit/internal/control"
	"github.com/nagayon-935/conduit/internal/sshconn"
	"golang.org/x/crypto/ssh"
)

func TestPhase1_PasswordAuthRejected(t *testing.T) {
	f := newFixture(t)

	// Creating an account with auth_type=password must fail with 400.
	expectStatus(t, f.request(&f.Admin, "POST", "/api/admin/targets/"+f.Target.ID+"/accounts", map[string]any{
		"ssh_username": "legacy",
		"auth_type":    "password",
		"enabled":      true,
	}), 400)

	// Updating an existing account to auth_type=password must fail with 400.
	expectStatus(t, f.request(&f.Admin, "PATCH", "/api/admin/targets/"+f.Target.ID+"/accounts/"+f.Account.ID, map[string]any{
		"auth_type": "password",
	}), 400)

	// Sending removed credentials field when connecting must fail with 400.
	expectStatus(t, f.request(&f.Alice, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": f.Account.ID,
		"credentials":       map[string]string{"password": "secret"},
	}), 400)
}

func TestPhase1_PubkeyAccountJumpOnlyAndGrantCleanup(t *testing.T) {
	f := newFixture(t)

	// Create a pubkey jump account; sharing & recording must be forced false.
	w := f.request(&f.Admin, "POST", "/api/admin/targets/"+f.Target.ID+"/accounts", map[string]any{
		"ssh_username":      "bastion-key",
		"auth_type":         "pubkey",
		"enabled":           true,
		"sharing_enabled":   true,
		"recording_enabled": true,
	})
	expectStatus(t, w, 200)
	created := value[control.Account](t, w)
	if created.Sharing || created.Recording {
		t.Fatalf("expected sharing and recording disabled on pubkey account, got %+v", created)
	}

	// Granting access to a pubkey account must fail with 400.
	expectStatus(t, f.request(&f.Admin, "PUT", "/api/admin/users/alice/access-grants/"+created.ID, map[string]any{
		"can_connect": true,
	}), 400)

	// Switching an existing granted vault account to pubkey must remove its grants and block direct connect.
	expectStatus(t, f.request(&f.Admin, "PATCH", "/api/admin/targets/"+f.Target.ID+"/accounts/"+f.Account.ID, map[string]any{
		"auth_type": "pubkey",
	}), 200)
	expectStatus(t, f.request(&f.Alice, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": f.Account.ID,
	}), 404)
	grants := value[[]control.Grant](t, f.request(&f.Admin, "GET", "/api/admin/access-grants", nil))
	for _, g := range grants {
		if g.AccountID == f.Account.ID {
			t.Fatalf("expected grants for pubkey account to be deleted, found %+v", g)
		}
	}

	// Use the pubkey account as JumpAccountID on a separate target with a vault account.
	destTarget := control.Target{
		ID:            "dest-target",
		Name:          "Dest",
		Host:          "127.0.0.1",
		Port:          22,
		Enabled:       true,
		JumpAccountID: created.ID,
	}
	destAccount := control.Account{
		ID:       "dest-account",
		TargetID: destTarget.ID,
		Username: "appuser",
		AuthType: "vault",
		Enabled:  true,
	}
	if err := f.Store.Save("admin", "target", destTarget.ID, "", destTarget); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "account", destAccount.ID, destTarget.ID, destAccount); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "grant", "alice:"+destAccount.ID, "alice", control.Grant{UserID: "alice", AccountID: destAccount.ID, Connect: true}); err != nil {
		t.Fatal(err)
	}

	// Missing jump_credentials.private_key for pubkey jump must fail with 400.
	expectStatus(t, f.request(&f.Alice, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": destAccount.ID,
	}), 400)

	// Providing jump_credentials.private_key succeeds and forwards JumpUserPrivateKey.
	jumpPriv, _, err := sshconn.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	var captured sshconn.ConnectRequest
	f.H.dialer = testDialer{func(_ context.Context, r sshconn.ConnectRequest) (*ssh.Client, *ssh.Session, io.WriteCloser, io.Reader, error) {
		captured = r
		reader, writer := io.Pipe()
		t.Cleanup(func() { reader.Close(); writer.Close() })
		return nil, nil, writer, reader, nil
	}}
	expectStatus(t, f.request(&f.Alice, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": destAccount.ID,
		"jump_credentials":  map[string]string{"private_key": string(jumpPriv)},
	}), 201)
	if captured.JumpAuthType != "pubkey" || captured.JumpUser != "bastion-key" {
		t.Fatalf("unexpected jump connect request: %+v", captured)
	}
}

func TestPhase1_WebConnectPassesKeyIDAndTTLAndJumpValidation(t *testing.T) {
	f := newFixture(t)

	// No jump configured -> jump_credentials must be rejected with 400.
	expectStatus(t, f.request(&f.Alice, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": f.Account.ID,
		"jump_credentials":  map[string]string{"private_key": "k"},
	}), 400)

	// Direct connection passes key_id=conduit:alice:web and ttl=5m.
	_ = f.connect(&f.Alice)
	calls := f.Vault.Calls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 vault call, got %d", len(calls))
	}
	if calls[0].Principal != "ubuntu" || calls[0].Opts.KeyID != "conduit:alice:web" || calls[0].Opts.TTL != "5m" {
		t.Fatalf("unexpected vault call: %+v", calls[0])
	}

	// Vault jump host: rejects jump_credentials and signs both target and jump with key_id and ttl=5m.
	jt := control.Target{ID: "jump-vault-target", Name: "JumpVault", Host: "127.0.0.1", Port: 2222, Enabled: true}
	ja := control.Account{ID: "jump-vault-acct", TargetID: jt.ID, Username: "jump-vault", AuthType: "vault", Enabled: true}
	if err := f.Store.Save("admin", "target", jt.ID, "", jt); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Save("admin", "account", ja.ID, jt.ID, ja); err != nil {
		t.Fatal(err)
	}
	target := f.Target
	target.JumpAccountID = ja.ID
	if err := f.Store.Save("admin", "target", target.ID, "", target); err != nil {
		t.Fatal(err)
	}

	expectStatus(t, f.request(&f.Bob, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": f.Account.ID,
		"jump_credentials":  map[string]string{"private_key": "unexpected"},
	}), 400)

	expectStatus(t, f.request(&f.Bob, "POST", "/api/app/sessions", map[string]any{
		"target_account_id": f.Account.ID,
	}), 201)

	calls = f.Vault.Calls()
	if len(calls) != 3 {
		t.Fatalf("expected 3 total vault calls, got %d", len(calls))
	}
	for _, c := range calls[1:] {
		if c.Opts.KeyID != "conduit:bob:web" || c.Opts.TTL != "5m" {
			t.Fatalf("unexpected jump/target vault opts for bob: %+v", c)
		}
	}
	if calls[1].Principal != "ubuntu" || calls[2].Principal != "jump-vault" {
		t.Fatalf("unexpected principals: %+v", calls[1:])
	}
}

func TestPhase1_DefaultGraceMinutesIsFive(t *testing.T) {
	f := newFixture(t)

	policy := value[control.Policy](t, f.request(&f.Admin, "GET", "/api/admin/settings", nil))
	if policy.GraceMinutes != 5 {
		t.Fatalf("settings reconnect_grace_minutes = %d, want 5", policy.GraceMinutes)
	}
	me := value[map[string]any](t, f.request(&f.Alice, "GET", "/api/auth/me", nil))
	if int(me["reconnect_grace_minutes"].(float64)) != 5 {
		t.Fatalf("/api/auth/me reconnect_grace_minutes = %v, want 5", me["reconnect_grace_minutes"])
	}
}
