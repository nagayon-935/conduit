package cli

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

// SSHArgs holds the resolved certificate material and options for running ssh.
type SSHArgs struct {
	Material       *CertCache
	JumpIdentity   string
	JumpPassphrase string
	SSHExtraArgs   []string
}

// Runner executes SSH via the native ssh command using server-issued certificates.
type Runner struct {
	cfg     *Config
	sshPath string
	logger  *slog.Logger
}

// NewRunner creates a new Runner.
func NewRunner(cfg *Config, logger *slog.Logger) (*Runner, error) {
	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		return nil, fmt.Errorf("ssh command not found in PATH: %w", err)
	}
	return &Runner{
		cfg:     cfg,
		sshPath: sshPath,
		logger:  logger,
	}, nil
}

// Run prepares keys/certificates/known_hosts in a private temp dir and runs ssh.
// It returns the ssh exit code, or 0 with an error for internal failures.
func (r *Runner) Run(ctx context.Context, args SSHArgs) (int, error) {
	if args.Material == nil {
		return 0, errors.New("certificate material is required")
	}

	tmpDir, err := os.MkdirTemp("", "conduit-cli-*")
	if err != nil {
		return 0, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() {
		r.logger.Debug("cleaning up temp dir", "path", tmpDir)
		_ = os.RemoveAll(tmpDir)
	}()

	configPath, err := r.writeSSHConfig(tmpDir, args)
	if err != nil {
		return 0, err
	}

	sshArgs := []string{"-F", configPath}
	if shouldAllocateTTY() {
		sshArgs = append(sshArgs, "-t")
		r.logger.Debug("allocating TTY")
	} else {
		sshArgs = append(sshArgs, "-T")
		r.logger.Debug("not allocating TTY")
	}
	sshArgs = append(sshArgs, "target")
	sshArgs = append(sshArgs, args.SSHExtraArgs...)

	r.logger.Info("starting ssh", "args", strings.Join(sshArgs, " "))

	cmd := exec.CommandContext(ctx, r.sshPath, sshArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start ssh: %w", err)
	}

	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), nil
		}
		return 0, fmt.Errorf("wait ssh: %w", err)
	}

	return 0, nil
}

func (r *Runner) writeSSHConfig(tmpDir string, args SSHArgs) (string, error) {
	m := args.Material

	knownHostsPath := r.cfg.KnownHosts
	strictHostKeyChecking := false
	if strings.TrimSpace(m.KnownHosts) != "" {
		knownHostsPath = filepath.Join(tmpDir, "known_hosts")
		content := strings.TrimRight(m.KnownHosts, "\n") + "\n"
		if err := os.WriteFile(knownHostsPath, []byte(content), 0600); err != nil {
			return "", fmt.Errorf("write known_hosts: %w", err)
		}
		strictHostKeyChecking = true
	}

	b := &strings.Builder{}
	jumpRef := ""
	if m.JumpHost != "" {
		jumpRef = "conduit-jump-0"
		if err := r.writeJumpBlock(b, tmpDir, jumpRef, m, args.JumpIdentity, args.JumpPassphrase, knownHostsPath, strictHostKeyChecking); err != nil {
			return "", err
		}
	}
	if err := r.writeTargetBlock(b, tmpDir, "target", m, jumpRef, knownHostsPath, strictHostKeyChecking); err != nil {
		return "", err
	}

	configPath := filepath.Join(tmpDir, "config")
	if err := os.WriteFile(configPath, []byte(b.String()), 0600); err != nil {
		return "", fmt.Errorf("write ssh config: %w", err)
	}
	return configPath, nil
}

func validateSSHConfigToken(name, v string) error {
	if v == "" || strings.ContainsAny(v, " \t\r\n\x00") || strings.HasPrefix(v, "-") {
		return fmt.Errorf("invalid %s %q", name, v)
	}
	return nil
}

