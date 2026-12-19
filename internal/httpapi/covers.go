package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const (
	defaultCoverURL = "https://covers.openlibrary.org/b/isbn"
	maxCoverBytes   = 5 << 20
	// missTTL is how long "Open Library has no cover" is remembered, so books
	// without one are not requested on every page load.
	missTTL = 7 * 24 * time.Hour
)

var isbnRe = regexp.MustCompile(`^(\d{13}|\d{9}[\dX])$`)

// coverCache serves cover images from a directory on disk, fetching each one
// from Open Library by ISBN the first time it is needed.
type coverCache struct {
	dir    string
	base   string
	client *http.Client

	mu    sync.Mutex
	locks map[string]*sync.Mutex // one in-flight fetch per cover
}

func newCoverCache(dir, base string) *coverCache {
	if base == "" {
		base = defaultCoverURL
	}
	return &coverCache{
		dir: dir, base: base, locks: map[string]*sync.Mutex{},
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *coverCache) lock(key string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.locks[key]
	if m == nil {
		m = &sync.Mutex{}
		c.locks[key] = m
	}
	return m
}

var errNoCover = errors.New("no cover")

// get returns the path of the cached cover, downloading it if needed.
func (c *coverCache) get(isbn, size string) (string, error) {
	key := isbn + "-" + size
	img := filepath.Join(c.dir, key+".jpg")
	miss := filepath.Join(c.dir, key+".none")

	m := c.lock(key)
	m.Lock()
	defer m.Unlock()

	if _, err := os.Stat(img); err == nil {
		return img, nil
	}
	if st, err := os.Stat(miss); err == nil {
		if time.Since(st.ModTime()) < missTTL {
			return "", errNoCover
		}
		os.Remove(miss)
	}

	resp, err := c.client.Get(fmt.Sprintf("%s/%s-%s.jpg?default=false", c.base, isbn, size))
	if err != nil {
		return "", err // not cached: the network may just be down
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return "", c.remember(miss)
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("open library: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxCoverBytes || http.DetectContentType(data) != "image/jpeg" {
		return "", c.remember(miss)
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(c.dir, key+".*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return "", werr
	}
	return img, os.Rename(tmp.Name(), img)
}

// remember records a missing cover and returns errNoCover.
func (c *coverCache) remember(miss string) error {
	if err := os.MkdirAll(c.dir, 0o755); err == nil {
		os.WriteFile(miss, nil, 0o644)
	}
	return errNoCover
}

func (h *handler) cover(w http.ResponseWriter, r *http.Request) {
	if h.covers == nil {
		h.fail(w, r, http.StatusNotFound, errors.New("covers are disabled"))
		return
	}
	isbn := r.PathValue("isbn")
	size := r.URL.Query().Get("size")
	if size == "" {
		size = "M"
	}
	if !isbnRe.MatchString(isbn) || (size != "M" && size != "L") {
		h.fail(w, r, http.StatusBadRequest, errors.New("invalid isbn or size"))
		return
	}
	path, err := h.covers.get(isbn, size)
	switch {
	case errors.Is(err, errNoCover):
		h.fail(w, r, http.StatusNotFound, err)
		return
	case err != nil:
		h.opts.Logger.Warn("cover unavailable", "isbn", isbn, "err", err)
		h.fail(w, r, http.StatusBadGateway, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, path)
}
