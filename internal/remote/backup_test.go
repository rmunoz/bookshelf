package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type fakeDrive struct {
	uploads [][]string
	err     error
	files   []File
	deleted []string
	lose    bool // uploads do not show up in the listing
}

func (f *fakeDrive) Files(context.Context, string) ([]File, error) { return f.files, nil }

func (f *fakeDrive) Delete(_ context.Context, _, name string) error {
	f.deleted = append(f.deleted, name)
	return nil
}

func (f *fakeDrive) EnsureFolder(context.Context, string) error { return nil }

func (f *fakeDrive) Upload(_ context.Context, _ string, local ...string) (Summary, error) {
	var names []string
	for _, l := range local {
		names = append(names, filepath.Base(l))
		if info, err := os.Stat(l); err == nil && !info.IsDir() && !f.lose {
			f.files = append(f.files, File{Name: filepath.Base(l), Size: info.Size()})
		}
	}
	f.uploads = append(f.uploads, names)
	return Summary{Uploaded: len(local)}, f.err
}

func job(t *testing.T, d Drive) Job {
	t.Helper()
	books := filepath.Join(t.TempDir(), "Books")
	if err := os.Mkdir(books, 0o755); err != nil {
		t.Fatal(err)
	}
	return Job{
		Drive: d, Dir: DefaultDir, Books: 10,
		Snapshot: func(_ context.Context, dest string) error { return os.WriteFile(dest, nil, 0o600) },
		Folders:  []string{books, filepath.Join(books, "missing"), ""},
	}
}

func TestRunUploadsDatabaseThenFolders(t *testing.T) {
	d := &fakeDrive{}
	s, err := job(t, d).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.uploads) != 2 || !snapshotName.MatchString(d.uploads[0][0]) || !slices.Equal(d.uploads[1], []string{"Books"}) || s.Uploaded != 2 {
		t.Errorf("uploads = %v (%+v)", d.uploads, s)
	}
}

func TestRunKeepsOnlyTheNewSnapshot(t *testing.T) {
	old := "bookshelf-20260101-120000.db.gz"
	others := []File{{Name: old}, {Name: "bookshelf.db"}, {Name: "notes.txt"}, {Name: "config.toml"}}
	d := &fakeDrive{files: slices.Clone(others)}
	if _, err := job(t, d).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.deleted, []string{old}) {
		t.Errorf("deleted = %v, want only %s", d.deleted, old)
	}

	d = &fakeDrive{files: slices.Clone(others), lose: true}
	if _, err := job(t, d).Run(t.Context()); err == nil || len(d.deleted) != 0 {
		t.Errorf("unverified upload: err = %v, deleted = %v", err, d.deleted)
	}
}

func TestRunStopsOnUploadError(t *testing.T) {
	d := &fakeDrive{err: errors.New("offline")}
	if _, err := job(t, d).Run(t.Context()); err == nil || len(d.uploads) != 1 {
		t.Errorf("err = %v after %d uploads", err, len(d.uploads))
	}
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		books, previous int
		force, ok       bool
	}{
		{books: 100, ok: true},
		{books: 0},
		{books: 0, force: true, ok: true},
		{books: 80, previous: 100, ok: true},
		{books: 70, previous: 100},
		{books: 70, previous: 100, force: true, ok: true},
	} {
		err := Job{Books: c.books, State: State{Books: c.previous}, Force: c.force}.Check()
		if (err == nil) != c.ok {
			t.Errorf("Check(%+v) = %v", c, err)
		}
	}
}

func TestStateRoundTrip(t *testing.T) {
	path := StatePath(filepath.Join(t.TempDir(), "x.db"))
	if s, err := LoadState(path); err != nil || s != (State{}) {
		t.Fatalf("missing state = %+v, %v", s, err)
	}
	if err := (State{Books: 3, LastError: "x"}).Save(path); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadState(path); err != nil || s.Books != 3 || s.LastError != "x" {
		t.Errorf("state = %+v, %v", s, err)
	}
}

func TestProtonUpload(t *testing.T) {
	out := `{"transferredItems":2,"transferredBytes":8,"skippedItems":1,"failedItems":0,"failures":[]}`
	p := &Proton{Run: func(context.Context, ...string) ([]byte, error) { return []byte(out + "\n"), nil }}
	s, err := p.Upload(t.Context(), DefaultDir, "a")
	if err != nil || s != (Summary{Uploaded: 2, Bytes: 8, Skipped: 1}) {
		t.Errorf("summary = %+v, %v", s, err)
	}
	out = `{"failedItems":1,"failures":[{"name":"a"}]}`
	if _, err := p.Upload(t.Context(), DefaultDir, "a"); err == nil {
		t.Error("failed items must be an error")
	}
}

func TestProtonEnsureFolder(t *testing.T) {
	var created []string
	p := &Proton{Run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[1] == "info" {
			return nil, errors.New("not found")
		}
		created = append(created, strings.Join(args[2:], " + "))
		return nil, nil
	}}
	if err := p.EnsureFolder(t.Context(), "/my-files/Backups/Bookshelf/"); err != nil {
		t.Fatal(err)
	}
	want := []string{"/my-files + Backups", "/my-files/Backups + Bookshelf"}
	if !slices.Equal(created, want) {
		t.Errorf("created = %q, want %q", created, want)
	}
	if err := p.EnsureFolder(t.Context(), "/elsewhere/x"); err == nil {
		t.Error("folder outside /my-files must be refused")
	}
}

func TestProtonDelete(t *testing.T) {
	var calls []string
	reply := `[{"uid":"x","ok":true}]`
	p := &Proton{Run: func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args[1]+" "+args[2])
		return []byte(reply), nil
	}}
	if err := p.Delete(t.Context(), DefaultDir, "a.gz"); err != nil {
		t.Fatal(err)
	}
	want := []string{"trash /my-files/Bookshelf/a.gz", "delete /trash/a.gz"}
	if !slices.Equal(calls, want) {
		t.Errorf("calls = %q", calls)
	}
	reply = `[{"uid":"x","ok":false}]`
	if err := p.Delete(t.Context(), DefaultDir, "a.gz"); err == nil {
		t.Error("a failed result must be an error")
	}
}
