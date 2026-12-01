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

	b := sshConfigWriter{tmpDir: tmpDir, knownHostsPath: r.cfg.KnownHosts}
	if strings.TrimSpace(m.KnownHosts) != "" {
		b.knownHostsPath = filepath.Join(tmpDir, "known_hosts")
		content := strings.TrimRight(m.KnownHosts, "\n") + "\n"
		if err := os.WriteFile(b.knownHostsPath, []byte(content), 0600); err != nil {
			return "", fmt.Errorf("write known_hosts: %w", err)
		}
		b.strictHostKeyChecking = true
	}

	jumpRef := ""
	if m.JumpHost != "" {
		jumpRef = "conduit-jump-0"
		if err := b.startHost(jumpRef, m.JumpHost, m.JumpPort, m.JumpUsername); err != nil {
			return "", err
		}
		if err := b.writeJumpAuth(jumpRef, args, r.cfg.JumpIdentity); err != nil {
			return "", err
		}
		b.endHost()
	}

	if err := b.startHost("target", m.Host, m.Port, m.SSHUsername); err != nil {
		return "", err
	}
	if jumpRef != "" {
		fmt.Fprintf(&b, "    ProxyJump %s\n", jumpRef)
	}
	if err := b.writeCertificate("target", m.PrivateKeyPEM, m.Certificate, ""); err != nil {
		return "", err
	}
	b.endHost()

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

type sshConfigWriter struct {
	strings.Builder
	tmpDir                string
	knownHostsPath        string
	strictHostKeyChecking bool
}

func (b *sshConfigWriter) startHost(alias, host string, port int, user string) error {
	if err := validateSSHConfigToken("user", user); err != nil {
		return err
	}
	if err := validateSSHConfigToken("host", host); err != nil {
		return err
	}
	if b.knownHostsPath != "" {
		if err := validateSSHConfigToken("known_hosts", b.knownHostsPath); err != nil {
			return err
		}
	}

	fmt.Fprintf(b, "Host %s\n", alias)
	fmt.Fprintf(b, "    HostName %s\n", host)
	fmt.Fprintf(b, "    Port %d\n", port)
	fmt.Fprintf(b, "    User %s\n", user)
	return nil
}

func (b *sshConfigWriter) endHost() {
	if b.knownHostsPath != "" {
		fmt.Fprintf(b, "    UserKnownHostsFile %s\n", b.knownHostsPath)
		if b.strictHostKeyChecking {
			b.WriteString("    StrictHostKeyChecking yes\n")
		}
	}
	b.WriteString("\n")
}

func (b *sshConfigWriter) writeCertificate(alias, privateKey, certificate, errorPrefix string) error {
	keyPath := filepath.Join(b.tmpDir, alias+"_key")
	certPath := filepath.Join(b.tmpDir, alias+"_cert")
	if err := os.WriteFile(keyPath, []byte(privateKey), 0600); err != nil {
		return fmt.Errorf("write %sprivate key: %w", errorPrefix, err)
	}
	if err := os.WriteFile(certPath, []byte(certificate), 0600); err != nil {
		return fmt.Errorf("write %scertificate: %w", errorPrefix, err)
	}

	fmt.Fprintf(b, "    IdentityFile %s\n", keyPath)
	fmt.Fprintf(b, "    CertificateFile %s\n", certPath)
	return nil
}

func (b *sshConfigWriter) writeJumpAuth(alias string, args SSHArgs, fallbackIdentity string) error {
	m := args.Material
	switch m.JumpAuthType {
	case "vault", "":
		return b.writeCertificate(alias, m.JumpPrivateKey, m.JumpCertificate, "jump ")
	case "pubkey":
		identity := strings.TrimSpace(args.JumpIdentity)
		if identity == "" {
			identity = fallbackIdentity
		}
		if identity == "" {
			return nil // OpenSSH uses the agent or its default keys.
		}
		return b.writeJumpIdentity(alias, identity, args.JumpPassphrase)
	default:
		return fmt.Errorf("unsupported jump auth type %q", m.JumpAuthType)
	}
}

func (b *sshConfigWriter) writeJumpIdentity(alias, identity, passphrase string) error {
	keyData, err := os.ReadFile(identity)
	if err != nil {
		return fmt.Errorf("read jump identity file %q: %w", identity, err)
	}
	defer clear(keyData)
	if passphrase != "" {
		passBytes := []byte(passphrase)
		defer clear(passBytes)
		decrypted, err := decryptPrivateKey(keyData, passBytes)
		if err != nil {
			return fmt.Errorf("decrypt jump identity file: %w", err)
		}
		defer clear(decrypted)
		keyData = decrypted
	}
	keyPath := filepath.Join(b.tmpDir, alias+"_key")
	if err := os.WriteFile(keyPath, keyData, 0600); err != nil {
		return fmt.Errorf("write jump identity key: %w", err)
	}
	fmt.Fprintf(b, "    IdentityFile %s\n", keyPath)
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
