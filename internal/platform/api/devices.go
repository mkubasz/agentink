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
}

// AddDeviceRequest is POST /v1/devices.
type AddDeviceRequest struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"`
	Profile  string   `json:"profile,omitempty"`
	Projects []string `json:"projects"`
}

// AddDeviceResponse carries the token exactly once.
type AddDeviceResponse struct {
	Device Device `json:"device"`
	Token  string `json:"token"`
	WebDAV string `json:"webdav,omitempty"`
}
