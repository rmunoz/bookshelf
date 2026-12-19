// Package dbtype adapts standard library types to database/sql.
package dbtype

import (
	"database/sql/driver"
	"fmt"
	"uuid"
)

// UUID is a uuid.UUID stored as its canonical text form.
type UUID struct{ uuid.UUID }

// NewV7 returns a new time-ordered UUID.
func NewV7() UUID { return UUID{uuid.NewV7()} }

// Parse parses a canonical UUID string.
func Parse(s string) (UUID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return UUID{}, err
	}
	return UUID{u}, nil
}

// MustParse is like Parse but panics on error. Meant for constants and tests.
func MustParse(s string) UUID { return UUID{uuid.MustParse(s)} }

// IsZero reports whether u is the nil UUID.
func (u UUID) IsZero() bool { return u.UUID == uuid.Nil() }

// Value implements driver.Valuer.
func (u UUID) Value() (driver.Value, error) { return u.String(), nil }

// Scan implements sql.Scanner.
func (u *UUID) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("dbtype.UUID: cannot scan %T", src)
	}
	p, err := uuid.Parse(s)
	if err != nil {
		return fmt.Errorf("dbtype.UUID: %w", err)
	}
	u.UUID = p
	return nil
}

// NullUUID is a UUID that may be NULL.
type NullUUID struct {
	UUID  UUID
	Valid bool
}

// Some returns a valid NullUUID holding u.
func Some(u UUID) NullUUID { return NullUUID{UUID: u, Valid: true} }

// Value implements driver.Valuer.
func (n NullUUID) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.UUID.Value()
}

// Scan implements sql.Scanner.
func (n *NullUUID) Scan(src any) error {
	if src == nil {
		*n = NullUUID{}
		return nil
	}
	n.Valid = true
	return n.UUID.Scan(src)
}
