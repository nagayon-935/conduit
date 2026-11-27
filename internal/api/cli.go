package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nagayon-935/conduit/internal/control"
	"github.com/nagayon-935/conduit/internal/vault"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const cliCertTTLSeconds = 12 * 3600

type cliCertTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	SSHUsername string `json:"ssh_username"`
	Environment string `json:"environment"`
}

type cliCertJump struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	SSHUsername string `json:"ssh_username"`
	AuthType    string `json:"auth_type"`
	Certificate string `json:"certificate,omitempty"`
}

type cliCertResponse struct {
	Certificate string        `json:"certificate"`
	ExpiresAt   int64         `json:"expires_at"`
	Target      cliCertTarget `json:"target"`
	Jump        *cliCertJump  `json:"jump,omitempty"`
	KnownHosts  string        `json:"known_hosts"`
}

func (h *Handler) cliLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.control == nil {
		unavailable(w, errors.New("no database"))
		return
	}
	var req struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	u, ok := h.authenticateUserLocked(w, r, req.Login, req.Password)
	if !ok {
		return
	}
	defer h.access.Unlock()
	if u.MustChange {
		apiError(w, 403, "初回ログイン時は先に Web 画面でパスワードを変更してください", "PASSWORD_CHANGE_REQUIRED")
		return
	}
	token, e := h.control.NewCLILogin(u)
	if e != nil {
		unavailable(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{
		"token":      token,
		"expires_at": time.Now().Unix() + 24*3600,
		"user":       u,
	})
}

func (h *Handler) requireCLI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.control == nil {
			unavailable(w, errors.New("identity database required"))
			return
		}
		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			apiError(w, 401, "ログインしてください", "UNAUTHENTICATED")
			return
		}
		l, u, e := h.control.CLILogin(control.TokenHash(token))
		if e != nil {
			authFailure(w, e)
			return
		}
		if u.MustChange {
			apiError(w, 403, "初回ログイン時は先に Web 画面でパスワードを変更してください", "PASSWORD_CHANGE_REQUIRED")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, identity{u, l})))
	}
}

func bearerToken(header string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	tok := strings.TrimSpace(parts[1])
	if tok == "" {
		return "", false
	}
	return tok, true
}

func (h *Handler) cliLogout(w http.ResponseWriter, r *http.Request) {
	if e := h.control.Revoke(who(r).Login.Hash); e != nil {
		unavailable(w, e)
		return
	}
	w.WriteHeader(204)
}

func validateCLIUserPublicKey(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("public_key is required")
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(trimmed))
	if err != nil {
		return "", errors.New("invalid OpenSSH public key")
	}
	if _, isCert := pub.(*ssh.Certificate); isCert {
		return "", errors.New("certificate cannot be used as public_key")
	}
	return trimmed, nil
}

func certExpiresAt(certStr string, now int64) int64 {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(certStr)))
	if err == nil {
		if cert, ok := pub.(*ssh.Certificate); ok {
			if cert.ValidBefore > 0 && cert.ValidBefore != ^uint64(0) && cert.ValidBefore <= math.MaxInt64 {
				return int64(cert.ValidBefore)
			}
		}
	}
	return now + cliCertTTLSeconds
}

