package store_test

import (
	"path/filepath"
	"testing"

	"github.com/rmunoz/bookshelf/internal/store"
)

func TestOpenMigratesAndSeedsAreas(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	areas, err := s.ListAreas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(areas) != 6 {
		t.Fatalf("got %d areas, want 6", len(areas))
	}
	if areas[0].CreatedAt.IsZero() {
		t.Fatalf("created_at not parsed: %+v", areas[0])
	}
}
