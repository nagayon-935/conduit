package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// Config holds the resolved configuration for conduit-cli.
type Config struct {
	ServerURL    string
	CACert       string
	Insecure     bool
	KnownHosts   string
	JumpIdentity string
	LogLevel     string
	ConfigDir    string
}

const (
	// DefaultLogLevel is the default log verbosity.
	DefaultLogLevel = "silent"
)

// RegisterEnvBindings binds environment variables to viper keys.
// This should be called before LoadConfig.
func RegisterEnvBindings() {
	_ = viper.BindEnv("server.url", "CONDUIT_SERVER_URL")
	_ = viper.BindEnv("server.ca_cert", "CONDUIT_CA_CERT")
	_ = viper.BindEnv("server.insecure", "CONDUIT_INSECURE")
	_ = viper.BindEnv("ssh.known_hosts", "CONDUIT_KNOWN_HOSTS")
	_ = viper.BindEnv("ssh.jump_identity", "CONDUIT_JUMP_IDENTITY")
	_ = viper.BindEnv("log.level", "CONDUIT_LOG_LEVEL")
}

// ResolveConfigDir returns the configuration/cache directory path.
func ResolveConfigDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("CONDUIT_CONFIG")); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); v != "" {
		return filepath.Join(v, "conduit"), nil
	}
	home, err := userHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "conduit"), nil
}

func userHomeDir() (string, error) {
	if home := os.Getenv("HOME"); home != "" {
		return home, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}
	return home, nil
}

// EnsureDir0700 creates dir if missing and enforces 0700 permissions.
func EnsureDir0700(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.Chmod(dir, 0700)
}

// LoadConfig reads the configuration file (if present) and environment variables,
// applies defaults, and returns a resolved Config.
func LoadConfig(configPath string) (*Config, error) {
	viper.SetDefault("log.level", DefaultLogLevel)

	home, err := userHomeDir()
	if err != nil {
		return nil, err
	}
	viper.SetDefault("ssh.known_hosts", filepath.Join(home, ".ssh", "known_hosts"))

	configDir, err := ResolveConfigDir()
	if err != nil {
		return nil, err
	}

	if configPath != "" {
		viper.SetConfigFile(configPath)
	} else {
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
		viper.AddConfigPath(configDir)
	}

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
	}

	return buildConfig(configDir), nil
}

func buildConfig(configDir string) *Config {
	return &Config{
		ServerURL:    strings.TrimRight(strings.TrimSpace(viper.GetString("server.url")), "/"),
		CACert:       os.ExpandEnv(strings.TrimSpace(viper.GetString("server.ca_cert"))),
		Insecure:     viper.GetBool("server.insecure"),
		KnownHosts:   os.ExpandEnv(strings.TrimSpace(viper.GetString("ssh.known_hosts"))),
		JumpIdentity: os.ExpandEnv(strings.TrimSpace(viper.GetString("ssh.jump_identity"))),
		LogLevel:     strings.TrimSpace(viper.GetString("log.level")),
		ConfigDir:    configDir,
	}
}
