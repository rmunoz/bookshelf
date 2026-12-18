// Package tui implements the interactive library browser.
package tui

import (
	"context"
	"errors"

	"github.com/rmunoz/bookshelf/internal/catalog"
)

// Run starts the library browser.
func Run(ctx context.Context, svc *catalog.Service) error {
	return errors.New("the library browser is not implemented yet; see `bookshelf --help`")
}
