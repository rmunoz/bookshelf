// Package service installs `bookshelf serve` as a macOS LaunchAgent, so the
// web UI is available after every login and restarts if it dies.
package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/template"
	"time"
)

// Label identifies the LaunchAgent.
const Label = "io.github.rmunoz.bookshelf"

// Spec describes the service to install.
type Spec struct {
	Exe     string // absolute path of the bookshelf binary
	Addr    string // listen address, e.g. 127.0.0.1:7878
	DB      string // database path; empty uses the usual resolution
	LogFile string // stdout and stderr go here
}

func (s Spec) args() []string {
	args := []string{s.Exe, "serve", "--addr", s.Addr}
	if s.DB != "" {
		args = append(args, "--db", s.DB)
	}
	return args
}

var plistTmpl = template.Must(template.New("plist").Funcs(template.FuncMap{"x": escape}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{x .Label}}</string>
	<key>ProgramArguments</key>
	<array>
{{- range .Args}}
		<string>{{x .}}</string>
{{- end}}
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>{{x .Log}}</string>
	<key>StandardErrorPath</key>
	<string>{{x .Log}}</string>
</dict>
</plist>
`))

func escape(s string) (string, error) {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return "", err
	}
	return b.String(), nil
}

// Plist renders the LaunchAgent definition.
func Plist(s Spec) ([]byte, error) {
	var b bytes.Buffer
	err := plistTmpl.Execute(&b, map[string]any{"Label": Label, "Args": s.args(), "Log": s.LogFile})
	return b.Bytes(), err
}

// Runner runs launchctl.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// Manager installs and controls the LaunchAgent.
type Manager struct {
	AgentsDir string // usually ~/Library/LaunchAgents
	UID       int
	Name      string // agent label; empty means Label
	Run       Runner
	// RetryDelay is the wait between bootstrap attempts (default 250ms).
	RetryDelay time.Duration
}

// New returns a Manager for the current user.
func New() (*Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Manager{
		AgentsDir:  filepath.Join(home, "Library", "LaunchAgents"),
		UID:        os.Getuid(),
		RetryDelay: 250 * time.Millisecond,
		Run: func(ctx context.Context, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
		},
	}, nil
}

// PlistPath is where the LaunchAgent definition lives.
func (m *Manager) PlistPath() string { return filepath.Join(m.AgentsDir, m.label()+".plist") }

func (m *Manager) label() string { return cmp.Or(m.Name, Label) }

func (m *Manager) domain() string { return "gui/" + strconv.Itoa(m.UID) }
func (m *Manager) target() string { return m.domain() + "/" + m.label() }

// Install writes the definition and (re)starts the service, so a new binary
// takes effect.
func (m *Manager) Install(ctx context.Context, s Spec) error {
	plist, err := Plist(s)
	if err != nil {
		return err
	}
	return m.load(ctx, plist, s.LogFile)
}

// load writes the definition and (re)loads it into launchd.
func (m *Manager) load(ctx context.Context, plist []byte, logFile string) error {
	for _, dir := range []string{m.AgentsDir, filepath.Dir(logFile)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := m.unload(ctx); err != nil {
		return err
	}
	if err := os.WriteFile(m.PlistPath(), plist, 0o644); err != nil {
		return err
	}
	// bootout returns before launchd has finished tearing the old service
	// down, and an immediate bootstrap then fails with an I/O error: retry.
	var out []byte
	var err error
	for range 20 {
		if out, err = m.Run(ctx, "bootstrap", m.domain(), m.PlistPath()); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(m.RetryDelay):
		}
	}
	return fmt.Errorf("launchctl bootstrap: %w: %s", err, strings.TrimSpace(string(out)))
}

// Uninstall stops the service and removes its definition.
func (m *Manager) Uninstall(ctx context.Context) error {
	if err := m.unload(ctx); err != nil {
		return err
	}
	if err := os.Remove(m.PlistPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// unload stops the service if it is loaded.
func (m *Manager) unload(ctx context.Context) error {
	if _, err := m.Run(ctx, "print", m.target()); err != nil {
		return nil // not loaded
	}
	if out, err := m.Run(ctx, "bootout", m.target()); err != nil {
		return fmt.Errorf("launchctl bootout: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Status describes the installed service.
type Status struct {
	Installed bool   // the plist exists
	Loaded    bool   // launchd knows the service
	State     string // e.g. "running", "waiting"
	PID       int
}

var (
	stateRe = regexp.MustCompile(`(?m)^\s*state = (\S+)`)
	pidRe   = regexp.MustCompile(`(?m)^\s*pid = (\d+)`)
)

// Status reports whether the service is installed and running.
func (m *Manager) Status(ctx context.Context) Status {
	var st Status
	if _, err := os.Stat(m.PlistPath()); err == nil {
		st.Installed = true
	}
	out, err := m.Run(ctx, "print", m.target())
	if err != nil {
		return st
	}
	st.Loaded = true
	if g := stateRe.FindSubmatch(out); g != nil {
		st.State = string(g[1])
	}
	if g := pidRe.FindSubmatch(out); g != nil {
		st.PID, _ = strconv.Atoi(string(g[1]))
	}
	return st
}
