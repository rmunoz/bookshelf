package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/config"
	"github.com/rmunoz/bookshelf/internal/remote"
	"github.com/rmunoz/bookshelf/internal/service"
)

// Scheduled runs often start right after wake, before the network is up.
const (
	backupAttempts = 3
	backupRetry    = 5 * time.Minute
	backupTimeout  = time.Hour
)

func newBackupCmd(a *app) *cobra.Command {
	var toRemote, force, scheduled bool
	cmd := &cobra.Command{
		Use:   "backup [dest]",
		Short: "Back up the database, locally or with the PDFs to Proton Drive",
		Long: `Write a consistent snapshot of the database. Without a destination, it goes
next to the database as bookshelf-<timestamp>.db.

With --remote, upload the snapshot, config.toml and the PDF folders to Proton
Drive (backup_dir in config.toml, default /my-files/Bookshelf) with the
proton-drive CLI, which must be logged in. Only the latest database snapshot
is kept (bookshelf-<timestamp>.db.gz); the previous one is deleted for good.
Unchanged PDFs are skipped, changed ones get a new revision, and PDFs deleted
here stay in the backup.`,
		Example: `  bookshelf backup
  bookshelf backup --remote
  bookshelf backup schedule install --at 13:00`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if toRemote {
				if len(args) > 0 {
					return errors.New("--remote takes no destination; set backup_dir in config.toml")
				}
				return runRemoteBackup(cmd, a, force, scheduled)
			}
			if force || scheduled {
				return errors.New("--force and --scheduled only apply to --remote")
			}
			svc, err := a.catalog(cmd.Context())
			if err != nil {
				return err
			}
			var dest string
			if len(args) == 1 {
				if dest, err = config.ExpandHome(args[0]); err != nil {
					return err
				}
			} else {
				path, err := config.DBPath(a.dbFlag)
				if err != nil {
					return err
				}
				dest = filepath.Join(filepath.Dir(path), "backups", "bookshelf-"+time.Now().Format("20060102-150405")+".db")
			}
			if err := svc.Store().Backup(cmd.Context(), dest); err != nil {
				return err
			}
			lipgloss.Fprintln(cmd.OutOrStdout(), okStyle.Render("Backup written to ")+dest)
			return nil
		},
	}
	cmd.Flags().BoolVar(&toRemote, "remote", false, "upload the database and PDFs to Proton Drive")
	cmd.Flags().BoolVar(&force, "force", false, "with --remote, upload even if the catalog is empty or much smaller")
	cmd.Flags().BoolVar(&scheduled, "scheduled", false, "with --remote, retry and notify on failure")
	_ = cmd.Flags().MarkHidden("scheduled")
	cmd.AddCommand(newBackupScheduleCmd(a))
	return cmd
}

// runRemoteBackup runs a remote backup and records its outcome. A scheduled
// run has nobody watching, so it retries and then shows a notification.
func runRemoteBackup(cmd *cobra.Command, a *app, force, scheduled bool) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), backupTimeout)
	defer cancel()

	attempts := 1
	if scheduled {
		attempts = backupAttempts
	}
	var err error
	for i := range attempts {
		if i > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s backup failed, retrying in %s: %v\n", time.Now().Format(time.DateTime), backupRetry, err)
			select {
			case <-ctx.Done():
			case <-time.After(backupRetry):
			}
		}
		if err = remoteBackup(ctx, cmd.OutOrStdout(), a, force); err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil && scheduled {
		// The context may have expired: notify with the command's own.
		if nerr := notify(cmd.Context(), "Bookshelf backup failed", err.Error()); nerr != nil {
			err = errors.Join(err, fmt.Errorf("notification: %w", nerr))
		}
	}
	return err
}

