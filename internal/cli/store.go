package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const certCacheMarginSeconds = 60

// Session stores the active CLI login token and metadata in session.json.
type Session struct {
	ServerURL string `json:"server_url"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	Login     string `json:"login"`
}

// CertCache stores a cached 12h SSH keypair, signed certificate, and target metadata.
type CertCache struct {
	AccountID       string `json:"account_id"`
	TargetID        string `json:"target_id"`
	TargetName      string `json:"target_name"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	SSHUsername     string `json:"ssh_username"`
	Environment     string `json:"environment"`
	PrivateKeyPEM   string `json:"private_key_pem"`
	Certificate     string `json:"certificate"`
	JumpHost        string `json:"jump_host,omitempty"`
	JumpPort        int    `json:"jump_port,omitempty"`
	JumpUsername    string `json:"jump_username,omitempty"`
	JumpAuthType    string `json:"jump_auth_type,omitempty"`
	JumpPrivateKey  string `json:"jump_private_key_pem,omitempty"`
	JumpCertificate string `json:"jump_certificate,omitempty"`
	KnownHosts      string `json:"known_hosts"`
	ExpiresAt       int64  `json:"expires_at"`
}

// SessionPath returns the path to session.json inside configDir.
func SessionPath(configDir string) string {
	return filepath.Join(configDir, "session.json")
}

// CacheDir returns the certificate cache directory inside configDir.
func CacheDir(configDir string) string {
	return filepath.Join(configDir, "cache")
}

// CacheKey computes the SHA-256 hex key for a (server_url, user_login, account_id) tuple.
func CacheKey(serverURL, userLogin, accountID string) string {
	normalized := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	sum := sha256.Sum256([]byte(normalized + ":" + userLogin + ":" + accountID))
	return hex.EncodeToString(sum[:])
}

// CachePath returns the path to the cache JSON file for a given tuple.
func CachePath(configDir, serverURL, userLogin, accountID string) string {
	return filepath.Join(CacheDir(configDir), CacheKey(serverURL, userLogin, accountID)+".json")
}

// LoadSession reads session.json from configDir.
func LoadSession(configDir string) (*Session, error) {
	data, err := os.ReadFile(SessionPath(configDir))
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse session.json: %w", err)
	}
	if s.Token == "" || s.ServerURL == "" || s.Login == "" {
		return nil, errors.New("invalid session.json")
	}
	s.ServerURL = strings.TrimRight(s.ServerURL, "/")
	return &s, nil
}

// SaveSession writes session.json with 0600 permissions inside configDir (0700).
func SaveSession(configDir string, s Session) error {
	if err := EnsureDir0700(configDir); err != nil {
		return err
	}
	s.ServerURL = strings.TrimRight(s.ServerURL, "/")
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFile0600(SessionPath(configDir), data)
}

// LoadValidCertCache returns a cached certificate entry if present, unexpired (> now + 60s),
// and matching the current target/jump metadata.
func LoadValidCertCache(configDir, serverURL, userLogin, accountID string, dest *Destination, now int64) (*CertCache, bool) {
	data, err := os.ReadFile(CachePath(configDir, serverURL, userLogin, accountID))
	if err != nil {
		return nil, false
	}
	var c CertCache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, false
	}
	if c.ExpiresAt <= now+certCacheMarginSeconds {
		return nil, false
	}
	if c.PrivateKeyPEM == "" || c.Certificate == "" {
		return nil, false
	}
	if dest != nil && !cacheMatchesDestination(&c, dest) {
		return nil, false
	}
	if c.JumpHost != "" && (c.JumpAuthType == "vault" || c.JumpAuthType == "") {
		if c.JumpPrivateKey == "" || c.JumpCertificate == "" {
			return nil, false
		}
	}
	return &c, true
}

func cacheMatchesDestination(c *CertCache, d *Destination) bool {
	if c.AccountID != d.Account.ID || c.Host != d.Target.Host || c.Port != d.Target.Port || c.SSHUsername != d.Account.Username {
		return false
	}
	if d.JumpTarget == nil || d.JumpAccount == nil {
		return c.JumpHost == ""
	}
	return c.JumpHost == d.JumpTarget.Host &&
		c.JumpPort == d.JumpTarget.Port &&
		c.JumpUsername == d.JumpAccount.Username &&
		c.JumpAuthType == d.JumpAccount.AuthType
}

