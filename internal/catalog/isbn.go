package catalog

import (
	"fmt"
	"strings"
)

// NormalizeISBN strips separators and upper-cases a trailing X.
func NormalizeISBN(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= '0' && r <= '9') || r == 'X' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ValidISBN10 reports whether s (normalized) is a valid ISBN-10.
func ValidISBN10(s string) bool {
	if len(s) != 10 {
		return false
	}
	sum := 0
	for i, r := range s {
		var d int
		switch {
		case r >= '0' && r <= '9':
			d = int(r - '0')
		case r == 'X' && i == 9:
			d = 10
		default:
			return false
		}
		sum += (10 - i) * d
	}
	return sum%11 == 0
}

// ValidISBN13 reports whether s (normalized) is a valid ISBN-13.
func ValidISBN13(s string) bool {
	if len(s) != 13 {
		return false
	}
	sum := 0
	for i, r := range s {
		if r < '0' || r > '9' {
			return false
		}
		d := int(r - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return sum%10 == 0
}

// ISBN10To13 converts a valid ISBN-10 to its ISBN-13 form.
func ISBN10To13(s string) string {
	core := "978" + s[:9]
	sum := 0
	for i, r := range core {
		d := int(r - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return fmt.Sprintf("%s%d", core, (10-sum%10)%10)
}

// ParseISBN normalizes and validates an ISBN of either length and returns
// its ISBN-13 and (when available) ISBN-10 forms.
func ParseISBN(s string) (isbn13, isbn10 string, err error) {
	n := NormalizeISBN(s)
	switch {
	case ValidISBN13(n):
		return n, "", nil
	case ValidISBN10(n):
		return ISBN10To13(n), n, nil
	default:
		return "", "", fmt.Errorf("invalid ISBN %q", s)
	}
}
