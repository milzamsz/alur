// Package page holds the cursor that list endpoints use to go from one page to the next.
//
// An offset breaks on a list that changes: an item added while someone pages through shifts every
// later page, so an item is shown twice or never. A cursor remembers the last item seen and asks for what
// comes after it, so new items do not disturb a walk that has begun.
//
// To a client a cursor is an opaque string. It carries the kind of list it belongs to, so a cursor from one
// endpoint cannot be taken to another, and a version, so the format can change.
package page

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	version = "v1"
	sep     = "\x1f"
)

// ErrCursor is what Decode returns for anything that is not a cursor of the expected kind.
var ErrCursor = errors.New("not a valid cursor")

// Encode makes a cursor for a list of the given kind from the key of the last item shown.
func Encode(kind string, key ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(version + sep + kind + sep + strings.Join(key, sep)))
}

// Decode returns the n key parts of a cursor of this kind, or ErrCursor.
func Decode(cursor, kind string, n int) ([]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, ErrCursor
	}
	parts := strings.Split(string(raw), sep)
	if len(parts) != 2+n || parts[0] != version || parts[1] != kind {
		return nil, ErrCursor
	}
	for _, p := range parts[2:] {
		if p == "" {
			return nil, ErrCursor
		}
	}
	return parts[2:], nil
}

// Window cuts a fetched list to a page. Fetch one more than the page holds: if that extra row came back
// there is a next page, and the last row actually shown is where the cursor points.
func Window[T any](rows []T, limit int) (shown []T, more bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

// Limit reads a page size from a query value: the default when it is missing or not a positive number, and
// never more than max.
func Limit(raw string, def, max int) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return min(n, max)
}

const timeLayout = "2006-01-02T15:04:05.999999999Z07:00"

// EncodeTimeID makes the cursor of a list ordered by time and then id, newest first.
func EncodeTimeID(kind string, at time.Time, id uuid.UUID) string {
	return Encode(kind, at.UTC().Format(timeLayout), id.String())
}

// DecodeTimeID reads such a cursor.
func DecodeTimeID(cursor, kind string) (time.Time, uuid.UUID, error) {
	parts, err := Decode(cursor, kind, 2)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	at, err := time.Parse(timeLayout, parts[0])
	if err != nil {
		return time.Time{}, uuid.Nil, ErrCursor
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return time.Time{}, uuid.Nil, ErrCursor
	}
	return at, id, nil
}
