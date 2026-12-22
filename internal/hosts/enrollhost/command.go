// Package enrollhost is the slice behind `agentink-cli host add`, `allow`, `revoke` and
// `join`: who may call the hub from another machine, and for which projects
// (ADR 0022). It also checks every call of a machine that has joined.
package enrollhost

import "time"

// Add asks for a one-use code for a machine.
type Add struct {
	Name     string
	SSH      string
	Projects []string
}

// Code is the answer to Add; Secret is shown once.
type Code struct {
	Secret    string
	ExpiresAt time.Time
}

// Join exchanges a code for a token.
type Join struct {
	Code      string
	InstallID string
	Version   string
}

// Ticket is the answer to Join; Token leaves the hub once.
type Ticket struct {
	Host     string
	Token    string
	Projects []string
}

const (
	codeBytes    = 16 // 128 bits
	tokenBytes   = 32
	maxTries     = 5 // wrong codes before every open one is dead
	maxVersion   = 64
	stopDeadline = 10 * time.Second
)