func remoteBackup(ctx context.Context, out io.Writer, a *app, force bool) (err error) {
	dbPath, err := config.DBPath(a.dbFlag)
	if err != nil {
		return err
	}
	statePath := remote.StatePath(dbPath)
	state, err := remote.LoadState(statePath)
	if err != nil {
		return err
	}
	// Opening would create a missing database and back up nothing.
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("no database to back up: %w", err)
	}
	defer func() {
		if err != nil {
			state.LastError, state.LastFailure = err.Error(), time.Now()
			err = errors.Join(err, state.Save(statePath))
		}
	}()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	exe, err := remote.FindCLI(cfg.ProtonDrive)
	if err != nil {
		return err
	}
	svc, err := a.catalog(ctx)
	if err != nil {
		return err
	}
	stats, err := svc.Stats(ctx)
	if err != nil {
		return err
	}
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	job := remote.Job{
		Drive: remote.NewProton(exe), Dir: cfg.BackupDir, Snapshot: svc.Store().Backup,
		Books: stats.Books, Config: filepath.Join(dir, "config.toml"), State: state, Force: force,
	}
	if job.Dir == "" {
		job.Dir = remote.DefaultDir
	}
	for _, f := range []string{cfg.PDFRoot, cfg.Papers()} {
		p, err := config.ExpandHome(f)
		if err != nil {
			return err
		}
		job.Folders = append(job.Folders, p)
	}
	sum, err := job.Run(ctx)
	if err != nil {
		return err
	}
	state = remote.State{LastSuccess: time.Now(), Books: stats.Books}
	if err := state.Save(statePath); err != nil {
		return err
	}
	lipgloss.Fprintf(out, "%s %s to %s: %s, %d uploaded (%.1f MB), %d unchanged\n",
		okStyle.Render("Backed up"), state.LastSuccess.Format(time.DateTime), job.Dir,
		plural(stats.Books, "book"), sum.Uploaded, float64(sum.Bytes)/1e6, sum.Skipped)
	return nil
}

// notify shows a macOS notification. The texts go as arguments, not as
// AppleScript source.
func notify(ctx context.Context, title, message string) error {
	return exec.CommandContext(ctx, "osascript",
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
		"-e", "end run", title, message).Run()
}

func backupManager() (*service.Manager, error) {
	m, err := serviceManager()
	if err != nil {
		return nil, err
	}
	m.Name = service.BackupLabel
	return m, nil
}

func newBackupScheduleCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schedule",
		Short: "Run the remote backup every day (macOS LaunchAgent)",
		Args:  cobra.NoArgs,
	}
	var at string
	install := &cobra.Command{
		Use:   "install",
		Short: "Schedule a daily backup to Proton Drive",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			when, err := time.Parse("15:04", at)
			if err != nil {
				return fmt.Errorf("--at %q is not a time like 13:00", at)
			}
			m, err := backupManager()
			if err != nil {
				return err
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if strings.Contains(exe, "go-build") {
				return errors.New("this is a temporary `go run` binary; run it from an installed bookshelf (make install)")
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			args := []string{exe, "backup", "--remote", "--scheduled"}
			if a.dbFlag != "" {
				db, err := filepath.Abs(a.dbFlag)
				if err != nil {
					return err
				}
				args = append(args, "--db", db)
			}
			log := filepath.Join(home, "Library", "Logs", "bookshelf", "backup.log")
			if err := m.InstallSchedule(cmd.Context(), service.Schedule{Args: args, Hour: when.Hour(), Minute: when.Minute(), LogFile: log}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Daily backup scheduled at %s.\nLog: %s\n", at, log)
			return nil
		},
	}
	install.Flags().StringVar(&at, "at", "13:00", "time of day (HH:MM); a run missed during sleep happens on wake")

	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the daily backup",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := backupManager()
			if err != nil {
				return err
			}
			if err := m.Uninstall(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Daily backup removed.")
			return nil
		},
	}

	status := &cobra.Command{
		Use:   "status",
		Short: "Show the schedule and the last backup",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := backupManager()
			if err != nil {
				return err
			}
			dbPath, err := config.DBPath(a.dbFlag)
			if err != nil {
				return err
			}
			state, err := remote.LoadState(remote.StatePath(dbPath))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if st := m.Status(cmd.Context()); st.Installed && st.Loaded {
				fmt.Fprintln(out, "Daily backup scheduled.")
			} else {
				fmt.Fprintln(out, "Not scheduled. Run: bookshelf backup schedule install")
			}
			if state.LastSuccess.IsZero() {
				fmt.Fprintln(out, "No successful remote backup yet.")
			} else {
				fmt.Fprintf(out, "Last successful backup: %s (%s).\n", state.LastSuccess.Local().Format(time.DateTime), plural(state.Books, "book"))
			}
			if state.LastError != "" {
				fmt.Fprintf(out, "Failed since then, %s: %s\n", state.LastFailure.Local().Format(time.DateTime), state.LastError)
			}
			return nil
		},
	}
	cmd.AddCommand(install, uninstall, status)
	return cmd
}
