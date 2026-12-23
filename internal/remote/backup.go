package remote

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// DefaultDir is the remote folder used when backup_dir is not configured.
const DefaultDir = "/my-files/Bookshelf"

// Drive is the storage a backup goes to.
type Drive interface {
	EnsureFolder(ctx context.Context, dir string) error
	Upload(ctx context.Context, dir string, local ...string) (Summary, error)
	Files(ctx context.Context, dir string) ([]File, error)
	Delete(ctx context.Context, dir, name string) error
}

// snapshotName matches the database snapshots this package uploads, and so
// the only remote files it ever deletes.
var snapshotName = regexp.MustCompile(`^bookshelf-\d{8}-\d{6}\.db\.gz$`)

// State records the outcome of past backups. It lives next to the database.
type State struct {
	LastSuccess time.Time `json:"last_success,omitzero"`
	Books       int       `json:"books,omitempty"` // in the last good backup
	LastError   string    `json:"last_error,omitempty"`
	LastFailure time.Time `json:"last_failure,omitzero"`
}

// StatePath is the state file for the database at dbPath.
func StatePath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "remote-backup.json")
}

// LoadState reads the state; a missing file is the zero State.
func LoadState(path string) (State, error) {
	var s State
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("read %s: %w", path, err)
	}
	return s, nil
}

// Save writes the state.
func (s State) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// Job is one backup.
type Job struct {
	Drive    Drive
	Dir      string // remote folder
	Snapshot func(ctx context.Context, dest string) error
	Books    int      // books in the catalog now
	Config   string   // config file, skipped if missing
	Folders  []string // PDF folders, skipped if missing
	State    State    // of the previous runs
	Force    bool     // upload even if the catalog shrank
}

// Check refuses to replace a good backup with an empty or much smaller
// catalog, which is what a damaged or freshly created database looks like.
func (j Job) Check() error {
	switch {
	case j.Force:
		return nil
	case j.Books == 0:
		return errors.New("the catalog is empty; not overwriting the backup (--force to upload anyway)")
	case j.Books*4 < j.State.Books*3:
		return fmt.Errorf("the catalog shrank from %d to %d books; not overwriting the backup (--force if this is intended)", j.State.Books, j.Books)
	}
	return nil
}

// Run uploads the database first, as it is what cannot be rebuilt, then the
// PDF folders. Each snapshot has a new name and the previous one is deleted
// once the new one is in place: revisions of one file would all count against
// the storage quota.
func (j Job) Run(ctx context.Context) (Summary, error) {
	var total Summary
	if err := j.Check(); err != nil {
		return total, err
	}
	tmp, err := os.MkdirTemp("", "bookshelf-backup-")
	if err != nil {
		return total, err
	}
	defer os.RemoveAll(tmp)

	db := filepath.Join(tmp, "bookshelf.db")
	if err := j.Snapshot(ctx, db); err != nil {
		return total, fmt.Errorf("snapshot database: %w", err)
	}
	snapshot := filepath.Join(tmp, "bookshelf-"+time.Now().Format("20060102-150405")+".db.gz")
	size, err := compress(db, snapshot)
	if err != nil {
		return total, fmt.Errorf("compress snapshot: %w", err)
	}
	if err := j.Drive.EnsureFolder(ctx, j.Dir); err != nil {
		return total, err
	}
	upload := func(local ...string) error {
		s, err := j.Drive.Upload(ctx, j.Dir, local...)
		total.Uploaded += s.Uploaded
		total.Bytes += s.Bytes
		total.Skipped += s.Skipped
		total.Failed += s.Failed
		return err
	}
	files := []string{snapshot}
	if exists(j.Config) {
		files = append(files, j.Config)
	}
	if err := upload(files...); err != nil {
		return total, err
	}
	if err := j.prune(ctx, filepath.Base(snapshot), size); err != nil {
		return total, fmt.Errorf("remove the previous snapshot: %w", err)
	}
	for _, f := range j.Folders {
		if exists(f) {
			if err := upload(f); err != nil {
				return total, err
			}
		}
	}
	return total, nil
}

// prune deletes older snapshots, after checking that the new one arrived.
func (j Job) prune(ctx context.Context, keep string, size int64) error {
	files, err := j.Drive.Files(ctx, j.Dir)
	if err != nil {
		return err
	}
	if !slices.Contains(files, File{Name: keep, Size: size}) {
		return fmt.Errorf("%s is not in %s with its %d bytes; keeping the older ones", keep, j.Dir, size)
	}
	for _, f := range files {
		if f.Name != keep && snapshotName.MatchString(f.Name) {
			if err := j.Drive.Delete(ctx, j.Dir, f.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// compress gzips src into dst and returns the size of dst.
func compress(src, dst string) (size int64, err error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	z := gzip.NewWriter(out)
	if _, err := io.Copy(z, in); err != nil {
		return 0, err
	}
	if err := z.Close(); err != nil {
		return 0, err
	}
	info, err := out.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func exists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}
