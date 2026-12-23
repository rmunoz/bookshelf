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

// EnvEmbedModel overrides the embedding model; "off" disables semantic search.
const EnvEmbedModel = "BOOKSHELF_EMBED_MODEL"

// File is the content of config.toml.
type File struct {
	DBPath string `toml:"db_path"`
	// EmbedModel is the Ollama embedding model for semantic search
	// (default nomic-embed-text); "off" disables it.
	EmbedModel string `toml:"embed_model"`
	// PDFRoot is where PDF copies live; relative file paths are resolved
	// against it.
	PDFRoot string `toml:"pdf_root"`
	// PapersRoot is a second folder that scan looks at (default ~/Papers).
	PapersRoot string `toml:"papers_root"`
	// BackupDir is the Proton Drive folder of the remote backup
	// (default /my-files/Bookshelf).
	BackupDir string `toml:"backup_dir"`
	// ProtonDrive is the proton-drive executable, if not in PATH.
	ProtonDrive string `toml:"proton_drive"`
}

// Papers returns the folder for papers.
func (f File) Papers() string {
	if f.PapersRoot != "" {
		return f.PapersRoot
	}
	return "~/Papers"
}

// Load reads config.toml; a missing file is an empty configuration.
func Load() (File, error) {
	var f File
	dir, err := Dir()
	if err != nil {
		return f, err
	}
	_, err = toml.DecodeFile(filepath.Join(dir, "config.toml"), &f)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return f, fmt.Errorf("read config: %w", err)
	}
	return f, nil
}

// EmbedModel resolves the embedding model: BOOKSHELF_EMBED_MODEL, then
// embed_model in config.toml, then "" (the default model).
func EmbedModel() (string, error) {
	if env := os.Getenv(EnvEmbedModel); env != "" {
		return env, nil
	}
	f, err := Load()
	return f.EmbedModel, err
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
	f, err := Load()
	if err != nil {
		return "", err
	}
	if f.DBPath != "" {
		return ExpandHome(f.DBPath)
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
