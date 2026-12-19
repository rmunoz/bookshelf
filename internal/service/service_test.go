package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rmunoz/bookshelf/internal/service"
)

func TestPlist(t *testing.T) {
	out, err := service.Plist(service.Spec{
		Exe: "/Users/me/go/bin/book&shelf", Addr: "127.0.0.1:7878", DB: "/data/b.db", LogFile: "/logs/serve.log",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>" + service.Label + "</string>",
		"<string>/Users/me/go/bin/book&amp;shelf</string>",
		"<string>serve</string>", "<string>--addr</string>", "<string>--db</string>", "<string>/data/b.db</string>",
		"<key>RunAtLoad</key>\n\t<true/>", "<key>KeepAlive</key>\n\t<true/>",
		"<key>StandardOutPath</key>\n\t<string>/logs/serve.log</string>",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plist lacks %q:\n%s", want, out)
		}
	}
	out, _ = service.Plist(service.Spec{Exe: "/b", Addr: "a:1", LogFile: "/l"})
	if strings.Contains(string(out), "--db") {
		t.Errorf("plist has --db without a database:\n%s", out)
	}
}

// fakeLaunchctl tracks whether the service is loaded.
type fakeLaunchctl struct {
	loaded bool
	calls  []string
	// failBootstrap makes that many bootstrap calls fail, like launchd does
	// right after a bootout.
	failBootstrap int
}

func (f *fakeLaunchctl) run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args[0])
	switch args[0] {
	case "print":
		if !f.loaded {
			return []byte("not found"), errors.New("exit 113")
		}
		return []byte("service = {\n\tstate = running\n\tpid = 4242\n}"), nil
	case "bootstrap":
		if f.failBootstrap > 0 {
			f.failBootstrap--
			return []byte("Input/output error"), errors.New("exit 5")
		}
		f.loaded = true
	case "bootout":
		f.loaded = false
	}
	return nil, nil
}

func newManager(t *testing.T) (*service.Manager, *fakeLaunchctl) {
	f := &fakeLaunchctl{}
	return &service.Manager{AgentsDir: filepath.Join(t.TempDir(), "LaunchAgents"), UID: 501, Run: f.run}, f
}

func TestInstallUninstall(t *testing.T) {
	ctx := t.Context()
	m, f := newManager(t)
	spec := service.Spec{Exe: "/b", Addr: "127.0.0.1:7878", LogFile: filepath.Join(t.TempDir(), "logs", "serve.log")}

	if st := m.Status(ctx); st.Installed || st.Loaded {
		t.Fatalf("fresh status = %+v", st)
	}
	if err := m.Install(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(ctx); !st.Installed || !st.Loaded || st.PID != 4242 || st.State != "running" {
		t.Fatalf("status after install = %+v", st)
	}
	if _, err := os.Stat(filepath.Dir(spec.LogFile)); err != nil {
		t.Fatal("log dir not created")
	}

	// Installing again restarts the service: bootout before bootstrap.
	f.calls = nil
	if err := m.Install(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if got := f.calls; !slices.Equal(got, []string{"print", "bootout", "bootstrap"}) {
		t.Fatalf("reinstall calls = %v", got)
	}

	if err := m.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(ctx); st.Installed || st.Loaded {
		t.Fatalf("status after uninstall = %+v", st)
	}
	if err := m.Uninstall(ctx); err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
}

func TestInstallRetriesBootstrap(t *testing.T) {
	m, f := newManager(t)
	m.RetryDelay = time.Millisecond
	f.failBootstrap = 3
	if err := m.Install(t.Context(), service.Spec{Exe: "/b", Addr: "a:1", LogFile: filepath.Join(t.TempDir(), "l")}); err != nil {
		t.Fatal(err)
	}
	if !f.loaded {
		t.Fatal("service not loaded")
	}

	f.loaded, f.failBootstrap = false, 1000
	if err := m.Install(t.Context(), service.Spec{Exe: "/b", Addr: "a:1", LogFile: filepath.Join(t.TempDir(), "l")}); err == nil {
		t.Fatal("expected an error when bootstrap never succeeds")
	}
}