func (r *Runner) writeTargetBlock(b *strings.Builder, tmpDir, alias string, m *CertCache, proxyJump, knownHostsPath string, strictHostKeyChecking bool) error {
	if err := validateSSHConfigToken("user", m.SSHUsername); err != nil {
		return err
	}
	if err := validateSSHConfigToken("host", m.Host); err != nil {
		return err
	}
	if knownHostsPath != "" {
		if err := validateSSHConfigToken("known_hosts", knownHostsPath); err != nil {
			return err
		}
	}

	keyPath := filepath.Join(tmpDir, alias+"_key")
	certPath := filepath.Join(tmpDir, alias+"_cert")
	if err := os.WriteFile(keyPath, []byte(m.PrivateKeyPEM), 0600); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}
	if err := os.WriteFile(certPath, []byte(m.Certificate), 0600); err != nil {
		return fmt.Errorf("write certificate: %w", err)
	}

	fmt.Fprintf(b, "Host %s\n", alias)
	fmt.Fprintf(b, "    HostName %s\n", m.Host)
	fmt.Fprintf(b, "    Port %d\n", m.Port)
	fmt.Fprintf(b, "    User %s\n", m.SSHUsername)
	if proxyJump != "" {
		fmt.Fprintf(b, "    ProxyJump %s\n", proxyJump)
	}
	fmt.Fprintf(b, "    IdentityFile %s\n", keyPath)
	fmt.Fprintf(b, "    CertificateFile %s\n", certPath)
	if knownHostsPath != "" {
		fmt.Fprintf(b, "    UserKnownHostsFile %s\n", knownHostsPath)
		if strictHostKeyChecking {
			b.WriteString("    StrictHostKeyChecking yes\n")
		}
	}
	b.WriteString("\n")
	return nil
}

func (r *Runner) writeJumpBlock(b *strings.Builder, tmpDir, alias string, m *CertCache, jumpIdentity, jumpPassphrase, knownHostsPath string, strictHostKeyChecking bool) error {
	if err := validateSSHConfigToken("user", m.JumpUsername); err != nil {
		return err
	}
	if err := validateSSHConfigToken("host", m.JumpHost); err != nil {
		return err
	}
	if knownHostsPath != "" {
		if err := validateSSHConfigToken("known_hosts", knownHostsPath); err != nil {
			return err
		}
	}

	fmt.Fprintf(b, "Host %s\n", alias)
	fmt.Fprintf(b, "    HostName %s\n", m.JumpHost)
	fmt.Fprintf(b, "    Port %d\n", m.JumpPort)
	fmt.Fprintf(b, "    User %s\n", m.JumpUsername)

	switch m.JumpAuthType {
	case "vault", "":
		keyPath := filepath.Join(tmpDir, alias+"_key")
		certPath := filepath.Join(tmpDir, alias+"_cert")
		if err := os.WriteFile(keyPath, []byte(m.JumpPrivateKey), 0600); err != nil {
			return fmt.Errorf("write jump private key: %w", err)
		}
		if err := os.WriteFile(certPath, []byte(m.JumpCertificate), 0600); err != nil {
			return fmt.Errorf("write jump certificate: %w", err)
		}
		fmt.Fprintf(b, "    IdentityFile %s\n", keyPath)
		fmt.Fprintf(b, "    CertificateFile %s\n", certPath)

	case "pubkey":
		identity := strings.TrimSpace(jumpIdentity)
		if identity == "" {
			identity = r.cfg.JumpIdentity
		}
		if identity != "" {
			keyData, err := os.ReadFile(identity)
			if err != nil {
				return fmt.Errorf("read jump identity file %q: %w", identity, err)
			}
			defer clear(keyData)
			if jumpPassphrase != "" {
				passBytes := []byte(jumpPassphrase)
				defer clear(passBytes)
				decrypted, err := decryptPrivateKey(keyData, passBytes)
				if err != nil {
					return fmt.Errorf("decrypt jump identity file: %w", err)
				}
				defer clear(decrypted)
				keyData = decrypted
			}
			keyPath := filepath.Join(tmpDir, alias+"_key")
			if err := os.WriteFile(keyPath, keyData, 0600); err != nil {
				return fmt.Errorf("write jump identity key: %w", err)
			}
			fmt.Fprintf(b, "    IdentityFile %s\n", keyPath)
		}

	default:
		return fmt.Errorf("unsupported jump auth type %q", m.JumpAuthType)
	}

	if knownHostsPath != "" {
		fmt.Fprintf(b, "    UserKnownHostsFile %s\n", knownHostsPath)
		if strictHostKeyChecking {
			b.WriteString("    StrictHostKeyChecking yes\n")
		}
	}
	b.WriteString("\n")
	return nil
}

// decryptPrivateKey decrypts an SSH private key and re-encodes it as PEM.
func decryptPrivateKey(keyData, passphrase []byte) ([]byte, error) {
	var rawKey interface{}
	var err error
	if len(passphrase) > 0 {
		rawKey, err = ssh.ParseRawPrivateKeyWithPassphrase(keyData, passphrase)
	} else {
		rawKey, err = ssh.ParseRawPrivateKey(keyData)
	}
	if err != nil {
		return nil, err
	}

	pemBlock, err := ssh.MarshalPrivateKey(rawKey, "")
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(pemBlock), nil
}
