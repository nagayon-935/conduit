package api

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nagayon-935/conduit/internal/control"
	"github.com/nagayon-935/conduit/internal/recording"
	"github.com/nagayon-935/conduit/internal/session"
	"github.com/nagayon-935/conduit/internal/sshconn"
	"github.com/nagayon-935/conduit/internal/vault"
)

type jumpCredentials struct {
	Key        string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// classifyDialError maps a (possibly deeply wrapped) SSH dial error to a short,
// user-facing message. Raw transport errors may contain peer-provided secrets,
// so only this classification is persisted or returned.
func classifyDialError(err error) string {
	switch {
	case errors.Is(err, sshconn.ErrPassphraseRequired):
		return "This private key requires a passphrase."
	case errors.Is(err, x509.IncorrectPasswordError):
		return "Incorrect passphrase for the private key."
	case strings.Contains(err.Error(), "unable to authenticate"):
		return "Authentication failed. Check your username or key."
	case strings.Contains(err.Error(), "connection refused"):
		return "Connection refused."
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(err.Error(), "i/o timeout"):
		return "Connection timed out."
	case strings.Contains(err.Error(), "no route to host"):
		return "Could not reach the host."
	default:
		return "SSH connection failed. See connection logs for details."
	}
}

func (h *Handler) pin(ctx context.Context, host string) (string, error) {
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil || len(ips) == 0 {
		return "", errors.New("接続先の名前解決に失敗しました")
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip == netip.MustParseAddr("fd00:ec2::254") || (!h.config.DevHTTP && ip.IsLoopback()) {
			return "", errors.New("接続先のアドレスは許可されていません")
		}
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		for _, cidr := range h.config.AllowedCIDRs {
			p, e := netip.ParsePrefix(cidr)
			if e == nil && p.Contains(ip) {
				return ip.String(), nil
			}
		}
	}
	return "", errors.New("接続先のアドレスは SSH_ALLOWED_CIDRS に含まれていません")
}

func (h *Handler) buildVaultAuth(ctx context.Context, username, userLogin string) ([]byte, []byte, error) {
	priv, pub, e := sshconn.GenerateKeyPair()
	if e != nil {
		return nil, nil, e
	}
	cert, e := h.vault.SignPublicKey(ctx, pub, username, vault.SignOptions{
		KeyID: "conduit:" + userLogin + ":web",
		TTL:   "5m",
	})
	if e != nil {
		clear(priv)
		return nil, nil, errors.New("Vault certificate signing failed")
	}
	return priv, []byte(cert), nil
}

type connectPlan struct {
	account     control.Account
	target      control.Target
	jumpAccount control.Account
	jumpTarget  control.Target
}

func (h *Handler) authorizeConnectLocked(w http.ResponseWriter, uid, accountID string, jumpCreds jumpCredentials) (connectPlan, bool) {
	var plan connectPlan
	a, t, e := h.account(uid, accountID, false)
	if e != nil {
		missing(w)
		return plan, false
	}
	plan.account, plan.target = a, t
	if t.JumpAccountID != "" {
		ja, jt, e := h.jump(t)
		if e != nil || jt.JumpAccountID != "" {
			missing(w)
			return plan, false
		}
		plan.jumpAccount, plan.jumpTarget = ja, jt
		if ja.AuthType == "pubkey" && jumpCreds.Key == "" {
			invalid(w, errors.New("踏み台の SSH 秘密鍵を指定してください"))
			return plan, false
		}
		if ja.AuthType != "pubkey" && (jumpCreds.Key != "" || jumpCreds.Passphrase != "") {
			invalid(w, errors.New("Vault 認証の踏み台には SSH 秘密鍵を指定できません"))
			return plan, false
		}
	} else if jumpCreds.Key != "" || jumpCreds.Passphrase != "" {
		invalid(w, errors.New("no jump is configured"))
		return plan, false
	}
	all := h.sessions.List()
	own := 0
	for _, s := range all {
		if s.OwnerUserID == uid {
			own++
		}
	}
	if own >= 32 || len(all)+len(h.pending) >= 256 {
		apiError(w, 429, "接続数の上限に達しました", "SESSION_LIMIT")
		return plan, false
	}
	return plan, true
}

func (h *Handler) prepareDialRequest(ctx context.Context, w http.ResponseWriter, userLogin string, plan connectPlan, jumpCreds jumpCredentials) (sshconn.ConnectRequest, bool) {
	// All endpoint values come from registration. The checked IP is passed to the
	// transport directly; SSH host-key verification still uses the original host.
	ip, e := h.pin(ctx, plan.target.Host)
	if e != nil {
		invalid(w, e)
		return sshconn.ConnectRequest{}, false
	}
	priv, cert, e := h.buildVaultAuth(ctx, plan.account.Username, userLogin)
	if e != nil {
		apiError(w, 502, e.Error(), "AUTH_SETUP_ERROR")
		return sshconn.ConnectRequest{}, false
	}
	dialReq := sshconn.ConnectRequest{
		User:        plan.account.Username,
		PrivateKey:  priv,
		Certificate: cert,
		Host:        plan.target.Host,
		Port:        plan.target.Port,
		DialIP:      ip,
	}
	if plan.target.JumpAccountID != "" {
		jip, e := h.pin(ctx, plan.jumpTarget.Host)
		if e != nil {
			dialReq.ClearSecrets()
			invalid(w, e)
			return sshconn.ConnectRequest{}, false
		}
		dialReq.JumpHost, dialReq.JumpPort, dialReq.JumpDialIP = plan.jumpTarget.Host, plan.jumpTarget.Port, jip
		dialReq.JumpUser, dialReq.JumpAuthType = plan.jumpAccount.Username, plan.jumpAccount.AuthType
		switch plan.jumpAccount.AuthType {
		case "pubkey":
			if jumpCreds.Key == "" {
				dialReq.ClearSecrets()
				apiError(w, 502, "SSH 秘密鍵を指定してください", "AUTH_SETUP_ERROR")
				return sshconn.ConnectRequest{}, false
			}
			dialReq.JumpUserPrivateKey = []byte(jumpCreds.Key)
			dialReq.JumpUserPrivateKeyPassphrase = []byte(jumpCreds.Passphrase)
		case "vault", "":
			jpriv, jcert, e := h.buildVaultAuth(ctx, plan.jumpAccount.Username, userLogin)
			if e != nil {
				dialReq.ClearSecrets()
				apiError(w, 502, e.Error(), "AUTH_SETUP_ERROR")
				return sshconn.ConnectRequest{}, false
			}
			dialReq.JumpPrivateKey, dialReq.JumpCertificate = jpriv, jcert
		default:
			dialReq.ClearSecrets()
			apiError(w, 502, "invalid jump auth type", "AUTH_SETUP_ERROR")
			return sshconn.ConnectRequest{}, false
		}
	}
	return dialReq, true
}

func (h *Handler) verifyPlanUnchangedLocked(w http.ResponseWriter, ctx context.Context, i identity, id string, plan connectPlan) bool {
	_, u, e := h.control.Login(i.Login.Hash)
	a2, t2, e2 := h.account(i.User.ID, plan.account.ID, false)
	_, stillPending := h.pending[id]
	if e != nil || u.Version != i.User.Version || e2 != nil || a2 != plan.account || t2 != plan.target || !stillPending || ctx.Err() != nil {
		apiError(w, 409, "接続中に権限または設定が変更されました", "ACCESS_CHANGED")
		return false
	}
	if plan.target.JumpAccountID != "" {
		ja2, jt2, e := h.jump(plan.target)
		if e != nil || ja2 != plan.jumpAccount || jt2 != plan.jumpTarget {
			apiError(w, 409, "踏み台の設定が変更されました", "ACCESS_CHANGED")
			return false
		}
	}
	return true
}

func (h *Handler) connectRegistered(w http.ResponseWriter, r *http.Request) {
	i := who(r)
	var req struct {
		AccountID       string          `json:"target_account_id"`
		JumpCredentials jumpCredentials `json:"jump_credentials"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !h.beginChange(w, r) {
		return
	}
	plan, ok := h.authorizeConnectLocked(w, i.User.ID, req.AccountID, req.JumpCredentials)
	if !ok {
		h.access.Unlock()
		return
	}
	id := control.Random()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	h.pending[id] = cancel
	h.access.Unlock()
	defer cancel()
	defer func() { h.access.Lock(); delete(h.pending, id); h.access.Unlock() }()

	dialReq, ok := h.prepareDialRequest(ctx, w, i.User.Login, plan, req.JumpCredentials)
	if !ok {
		return
	}
	defer dialReq.ClearSecrets()

	a, t := plan.account, plan.target
	client, sshSess, stdin, stdout, e := h.dialer.Dial(ctx, dialReq)
	now := time.Now().Unix()
	l := control.Log{ID: id, Owner: i.User.ID, AccountID: a.ID, SessionID: id, Host: t.Host, Port: t.Port, Username: a.Username, Started: now}
	if e != nil {
		l.Ended = &now
		l.Error = classifyDialError(e)
		l.Reason = "ssh_dial_failed"
		if err := h.control.AddLog(l); err != nil {
			unavailable(w, err)
			return
		}
		apiError(w, 502, l.Error, "SSH_DIAL_ERROR")
		return
	}
	sess := session.NewSession(id, t.Host, t.Port, a.Username, client, sshSess, stdin, stdout, h.config.GracePeriod)
	sess.LogID = id
	sess.OwnerUserID = i.User.ID
	sess.TargetAccountID = a.ID
	h.access.Lock()
	defer h.access.Unlock()
	if !h.verifyPlanUnchangedLocked(w, ctx, i, id, plan) {
		sess.Close()
		return
	}
	policy := h.policy()
	sess.ConfigureLimits(time.Duration(policy.GraceMinutes)*time.Minute, time.Duration(policy.SSHIdleMinutes)*time.Minute)
	if policy.Recording && a.Recording {
		if e = os.MkdirAll(h.config.RecordingDir, 0700); e != nil {
			sess.Close()
			unavailable(w, e)
			return
		}
		l.Path = filepath.Join(h.config.RecordingDir, id+".cast")
		rec, e := recording.New(l.Path, 80, 24, fmt.Sprintf("%s@%s", a.Username, t.Name))
		if e != nil {
			sess.Close()
			unavailable(w, e)
			return
		}
		sess.Recorder = rec
	}
	if e = h.control.AddLog(l); e != nil {
		sess.Close()
		if l.Path != "" {
			_ = os.Remove(l.Path)
		}
		unavailable(w, e)
		return
	}
	sess.OnClose = func(err error) {
		defer h.sessions.ForgetTerminated(id)
		reason := sess.Info().EndReason
		if e := h.control.EndLog(id, reason); e != nil {
			slog.Error("session log update failed", "id", id, "error", e)
		}
	}
	if e = h.sessions.Create(sess); e != nil {
		sess.Close()
		unavailable(w, e)
		return
	}
	writeJSON(w, 201, sess.Info())
}
func (h *Handler) appRecording(w http.ResponseWriter, r *http.Request) {
	owner := who(r).User.ID
	if adminPath(r) {
		owner = ""
	}
	l, e := h.control.Log(r.PathValue("id"), owner)
	if e != nil || l.Path == "" {
		missing(w)
		return
	}
	base, e := filepath.EvalSymlinks(h.config.RecordingDir)
	if e != nil {
		missing(w)
		return
	}
	base, e = filepath.Abs(base)
	if e != nil {
		unavailable(w, e)
		return
	}
	path, e := filepath.Abs(l.Path)
	if e != nil {
		missing(w)
		return
	}
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil || !strings.HasPrefix(resolved, base+string(filepath.Separator)) {
		missing(w)
		return
	}
	if adminPath(r) {
		if e = h.control.Mutation(who(r).User.ID, "recording.read", l.ID, "", func(_ *sql.Tx) error { return nil }); e != nil {
			unavailable(w, e)
			return
		}
	}
	w.Header().Set("Content-Type", "application/x-asciicast")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, resolved)
}
