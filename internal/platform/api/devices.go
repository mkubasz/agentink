package api

import (
	"time"
)

// Device is a reader with WebDAV access to some projects (ADR 0001, ink).
type Device struct {
	Name string `json:"name"`
	// Kind is reader (WebDAV) or client (bearer on the remote listener); empty means reader.
	Kind      string     `json:"kind,omitempty"`
	Profile   string     `json:"profile"`
	Projects  []string   `json:"projects"`
	AddedAt   time.Time  `json:"added_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	// Scope is the user and tenancy profile a client token is bound to (INK-69 H6); a client made
	// before scopes existed is bound to the default scope. Readers have none.
	Scope *DeviceScope `json:"scope,omitempty"`
}

// DeviceScope is the tenancy scope of a client token: the one profile it may open, never another.
type DeviceScope struct {
	User    string `json:"user"`
	Profile string `json:"profile"`
}

// AddDeviceRequest is POST /v1/devices.
type AddDeviceRequest struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"`
	Profile  string   `json:"profile,omitempty"`
	Projects []string `json:"projects"`
	// Scope binds a client token to a user and profile; empty binds it to the default profile.
	Scope *DeviceScope `json:"scope,omitempty"`
}

// AddDeviceResponse carries the token exactly once.
type AddDeviceResponse struct {
	Device Device `json:"device"`
	Token  string `json:"token"`
	WebDAV string `json:"webdav,omitempty"`
}
