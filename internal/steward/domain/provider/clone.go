package provider

import (
	"maps"
	"time"
)

// CloneProvider deep-copies cfg's slices, map and timestamp so a copy can be
// mutated without touching the vault's stored entry (shared by vault and cli).
func CloneProvider(in Config) Config {
	out := in
	if len(in.ExtraArgs) > 0 {
		out.ExtraArgs = append([]string(nil), in.ExtraArgs...)
	}

	if len(in.Models) > 0 {
		out.Models = append([]string(nil), in.Models...)
	}

	if len(in.Env) > 0 {
		out.Env = make(map[string]string, len(in.Env))
		maps.Copy(out.Env, in.Env)
	}

	out.UpdatedAt = CloneTime(in.UpdatedAt)

	return out
}

// CloneTime copies a nullable timestamp.
func CloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}

	c := *t

	return &c
}
