package domain

import (
	"errors"
	"fmt"
	"regexp"
)

// ErrBadScope says a scope names no valid instance or profile.
var ErrBadScope = errors.New("backups: invalid scope")

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Scope says what a restore (or a read of a set) covers: the whole instance, or one profile of one
// user (INK-52 Q8 = A). A profile scope never reaches another profile's objects.
type Scope struct {
	user    string
	profile string
}

// WholeInstance is the scope of the instance part and every profile part.
func WholeInstance() Scope { return Scope{} }

// ProfileScope is the scope of one profile; both names must be slugs.
func ProfileScope(user, profile string) (Scope, error) {
	if !slugPattern.MatchString(user) || !slugPattern.MatchString(profile) {
		return Scope{}, fmt.Errorf("%w: %q/%q", ErrBadScope, user, profile)
	}

	return Scope{user: user, profile: profile}, nil
}

// IsInstance reports whether s is the whole instance.
func (s Scope) IsInstance() bool { return s.user == "" }

// User and Profile name the profile of a profile scope; both are empty for the whole instance.
func (s Scope) User() string { return s.user }

// Profile is the profile slug, empty for the whole instance.
func (s Scope) Profile() string { return s.profile }

// String is "instance" or "user/profile", the form the events and the API use.
func (s Scope) String() string {
	if s.IsInstance() {
		return "instance"
	}

	return s.user + "/" + s.profile
}

// ParseScope reads the text form of String.
func ParseScope(text string) (Scope, error) {
	if text == "instance" {
		return WholeInstance(), nil
	}

	for i := range len(text) {
		if text[i] == '/' {
			return ProfileScope(text[:i], text[i+1:])
		}
	}

	return Scope{}, fmt.Errorf("%w: %q", ErrBadScope, text)
}

// profilePrefix is the logical path prefix of a profile's part.
func profilePrefix(user, profile string) string {
	return "users/" + user + "/profiles/" + profile + "/"
}

// Covers reports whether the logical path belongs to the scope. The whole instance covers every
// path; a profile scope covers only paths under its own prefix, so the match is on whole path
// elements (profile "a" does not cover "a-b").
func (s Scope) Covers(path string) bool {
	if s.IsInstance() {
		return true
	}

	prefix := profilePrefix(s.user, s.profile)

	return len(path) > len(prefix) && path[:len(prefix)] == prefix
}
