package domain

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// ErrBadSetID says a string is not a set id.
var ErrBadSetID = errors.New("backups: not a set id")

// SetID names one backup set: a UTC time and three random bytes, so ids sort by time and two sets
// made in the same second differ.
type SetID string

const setIDTime = "20060102T150405Z"

var setIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{6}$`)

// NewSetID builds the id of a set made at t.
func NewSetID(t time.Time, suffix [3]byte) SetID {
	return SetID(t.UTC().Format(setIDTime) + "-" + hex.EncodeToString(suffix[:]))
}

// ParseSetID checks s and returns it as a SetID.
func ParseSetID(s string) (SetID, error) {
	if !setIDPattern.MatchString(s) {
		return "", fmt.Errorf("%w: %q", ErrBadSetID, s)
	}

	return SetID(s), nil
}

// Time is the time encoded in the id.
func (id SetID) Time() time.Time {
	t, err := time.Parse(setIDTime, string(id)[:len(setIDTime)])
	if err != nil {
		return time.Time{}
	}

	return t
}

// String is the id as text.
func (id SetID) String() string { return string(id) }
