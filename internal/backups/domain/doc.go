// Package domain is the pure core of the backups context (INK-52, ADR 0050, ADR 0051): set
// identifiers, the settings and their validation, the manifest and its verification, retention
// planning, the run and restore deciders, and the ports the adapters implement. It does no
// file, network or process I/O of its own; the ports carry it.
package domain
