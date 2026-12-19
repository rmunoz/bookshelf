package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
