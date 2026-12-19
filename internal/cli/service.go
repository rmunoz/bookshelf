package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/service"
)

func newServiceCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Keep the web UI running in the background (macOS LaunchAgent)",
		Long: `Install "bookshelf serve" as a macOS LaunchAgent: it starts at login and
restarts if it stops, so the web UI is always at http://127.0.0.1:7878.

After upgrading the binary, run "bookshelf service install" again to restart
the service with the new version.`,
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(newServiceInstallCmd(a), newServiceUninstallCmd(), newServiceStatusCmd())
	return cmd
}

func serviceManager() (*service.Manager, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("bookshelf service is only supported on macOS (launchd)")
	}
	return service.New()
}

func newServiceInstallCmd(a *app) *cobra.Command {
	var addr string
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install or update the service and (re)start it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := serviceManager()
			if err != nil {
				return err
			}
			if err := requireLoopback(addr); err != nil {
				return err
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if exe, err = filepath.EvalSymlinks(exe); err != nil {
				return err
			}
			if strings.Contains(exe, "go-build") {
				return errors.New("this is a temporary `go run` binary; run it from an installed bookshelf (go install ./cmd/bookshelf)")
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			spec := service.Spec{
				Exe: exe, Addr: addr, DB: a.dbFlag,
				LogFile: filepath.Join(home, "Library", "Logs", "bookshelf", "serve.log"),
			}
			ctx := cmd.Context()
			if err := m.Install(ctx, spec); err != nil {
				return err
			}
			url := "http://" + addr
			if err := waitReady(ctx, url+"/api/config", 10*time.Second); err != nil {
				return fmt.Errorf("installed, but the UI did not answer at %s (see %s): %w", url, spec.LogFile, err)
			}
			fmt.Fprintf(a.out, "Service installed and running (%s).\nWeb UI: %s\nLog: %s\n", Version, url, spec.LogFile)
			return nil
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:7878", "loopback address to listen on")
	return cmd
}

func newServiceUninstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Stop the service and remove it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := serviceManager()
			if err != nil {
				return err
			}
			if err := m.Uninstall(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Service removed.")
			return nil
		},
	}
}

func newServiceStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the service is installed and running",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := serviceManager()
			if err != nil {
				return err
			}
			st := m.Status(cmd.Context())
			out := cmd.OutOrStdout()
			switch {
			case !st.Installed && !st.Loaded:
				fmt.Fprintln(out, "Not installed. Run: bookshelf service install")
			case st.PID > 0:
				fmt.Fprintf(out, "Running (pid %d).\n", st.PID)
			default:
				fmt.Fprintf(out, "Installed but not running (state: %s).\n", orDash(st.State))
			}
			return nil
		},
	}
}

func orDash(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// requireLoopback refuses addresses that would expose the library to the
// network from a service that is always on.
func requireLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --addr: %w", err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("--addr %q is not a loopback address; the service only listens on this machine", addr)
}

func waitReady(ctx context.Context, url string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = errors.New(resp.Status)
		}
		last = err
		select {
		case <-ctx.Done():
			return last
		case <-time.After(250 * time.Millisecond):
		}
	}
}
