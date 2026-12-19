package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/rmunoz/bookshelf/internal/config"
	"github.com/rmunoz/bookshelf/internal/httpapi"
	"github.com/rmunoz/bookshelf/web"
)

func newServeCmd(a *app) *cobra.Command {
	var (
		addr     string
		open     bool
		noCovers bool
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Browse the library in a web browser (read-only)",
		Long: `Serve a read-only web UI and JSON API over the catalog: the library by area
and topic, book pages with their table of contents and related books, and
graphs of how books connect through topics and relations.

Covers are downloaded once from Open Library (covers.openlibrary.org) by ISBN
and cached on disk (your user cache directory, bookshelf/covers); pass
--no-covers to keep the UI fully offline.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			svc, err := a.catalog(ctx)
			if err != nil {
				return err
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			pdfRoot := cfg.PDFRoot
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				return err
			}
			url := "http://" + ln.Addr().String()
			var coverDir string
			if !noCovers {
				if base, err := os.UserCacheDir(); err == nil {
					coverDir = filepath.Join(base, "bookshelf", "covers")
				}
			}
			srv := &http.Server{
				Handler: httpapi.Handler(svc, httpapi.Options{
					Static: web.Static(), Covers: !noCovers, CoverDir: coverDir, PDFRoot: pdfRoot, Version: Version,
					Logger: slog.New(slog.NewTextHandler(os.Stderr, nil)),
				}),
				ReadHeaderTimeout: 5 * time.Second,
			}
			fmt.Fprintf(a.out, "Serving the library at %s (Ctrl+C to stop)\n", url)
			if open {
				openBrowser(url)
			}

			errc := make(chan error, 1)
			go func() { errc <- srv.Serve(ln) }()
			select {
			case err := <-errc:
				return err
			case <-ctx.Done():
				shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
					return err
				}
				return nil
			}
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:7878", "address to listen on")
	cmd.Flags().BoolVar(&open, "open", false, "open the UI in the default browser")
	cmd.Flags().BoolVar(&noCovers, "no-covers", false, "do not download cover images from Open Library")
	return cmd
}

func openBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", url)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}
