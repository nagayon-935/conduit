package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/nagayon-935/conduit/internal/cli"
	"github.com/nagayon-935/conduit/internal/sshconn"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/term"
)

const (
	exitConfigError = 1
	exitAuthError   = 2
	exitKeyError    = 3
	exitSSHNotFound = 4
	exitInterrupted = 130
)

func main() {
	if err := rootCmd.Execute(); err != nil {
		printError(err, exitConfigError)
	}
}

var rootCmd = &cobra.Command{
	Use:   "conduit-cli",
	Short: "Conduit SSH client",
	Long: `conduit-cli authenticates with the Conduit server to obtain short-lived
SSH certificates and verified known_hosts entries for authorized targets.`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var loginCmd = &cobra.Command{
	Use:           "login",
	Short:         "Authenticate with the Conduit server",
	Args:          cobra.NoArgs,
	RunE:          runLogin,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var logoutCmd = &cobra.Command{
	Use:           "logout",
	Short:         "Revoke the CLI session and wipe cached certificates",
	Args:          cobra.NoArgs,
	RunE:          runLogout,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var listCmd = &cobra.Command{
	Use:           "list",
	Aliases:       []string{"targets"},
	Short:         "List authorized SSH targets",
	Args:          cobra.NoArgs,
	RunE:          runList,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var sshCmd = &cobra.Command{
	Use:           "ssh <target> [-- [remote-command...]]",
	Short:         "Connect to an authorized target via SSH",
	Args:          cobra.MinimumNArgs(1),
	RunE:          runSSH,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var version = "0.2.0"

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version information",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Fprintln(cmd.OutOrStdout(), "conduit-cli version", version)
	},
}

func init() {
	rootCmd.PersistentFlags().String("config", "", "Path to config file")
	rootCmd.PersistentFlags().String("server", "", "Conduit server URL (overrides CONDUIT_SERVER_URL)")
	rootCmd.PersistentFlags().String("ca-cert", "", "Path to CA certificate file for server TLS")
	rootCmd.PersistentFlags().Bool("insecure", false, "Skip server TLS certificate verification")
	rootCmd.PersistentFlags().String("known-hosts", "", "Path to fallback known_hosts file")
	rootCmd.PersistentFlags().String("log-level", "", "Log level: silent, info, debug")

	loginCmd.Flags().StringP("user", "u", "", "Login username")

	sshCmd.Flags().String("account", "", "SSH account ID or username to disambiguate targets")
	sshCmd.Flags().String("jump-identity", "", "Path to private key file for pubkey ProxyJump host")
	sshCmd.Flags().String("jump-passphrase", "", "Passphrase for the ProxyJump private key")
	sshCmd.Flags().Bool("no-cache", false, "Bypass 12h certificate cache and request a fresh certificate")
	sshCmd.Flags().CountP("verbose", "v", "Increase verbosity (-v=info, -vv=debug)")

	rootCmd.AddCommand(loginCmd)
	rootCmd.AddCommand(logoutCmd)
	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(sshCmd)
	rootCmd.AddCommand(versionCmd)

	cli.RegisterEnvBindings()

	bindPFlag(viper.GetViper(), rootCmd, "server.url", "server")
	bindPFlag(viper.GetViper(), rootCmd, "server.ca_cert", "ca-cert")
	bindPFlag(viper.GetViper(), rootCmd, "server.insecure", "insecure")
	bindPFlag(viper.GetViper(), rootCmd, "ssh.known_hosts", "known-hosts")
	bindPFlag(viper.GetViper(), rootCmd, "log.level", "log-level")
}

func loadCLIConfig() (*cli.Config, error) {
	configPath := getStringFlag(rootCmd, "config")
	cfg, err := cli.LoadConfig(configPath)
	if err != nil {
		return nil, &exitError{code: exitConfigError, err: err}
	}
	return cfg, nil
}

func runLogin(cmd *cobra.Command, _ []string) error {
	cfg, err := loadCLIConfig()
	if err != nil {
		return err
	}
	client, err := cli.NewClient(cfg.ServerURL, cfg.CACert, cfg.Insecure)
	if err != nil {
		return &exitError{code: exitConfigError, err: err}
	}

	reader := bufio.NewReader(cmd.InOrStdin())
	login := strings.TrimSpace(getStringFlag(cmd, "user"))
	if login == "" {
		fmt.Fprint(cmd.ErrOrStderr(), "Login: ")
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return &exitError{code: exitConfigError, err: fmt.Errorf("read login: %w", err)}
		}
		login = strings.TrimSpace(line)
	}
	if login == "" {
		return &exitError{code: exitConfigError, err: errors.New("login is required")}
	}

	password, err := readPassword(cmd.InOrStdin(), cmd.ErrOrStderr(), reader)
	if err != nil {
		return &exitError{code: exitConfigError, err: err}
	}
	if password == "" {
		return &exitError{code: exitConfigError, err: errors.New("password is required")}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	resp, err := client.Login(ctx, login, password)
	if err != nil {
		return classifyError(err)
	}

	sess := cli.Session{
		ServerURL: cfg.ServerURL,
		Token:     resp.Token,
		ExpiresAt: resp.ExpiresAt,
		Login:     resp.User.Login,
	}
	if err := cli.SaveSession(cfg.ConfigDir, sess); err != nil {
		return &exitError{code: exitConfigError, err: fmt.Errorf("save session: %w", err)}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Logged in as %s (expires %s)\n", resp.User.Login, time.Unix(resp.ExpiresAt, 0).Format(time.RFC3339))
	return nil
}

func readPassword(in io.Reader, errOut io.Writer, reader *bufio.Reader) (string, error) {
	fmt.Fprint(errOut, "Password: ")
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(errOut)
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		defer clear(b)
		return string(b), nil
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func runLogout(cmd *cobra.Command, _ []string) error {
	cfg, err := loadCLIConfig()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var logoutErr error
	if sess, err := cli.LoadSession(cfg.ConfigDir); err == nil {
		serverURL := cfg.ServerURL
		if serverURL == "" {
			serverURL = sess.ServerURL
		}
		if serverURL != "" {
			client, cerr := cli.NewClient(serverURL, cfg.CACert, cfg.Insecure)
			if cerr != nil {
				logoutErr = cerr
			} else {
				logoutErr = client.Logout(ctx, sess.Token)
			}
		}
	}

	if wipeErr := cli.WipeSessionAndCache(cfg.ConfigDir); wipeErr != nil {
		return &exitError{code: exitConfigError, err: wipeErr}
	}
	if logoutErr != nil {
		return classifyError(logoutErr)
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Logged out and cleared cached credentials.")
	return nil
}

func runList(cmd *cobra.Command, _ []string) error {
	cfg, err := loadCLIConfig()
	if err != nil {
		return err
	}
	sess, client, err := loadActiveSession(cfg)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dests, err := client.Targets(ctx, sess.Token)
	if err != nil {
		return classifyError(err)
	}
	printTargets(cmd.OutOrStdout(), dests)
	return nil
}

func printTargets(w io.Writer, dests []cli.Destination) {
	if len(dests) == 0 {
		fmt.Fprintln(w, "No authorized targets available.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tTARGET\tENV\tJUMP\tACCOUNT_ID")
	for _, d := range dests {
		jump := "-"
		if d.JumpTarget != nil && d.JumpAccount != nil {
			jump = fmt.Sprintf("%s@%s:%d (%s)", d.JumpAccount.Username, d.JumpTarget.Host, d.JumpTarget.Port, d.JumpAccount.AuthType)
		}
		env := d.Target.Environment
		if env == "" {
			env = "-"
		}
		fmt.Fprintf(tw, "%s\t%s@%s:%d\t%s\t%s\t%s\n",
			d.Target.Name, d.Account.Username, d.Target.Host, d.Target.Port, env, jump, d.Account.ID)
	}
	_ = tw.Flush()
}

func runSSH(cmd *cobra.Command, args []string) error {
	cfg, err := loadCLIConfig()
	if err != nil {
		return err
	}

	logLevel := cfg.LogLevel
	if verbose, _ := cmd.Flags().GetCount("verbose"); verbose > 0 {
		if verbose >= 2 {
			logLevel = "debug"
		} else {
			logLevel = "info"
		}
	}
	logger := newLogger(logLevel)

	sess, client, err := loadActiveSession(cfg)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dests, err := client.Targets(ctx, sess.Token)
	if err != nil {
		return classifyError(err)
	}
	dest, err := cli.ResolveTarget(dests, args[0], getStringFlag(cmd, "account"))
	if err != nil {
		return &exitError{code: exitConfigError, err: err}
	}

	noCache, _ := cmd.Flags().GetBool("no-cache")
	material, cacheHit, err := prepareCertMaterial(ctx, client, cfg, sess, dest, noCache, logger)
	if err != nil {
		return classifyError(err)
	}
	if cacheHit {
		logger.Info("using cached 12h certificate", "account_id", dest.Account.ID)
	} else {
		logger.Info("issued new 12h certificate", "account_id", dest.Account.ID)
	}

	runner, err := cli.NewRunner(cfg, logger)
	if err != nil {
		return &exitError{code: exitSSHNotFound, err: err}
	}

	code, err := runner.Run(ctx, cli.SSHArgs{
		Material:       material,
		JumpIdentity:   getStringFlag(cmd, "jump-identity"),
		JumpPassphrase: getStringFlag(cmd, "jump-passphrase"),
		SSHExtraArgs:   args[1:],
	})
	if err != nil {
		return classifyError(err)
	}
	os.Exit(code)
	return nil
}

func loadActiveSession(cfg *cli.Config) (*cli.Session, *cli.Client, error) {
	sess, err := cli.LoadSession(cfg.ConfigDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, &exitError{code: exitAuthError, err: errors.New("not logged in; run `conduit-cli login` first")}
		}
		return nil, nil, &exitError{code: exitConfigError, err: err}
	}
	serverURL := cfg.ServerURL
	if serverURL == "" {
		serverURL = sess.ServerURL
	} else if serverURL != sess.ServerURL {
		return nil, nil, &exitError{code: exitAuthError, err: fmt.Errorf("logged in to %s, not %s; run `conduit-cli login`", sess.ServerURL, serverURL)}
	}
	if time.Now().Unix() >= sess.ExpiresAt {
		return nil, nil, &exitError{code: exitAuthError, err: errors.New("CLI session expired; run `conduit-cli login`")}
	}
	client, err := cli.NewClient(serverURL, cfg.CACert, cfg.Insecure)
	if err != nil {
		return nil, nil, &exitError{code: exitConfigError, err: err}
	}
	return sess, client, nil
}

func prepareCertMaterial(ctx context.Context, client *cli.Client, cfg *cli.Config, sess *cli.Session, dest cli.Destination, noCache bool, logger *slog.Logger) (*cli.CertCache, bool, error) {
	now := time.Now().Unix()
	if !noCache {
		if cached, ok := cli.LoadValidCertCache(cfg.ConfigDir, sess.ServerURL, sess.Login, dest.Account.ID, &dest, now); ok {
			return cached, true, nil
		}
	}

	privPEM, pubOpenSSH, err := sshconn.GenerateKeyPair()
	if err != nil {
		return nil, false, fmt.Errorf("generate key pair: %w", err)
	}
	defer clear(privPEM)

	var jumpPrivPEM []byte
	var jumpPubOpenSSH string
	if dest.JumpTarget != nil && dest.JumpAccount != nil && (dest.JumpAccount.AuthType == "vault" || dest.JumpAccount.AuthType == "") {
		jumpPrivPEM, jumpPubOpenSSH, err = sshconn.GenerateKeyPair()
		if err != nil {
			return nil, false, fmt.Errorf("generate key pair: %w", err)
		}
		defer clear(jumpPrivPEM)
	}

	resp, err := client.IssueCert(ctx, sess.Token, cli.CertRequest{
		AccountID:     dest.Account.ID,
		PublicKey:     pubOpenSSH,
		JumpPublicKey: jumpPubOpenSSH,
	})
	if err != nil {
		return nil, false, err
	}

	entry := &cli.CertCache{
		AccountID:     dest.Account.ID,
		TargetID:      resp.Target.ID,
		TargetName:    resp.Target.Name,
		Host:          resp.Target.Host,
		Port:          resp.Target.Port,
		SSHUsername:   resp.Target.SSHUsername,
		Environment:   resp.Target.Environment,
		PrivateKeyPEM: string(privPEM),
		Certificate:   resp.Certificate,
		KnownHosts:    resp.KnownHosts,
		ExpiresAt:     resp.ExpiresAt,
	}
	if resp.Jump != nil {
		entry.JumpHost = resp.Jump.Host
		entry.JumpPort = resp.Jump.Port
		entry.JumpUsername = resp.Jump.SSHUsername
		entry.JumpAuthType = resp.Jump.AuthType
		if resp.Jump.AuthType == "vault" || resp.Jump.AuthType == "" {
			entry.JumpPrivateKey = string(jumpPrivPEM)
			entry.JumpCertificate = resp.Jump.Certificate
		}
	}
	if err := cli.SaveCertCache(cfg.ConfigDir, sess.ServerURL, sess.Login, dest.Account.ID, entry); err != nil {
		logger.Warn("failed to save certificate cache", "error", err)
	}
	return entry, false, nil
}

func bindPFlag(v *viper.Viper, cmd *cobra.Command, key, flagName string) {
	flagSet := cmd.Flags()
	if cmd.PersistentFlags().Lookup(flagName) != nil {
		flagSet = cmd.PersistentFlags()
	}
	if err := v.BindPFlag(key, flagSet.Lookup(flagName)); err != nil {
		panic(fmt.Sprintf("bind flag %q: %v", flagName, err))
	}
}

func getStringFlag(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func newLogger(level string) *slog.Logger {
	var programLevel slog.Level
	switch strings.ToLower(level) {
	case "debug":
		programLevel = slog.LevelDebug
	case "info":
		programLevel = slog.LevelInfo
	case "warn":
		programLevel = slog.LevelWarn
	case "error":
		programLevel = slog.LevelError
	default:
		programLevel = slog.LevelError + 1 // silent
	}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: programLevel})
	return slog.New(handler)
}

// exitError wraps an error with a specific exit code.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func printError(err error, defaultCode int) {
	var ee *exitError
	code := defaultCode
	if errors.As(err, &ee) {
		code = ee.code
		err = ee.err
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(code)
}

func classifyError(err error) error {
	var existing *exitError
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, context.Canceled) {
		return &exitError{code: exitInterrupted, err: errors.New("interrupted")}
	}
	var apiErr *cli.APIError
	if errors.As(err, &apiErr) {
		if apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden {
			return &exitError{code: exitAuthError, err: apiErr}
		}
		return &exitError{code: exitAuthError, err: apiErr}
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "generate key pair"):
		return &exitError{code: exitKeyError, err: err}
	case strings.Contains(msg, "ssh command not found"):
		return &exitError{code: exitSSHNotFound, err: err}
	default:
		return &exitError{code: exitConfigError, err: err}
	}
}
