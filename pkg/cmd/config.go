package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const (
	// envPrefix is prepended to every environment variable atta reads, e.g. ATTA_LOG_LEVEL.
	envPrefix = "ATTA"
	// defaultConfigPath is used when --config is not given; it may be missing.
	defaultConfigPath = ".atta/config.yml"
)

// appConfig is the application configuration. Each key can be set, from highest to lowest
// precedence, by a command-line flag, an ATTA_-prefixed environment variable, the config file,
// or the flag's default value.
type appConfig struct {
	// file is the config file that was read, or empty when only defaults and overrides apply.
	file     string
	LogLevel string `mapstructure:"log_level"`
	LogText  bool   `mapstructure:"log_text"`
}

// configFlags maps config keys to the persistent flags that override them.
var configFlags = map[string]string{
	"log_level": "log-level",
	"log_text":  "log-text",
}

// loadConfig builds the application configuration from the parsed flags, environment variables
// and the config file named by the --config flag. A missing file at the default path is not an
// error; a missing file at an explicitly given path, or a file that cannot be parsed, is.
func loadConfig(flags *pflag.FlagSet) (*appConfig, error) {
	// Binding the struct lets environment variables set keys that no flag or file mentions.
	v := viper.NewWithOptions(viper.ExperimentalBindStruct())

	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()

	for key, name := range configFlags {
		flag := flags.Lookup(name)
		if flag == nil {
			return nil, fmt.Errorf("flag --%s is not defined", name)
		}

		if err := v.BindPFlag(key, flag); err != nil {
			return nil, fmt.Errorf("failed to bind flag --%s: %w", name, err)
		}
	}

	if err := readConfigFile(v, flags); err != nil {
		return nil, err
	}

	var cfg appConfig
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	cfg.file = v.ConfigFileUsed()

	return &cfg, nil
}

// readConfigFile reads the file named by the --config flag into v. It skips the file when the
// flag was not set and nothing exists at the default path.
func readConfigFile(v *viper.Viper, flags *pflag.FlagSet) error {
	path := defaultConfigPath
	explicit := false

	if flag := flags.Lookup("config"); flag != nil {
		path = flag.Value.String()
		explicit = flag.Changed
	}

	if path == "" {
		return nil
	}

	if !explicit {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}

	v.SetConfigFile(path)

	if err := v.ReadInConfig(); err != nil {
		return fmt.Errorf("failed to read config file %s: %w", path, err)
	}

	return nil
}
