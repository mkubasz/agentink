// Package outbox is the small generic outbox of ADR 0053: a side effect is
// decided and written down as an intent event before it runs, an attempt is
// written before the effect starts, and a completion is written after it. The
// intent's key is the ID of the event that caused it, so a second delivery of
// that event records nothing and runs nothing.
//
// The three events live in the project's event log like any other. After a
// restart and a replay, Recover finds the intents without a completion: one
// whose effect never started is run once; one that was attempted is never
// repeated (typing into a pane cannot be made idempotent), and its outcome is
// settled as unknown for the owner to decide.
package outbox
