package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultClientTimeout = 20 * time.Second

// APIError represents a structured HTTP error response from the Conduit server.
type APIError struct {
	StatusCode int
	Message    string `json:"error"`
	Code       string `json:"code"`
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("server returned HTTP %d", e.StatusCode)
}

// User represents a Conduit user returned by login.
type User struct {
	ID         string `json:"id"`
	Login      string `json:"login"`
	Name       string `json:"display_name"`
	Role       string `json:"role"`
	Enabled    bool   `json:"enabled"`
	MustChange bool   `json:"must_change_password"`
}

// LoginResponse is returned by POST /api/cli/login.
type LoginResponse struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	User      User   `json:"user"`
}

// Target describes a registered SSH target host.
type Target struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Environment   string `json:"environment"`
	Enabled       bool   `json:"enabled"`
	JumpAccountID string `json:"jump_account_id,omitempty"`
}

// Account describes a registered SSH account on a target.
type Account struct {
	ID        string `json:"id"`
	TargetID  string `json:"target_id"`
	Username  string `json:"ssh_username"`
	AuthType  string `json:"auth_type"`
	Enabled   bool   `json:"enabled"`
	Sharing   bool   `json:"sharing_enabled"`
	Recording bool   `json:"recording_enabled"`
}

// Destination represents one connectable target+account entry from GET /api/cli/targets.
type Destination struct {
	Target      Target   `json:"target"`
	Account     Account  `json:"account"`
	JumpAccount *Account `json:"jump_account,omitempty"`
	JumpTarget  *Target  `json:"jump_target,omitempty"`
}

// CertRequest is sent to POST /api/cli/certs.
type CertRequest struct {
	AccountID     string `json:"target_account_id"`
	PublicKey     string `json:"public_key"`
	JumpPublicKey string `json:"jump_public_key,omitempty"`
}

// CertTarget holds target metadata returned by POST /api/cli/certs.
type CertTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	SSHUsername string `json:"ssh_username"`
	Environment string `json:"environment"`
}

// CertJump holds jump host metadata returned by POST /api/cli/certs.
type CertJump struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	SSHUsername string `json:"ssh_username"`
	AuthType    string `json:"auth_type"`
	Certificate string `json:"certificate,omitempty"`
}

// CertResponse is returned by POST /api/cli/certs.
type CertResponse struct {
	Certificate string     `json:"certificate"`
	ExpiresAt   int64      `json:"expires_at"`
	Target      CertTarget `json:"target"`
	Jump        *CertJump  `json:"jump,omitempty"`
	KnownHosts  string     `json:"known_hosts"`
}

// Client is an HTTP client for the Conduit CLI API.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient constructs a Client for the given server URL and TLS options.
func NewClient(serverURL, caCertPath string, insecure bool) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if base == "" {
		return nil, fmt.Errorf("server URL is required (set --server, CONDUIT_SERVER_URL, or server.url in config.yaml)")
	}
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: insecure, //nolint:gosec
	}
	if caCertPath != "" {
		pemData, err := os.ReadFile(caCertPath)
		if err != nil {
			return nil, fmt.Errorf("read CA certificate %q: %w", caCertPath, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("parse CA certificate %q: no certificates found", caCertPath)
		}
		tlsCfg.RootCAs = pool
	}
	tr := &http.Transport{TLSClientConfig: tlsCfg}
	return &Client{
		baseURL: base,
		httpClient: &http.Client{
			Timeout:   defaultClientTimeout,
			Transport: tr,
		},
	}, nil
}

// Login authenticates with login/password via POST /api/cli/login.
func (c *Client) Login(ctx context.Context, login, password string) (*LoginResponse, error) {
	var resp LoginResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/cli/login", "", map[string]string{
		"login":    login,
		"password": password,
	}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// Logout revokes the current CLI token via POST /api/cli/logout.
// A 401 response is treated as already logged out.
func (c *Client) Logout(ctx context.Context, token string) error {
	err := c.doJSON(ctx, http.MethodPost, "/api/cli/logout", token, nil, nil)
	if apiErr, ok := err.(*APIError); ok && apiErr.StatusCode == http.StatusUnauthorized {
		return nil
	}
	return err
}

// Targets lists connectable targets for the authenticated CLI user.
func (c *Client) Targets(ctx context.Context, token string) ([]Destination, error) {
	var out []Destination
	if err := c.doJSON(ctx, http.MethodGet, "/api/cli/targets", token, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// IssueCert requests 12h SSH certificates and known_hosts entries from POST /api/cli/certs.
func (c *Client) IssueCert(ctx context.Context, token string, req CertRequest) (*CertResponse, error) {
	var out CertResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/cli/certs", token, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) doJSON(ctx context.Context, method, path, token string, reqBody, respBody any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		data, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{StatusCode: resp.StatusCode}
		_ = json.Unmarshal(raw, apiErr)
		return apiErr
	}
	if respBody != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, respBody); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
