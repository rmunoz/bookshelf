package catalog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// PDFTextExtractor returns the text of each page of a PDF (index 0 is page 1).
type PDFTextExtractor func(ctx context.Context, path string) ([]string, error)

// SetPDFExtractor replaces the default extractor (pdftotext); used by tests.
func (s *Service) SetPDFExtractor(f PDFTextExtractor) { s.extract = f }

// ErrNoPDFToText means poppler's pdftotext is not installed.
var ErrNoPDFToText = errors.New("pdftotext not found: install poppler (brew install poppler)")

// pdftotextPath finds pdftotext, also in the usual Homebrew locations: the
// background service does not inherit the shell's PATH.
func pdftotextPath() (string, error) {
	if p, err := exec.LookPath("pdftotext"); err == nil {
		return p, nil
	}
	for _, p := range []string{"/opt/homebrew/bin/pdftotext", "/usr/local/bin/pdftotext"} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoPDFToText
}

// maxExtract bounds the extraction of one PDF.
const maxExtract = 10 * time.Minute

// PDFText extracts the text of every page with pdftotext.
func PDFText(ctx context.Context, path string) ([]string, error) {
	bin, err := pdftotextPath()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, maxExtract)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-q", "-enc", "UTF-8", path, "-")
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("pdftotext: %s", msg)
		}
		return nil, fmt.Errorf("pdftotext: %w", err)
	}
	return splitPages(out.String()), nil
}

// splitPages cuts pdftotext output at form feeds (one per page end) and
// normalizes each page.
func splitPages(s string) []string {
	parts := strings.Split(s, "\f")
	if n := len(parts); n > 0 && strings.TrimSpace(parts[n-1]) == "" {
		parts = parts[:n-1]
	}
	for i, p := range parts {
		parts[i] = normalizePage(p)
	}
	return parts
}

var (
	ligatures = strings.NewReplacer("ﬁ", "fi", "ﬂ", "fl", "ﬀ", "ff", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st", "\u00ad", "")
	// A word broken across lines with a hyphen: "informa-\ntion".
	hyphenBreak = regexp.MustCompile(`(\p{L})-\n(\p{Ll})`)
)

func normalizePage(p string) string {
	p = ligatures.Replace(p)
	p = hyphenBreak.ReplaceAllString(p, "$1$2")
	return strings.TrimSpace(p)
}
