// Package config resolves bookshelf settings from flags, the environment and
// the config file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// EnvDB is the environment variable that overrides the database path.
const EnvDB = "BOOKSHELF_DB"

// File is the content of config.toml.
type File struct {
	DBPath string `toml:"db_path"`
}

// Dir returns the configuration directory ($XDG_CONFIG_HOME/bookshelf).
func Dir() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "bookshelf"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "bookshelf"), nil
}

// DefaultDBPath returns $XDG_DATA_HOME/bookshelf/bookshelf.db.
func DefaultDBPath() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "bookshelf", "bookshelf.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "bookshelf", "bookshelf.db"), nil
}

// DBPath resolves the database path: flag, then BOOKSHELF_DB, then db_path
// in config.toml, then the default.
func DBPath(flag string) (string, error) {
	if flag != "" {
		return ExpandHome(flag)
	}
	if env := os.Getenv(EnvDB); env != "" {
		return ExpandHome(env)
	}
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	var f File
	_, err = toml.DecodeFile(filepath.Join(dir, "config.toml"), &f)
	switch {
	case err == nil && f.DBPath != "":
		return ExpandHome(f.DBPath)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("read config: %w", err)
	}
	return DefaultDBPath()
}

// ExpandHome replaces a leading ~ with the user's home directory.
func ExpandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~")), nil
}
