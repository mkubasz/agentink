package clikit

import "strings"

// StringSliceFlag collects a repeatable flag, trimmed, without empty values.
type StringSliceFlag []string

// String joins the values with commas.
func (f *StringSliceFlag) String() string { return strings.Join(*f, ",") }

// Set adds v, trimmed, unless it is empty.
func (f *StringSliceFlag) Set(v string) error {
	if s := strings.TrimSpace(v); s != "" {
		*f = append(*f, s)
	}

	return nil
}

// MultiFlag collects a repeatable flag.
type MultiFlag []string

// String joins the values with commas.
func (m *MultiFlag) String() string { return strings.Join(*m, ",") }

// Set adds v.
func (m *MultiFlag) Set(v string) error {
	*m = append(*m, v)

	return nil
}