// SaveCertCache persists a certificate cache entry with 0600 permissions.
func SaveCertCache(configDir, serverURL, userLogin, accountID string, c *CertCache) error {
	if err := EnsureDir0700(configDir); err != nil {
		return err
	}
	cacheDir := CacheDir(configDir)
	if err := EnsureDir0700(cacheDir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFile0600(CachePath(configDir, serverURL, userLogin, accountID), data)
}

// WipeSessionAndCache zero-fills and deletes session.json and all files under cache/.
func WipeSessionAndCache(configDir string) error {
	var errs []error
	if err := wipeAndRemoveFile(SessionPath(configDir)); err != nil && !os.IsNotExist(err) {
		errs = append(errs, err)
	}
	cacheDir := CacheDir(configDir)
	entries, err := os.ReadDir(cacheDir)
	if err != nil && !os.IsNotExist(err) {
		errs = append(errs, err)
	}
	for _, entry := range entries {
		p := filepath.Join(cacheDir, entry.Name())
		if entry.IsDir() {
			if err := os.RemoveAll(p); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err := wipeAndRemoveFile(p); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func writeFile0600(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

func wipeAndRemoveFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if size := info.Size(); size > 0 {
		f, err := os.OpenFile(path, os.O_WRONLY, 0600)
		if err == nil {
			zeros := make([]byte, min(size, 64*1024))
			remaining := size
			for remaining > 0 {
				n := min(remaining, int64(len(zeros)))
				if _, werr := f.Write(zeros[:n]); werr != nil {
					break
				}
				remaining -= n
			}
			_ = f.Sync()
			_ = f.Close()
		}
	}
	return os.Remove(path)
}

// ResolveTarget resolves targetArg against destinations using:
// (a) exact account_id match,
// (b) user@target_name or user@host[:port],
// (c) target_name or host[:port], optionally narrowed by accountFlag.
func ResolveTarget(destinations []Destination, targetArg, accountFlag string) (Destination, error) {
	targetArg = strings.TrimSpace(targetArg)
	accountFlag = strings.TrimSpace(accountFlag)
	if targetArg == "" {
		return Destination{}, errors.New("target is required")
	}

	// (a) exact account_id match
	for _, d := range destinations {
		if d.Account.ID == targetArg {
			if accountFlag != "" && !matchesAccountFlag(d, accountFlag) {
				return Destination{}, fmt.Errorf("account %q does not match --account %q", targetArg, accountFlag)
			}
			return d, nil
		}
	}

	var matches []Destination
	if at := strings.LastIndex(targetArg, "@"); at >= 0 {
		// (b) user@target_name or user@host[:port]
		userPart := targetArg[:at]
		hostPart := targetArg[at+1:]
		hostOnly, portNum, hasPort := splitOptionalPort(hostPart)
		for _, d := range destinations {
			if d.Account.Username != userPart {
				continue
			}
			if accountFlag != "" && !matchesAccountFlag(d, accountFlag) {
				continue
			}
			if hasPort {
				if d.Target.Port == portNum && (strings.EqualFold(d.Target.Host, hostOnly) || strings.EqualFold(d.Target.Name, hostOnly)) {
					matches = append(matches, d)
				}
			} else if d.Target.Name == hostPart || strings.EqualFold(d.Target.Host, hostPart) {
				matches = append(matches, d)
			}
		}
	} else {
		// (c) target_name or host[:port]
		hostOnly, portNum, hasPort := splitOptionalPort(targetArg)
		for _, d := range destinations {
			if accountFlag != "" && !matchesAccountFlag(d, accountFlag) {
				continue
			}
			if d.Target.Name == targetArg || strings.EqualFold(d.Target.Host, targetArg) {
				matches = append(matches, d)
				continue
			}
			if hasPort && d.Target.Port == portNum && (strings.EqualFold(d.Target.Host, hostOnly) || strings.EqualFold(d.Target.Name, hostOnly)) {
				matches = append(matches, d)
			}
		}
	}

	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) == 0 {
		return Destination{}, fmt.Errorf("target not found: %q", targetArg)
	}
	var lines []string
	for _, m := range matches {
		lines = append(lines, fmt.Sprintf("  %s (%s@%s:%d, target=%s)", m.Account.ID, m.Account.Username, m.Target.Host, m.Target.Port, m.Target.Name))
	}
	return Destination{}, fmt.Errorf("ambiguous target %q; specify --account or user@target:\n%s", targetArg, strings.Join(lines, "\n"))
}

func matchesAccountFlag(d Destination, accountFlag string) bool {
	return d.Account.ID == accountFlag || d.Account.Username == accountFlag
}

func splitOptionalPort(s string) (string, int, bool) {
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", 0, false
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return "", 0, false
	}
	return host, p, true
}
