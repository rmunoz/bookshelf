// Package remote keeps a copy of the library in cloud storage: the latest
// database snapshot, the config file and the PDF folders.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// Runner runs the proton-drive CLI and returns its standard output.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// Proton drives Proton Drive through its command-line client. The CLI holds
// the login session; bookshelf stores no credentials.
type Proton struct{ Run Runner }

// FindCLI returns the proton-drive executable: the configured one, the one in
// PATH, or ~/.local/bin (launchd starts jobs with a minimal PATH).
func FindCLI(configured string) (string, error) {
	if configured != "" {
		return exec.LookPath(configured)
	}
	if p, err := exec.LookPath("proton-drive"); err == nil {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	p, err := exec.LookPath(filepath.Join(home, ".local", "bin", "proton-drive"))
	if err != nil {
		return "", errors.New("proton-drive not found: install it or set proton_drive in config.toml")
	}
	return p, nil
}

// NewProton runs the executable at exe.
func NewProton(exe string) *Proton {
	return &Proton{Run: func(ctx context.Context, args ...string) ([]byte, error) {
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			msg := lastLine(stderr.String())
			if msg == "" {
				msg = lastLine(stdout.String())
			}
			return stdout.Bytes(), fmt.Errorf("proton-drive %s: %w: %s", strings.Join(args[:2], " "), err, msg)
		}
		return stdout.Bytes(), nil
	}}
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndexByte(s, '\n')+1:]
}

// EnsureFolder creates the remote folder, and its parents, if missing.
func (p *Proton) EnsureFolder(ctx context.Context, dir string) error {
	dir = path.Clean(dir)
	parts := strings.Split(strings.TrimPrefix(dir, "/"), "/")
	if len(parts) < 2 || parts[0] != "my-files" {
		return fmt.Errorf("backup folder %q must be inside /my-files", dir)
	}
	current := "/" + parts[0]
	for _, name := range parts[1:] {
		next := current + "/" + name
		if _, err := p.Run(ctx, "filesystem", "info", next); err != nil {
			if _, err := p.Run(ctx, "filesystem", "create-folder", current, name); err != nil {
				return err
			}
		}
		current = next
	}
	return nil
}

// Summary is what an upload did.
type Summary struct {
	Uploaded int   `json:"transferredItems"`
	Bytes    int64 `json:"transferredBytes"`
	Skipped  int   `json:"skippedItems"`
	Failed   int   `json:"failedItems"`
}

// Upload copies local files and folders into dir. Unchanged files are
// skipped by the CLI; changed ones get a new revision; nothing is deleted.
func (p *Proton) Upload(ctx context.Context, dir string, local ...string) (Summary, error) {
	var s Summary
	args := []string{"filesystem", "upload", "-f", "create-new-revision", "-d", "merge", "--skip-thumbnails", "--json"}
	args = append(append(args, local...), dir)
	out, err := p.Run(ctx, args...)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(lastLine(string(out))), &s); err != nil {
		return s, fmt.Errorf("read upload summary %q: %w", lastLine(string(out)), err)
	}
	if s.Failed > 0 {
		return s, fmt.Errorf("%d items failed to upload: %s", s.Failed, lastLine(string(out)))
	}
	return s, nil
}

// File is a file in a remote folder.
type File struct {
	Name string
	Size int64 // of the content, before encryption
}

// Files lists the files in dir.
func (p *Proton) Files(ctx context.Context, dir string) ([]File, error) {
	out, err := p.Run(ctx, "filesystem", "list", dir, "--json")
	if err != nil {
		return nil, err
	}
	var nodes []struct {
		Type string `json:"type"`
		Name struct {
			Value string `json:"value"`
		} `json:"name"`
		ActiveRevision struct {
			ClaimedSize int64 `json:"claimedSize"`
		} `json:"activeRevision"`
	}
	if err := json.Unmarshal(out, &nodes); err != nil {
		return nil, fmt.Errorf("read listing of %s: %w", dir, err)
	}
	var files []File
	for _, n := range nodes {
		if n.Type == "file" {
			files = append(files, File{Name: n.Name.Value, Size: n.ActiveRevision.ClaimedSize})
		}
	}
	return files, nil
}

// Delete permanently removes one file. The CLI only deletes trashed items,
// which it addresses by name, so the name must be unique in the trash.
func (p *Proton) Delete(ctx context.Context, dir, name string) error {
	for _, target := range [][]string{{"trash", dir + "/" + name}, {"delete", "/trash/" + name}} {
		out, err := p.Run(ctx, "filesystem", target[0], target[1], "--json")
		if err != nil {
			return err
		}
		var results []struct {
			OK bool `json:"ok"`
		}
		if err := json.Unmarshal(out, &results); err != nil || len(results) != 1 || !results[0].OK {
			return fmt.Errorf("%s %s failed: %s", target[0], target[1], strings.TrimSpace(string(out)))
		}
	}
	return nil
}