func (h *Handler) cliIssueCert(w http.ResponseWriter, r *http.Request) {
	i := who(r)
	var req struct {
		AccountID     string `json:"target_account_id"`
		PublicKey     string `json:"public_key"`
		JumpPublicKey string `json:"jump_public_key"`
	}
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.AccountID) == "" {
		invalid(w, errors.New("target_account_id is required"))
		return
	}
	pubKey, err := validateCLIUserPublicKey(req.PublicKey)
	if err != nil {
		invalid(w, err)
		return
	}
	var jumpPubKey string
	if strings.TrimSpace(req.JumpPublicKey) != "" {
		jumpPubKey, err = validateCLIUserPublicKey(req.JumpPublicKey)
		if err != nil {
			invalid(w, fmt.Errorf("jump_public_key: %w", err))
			return
		}
	}

	a, t, e := h.account(i.User.ID, req.AccountID, false)
	if e != nil {
		missing(w)
		return
	}
	var ja control.Account
	var jt control.Target
	hasJump := t.JumpAccountID != ""
	if hasJump {
		ja, jt, e = h.jump(t)
		if e != nil || jt.JumpAccountID != "" {
			missing(w)
			return
		}
		switch ja.AuthType {
		case "pubkey":
			if jumpPubKey != "" {
				invalid(w, errors.New("pubkey 認証の踏み台には jump_public_key を指定できません"))
				return
			}
		case "vault", "":
			if jumpPubKey == "" {
				invalid(w, errors.New("踏み台の公開鍵を指定してください"))
				return
			}
		default:
			missing(w)
			return
		}
	} else if jumpPubKey != "" {
		invalid(w, errors.New("踏み台が設定されていない接続先に jump_public_key は指定できません"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if _, e := h.pin(ctx, t.Host); e != nil {
		invalid(w, e)
		return
	}
	hosts := []hostPort{{Host: t.Host, Port: t.Port}}
	if hasJump {
		if _, e := h.pin(ctx, jt.Host); e != nil {
			invalid(w, e)
			return
		}
		hosts = append(hosts, hostPort{Host: jt.Host, Port: jt.Port})
	}

	knownHostsText, e := extractKnownHosts(h.config.KnownHostsPath, h.config.DevHTTP, hosts)
	if e != nil {
		apiError(w, 502, e.Error(), "HOST_KEY_ERROR")
		return
	}

	signOpts := vault.SignOptions{
		KeyID: "conduit:" + i.User.Login + ":cli",
		TTL:   "12h",
	}
	cert, e := h.vault.SignPublicKey(ctx, pubKey, a.Username, signOpts)
	if e != nil {
		apiError(w, 502, "Vault certificate signing failed", "AUTH_SETUP_ERROR")
		return
	}
	var jumpCert string
	if hasJump && (ja.AuthType == "vault" || ja.AuthType == "") {
		jumpCert, e = h.vault.SignPublicKey(ctx, jumpPubKey, ja.Username, signOpts)
		if e != nil {
			apiError(w, 502, "Vault certificate signing failed", "AUTH_SETUP_ERROR")
			return
		}
	}

	// Re-verify login and grants before persisting the issuance log and returning the certificate.
	h.access.Lock()
	_, u2, eLogin := h.control.CLILogin(i.Login.Hash)
	a2, t2, eAcct := h.account(i.User.ID, a.ID, false)
	unchanged := eLogin == nil && u2.Version == i.User.Version && eAcct == nil && a2 == a && t2 == t
	if unchanged && hasJump {
		ja2, jt2, eJump := h.jump(t2)
		unchanged = eJump == nil && ja2 == ja && jt2 == jt
	}
	h.access.Unlock()
	if !unchanged {
		apiError(w, 409, "証明書発行中に権限または設定が変更されました", "ACCESS_CHANGED")
		return
	}

	now := time.Now().Unix()
	expiresAt := certExpiresAt(cert, now)
	if jumpCert != "" {
		if jExp := certExpiresAt(jumpCert, now); jExp < expiresAt {
			expiresAt = jExp
		}
	}

	logEntry := control.Log{
		ID:        control.Random(),
		Owner:     i.User.ID,
		AccountID: a.ID,
		Host:      t.Host,
		Port:      t.Port,
		Username:  a.Username,
		Started:   now,
		Ended:     &now,
		Reason:    "cli_cert_issued",
		Source:    "cli",
	}
	if e := h.control.AddLog(logEntry); e != nil {
		unavailable(w, e)
		return
	}

	resp := cliCertResponse{
		Certificate: cert,
		ExpiresAt:   expiresAt,
		Target: cliCertTarget{
			ID:          t.ID,
			Name:        t.Name,
			Host:        t.Host,
			Port:        t.Port,
			SSHUsername: a.Username,
			Environment: t.Environment,
		},
		KnownHosts: knownHostsText,
	}
	if hasJump {
		resp.Jump = &cliCertJump{
			Name:        jt.Name,
			Host:        jt.Host,
			Port:        jt.Port,
			SSHUsername: ja.Username,
			AuthType:    ja.AuthType,
			Certificate: jumpCert,
		}
	}
	writeJSON(w, 201, resp)
}

type hostPort struct {
	Host string
	Port int
}

func extractKnownHosts(knownHostsPath string, devHTTP bool, hosts []hostPort) (string, error) {
	if knownHostsPath == "" {
		if !devHTTP {
			return "", errors.New("KNOWN_HOSTS_PATH is required")
		}
		return "", nil
	}
	data, err := os.ReadFile(knownHostsPath)
	if err != nil {
		return "", fmt.Errorf("read known_hosts: %w", err)
	}

	covered := make([]bool, len(hosts))
	var matched []string
	seen := make(map[string]struct{})

	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		var hostsField string
		isCertAuth := false
		switch fields[0] {
		case "@revoked":
			continue
		case "@cert-authority":
			if len(fields) < 4 {
				continue
			}
			isCertAuth = true
			hostsField = fields[1]
		default:
			hostsField = fields[0]
		}

		patterns := strings.Split(hostsField, ",")
		lineMatched := false
		for idx, hp := range hosts {
			if matchKnownHostPatterns(patterns, hp, isCertAuth) {
				covered[idx] = true
				lineMatched = true
			}
		}
		if lineMatched {
			if _, ok := seen[line]; !ok {
				seen[line] = struct{}{}
				matched = append(matched, line)
			}
		}
	}

	if !devHTTP {
		for idx, hp := range hosts {
			if !covered[idx] {
				return "", fmt.Errorf("host key not found in known_hosts for %s:%d", hp.Host, hp.Port)
			}
		}
	}

	return strings.Join(matched, "\n"), nil
}

func matchKnownHostPatterns(patterns []string, hp hostPort, isCertAuth bool) bool {
	norm := knownhosts.Normalize(net.JoinHostPort(hp.Host, strconv.Itoa(hp.Port)))
	bracketed := fmt.Sprintf("[%s]:%d", hp.Host, hp.Port)

	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" || strings.HasPrefix(p, "!") {
			continue
		}
		if isCertAuth && (p == "*" || (strings.HasPrefix(p, "*.") && strings.HasSuffix(strings.ToLower(hp.Host), strings.ToLower(p[1:])))) {
			return true
		}
		if strings.HasPrefix(p, "|1|") {
			if matchHashedKnownHost(p, norm) || matchHashedKnownHost(p, bracketed) || (hp.Port == 22 && matchHashedKnownHost(p, hp.Host)) {
				return true
			}
			continue
		}
		if strings.EqualFold(p, norm) || strings.EqualFold(p, bracketed) || (hp.Port == 22 && strings.EqualFold(p, hp.Host)) {
			return true
		}
	}
	return false
}

func matchHashedKnownHost(pattern, candidate string) bool {
	parts := strings.Split(pattern, "|")
	if len(parts) != 4 || parts[0] != "" || parts[1] != "1" {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	mac := hmac.New(sha1.New, salt)
	mac.Write([]byte(candidate))
	return hmac.Equal(mac.Sum(nil), expected)
}
