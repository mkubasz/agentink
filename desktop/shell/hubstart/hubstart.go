// Package hubstart is the single owner of the hub's readiness announcement (INK-64, ADR 0062): the
// hub writes it on stdout once its shell socket accepts connections, and a shell parses it to learn
// where to proxy. Two forms are accepted: the JSON line {"event":"ready","shell_socket":"<abs path>"}
// and the legacy text line "shell api at unix://<abs path>" (kept for one release).
package hubstart

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

const legacyPrefix = "shell api at unix://"

type ready struct {
	Event       string `json:"event"`
	ShellSocket string `json:"shell_socket"`
}

// ReadyLine is the JSON readiness line for the given shell socket, without a trailing newline.
func ReadyLine(shellSocket string) string {
	b, err := json.Marshal(ready{Event: "ready", ShellSocket: shellSocket})
	if err != nil { // a struct of two strings cannot fail to marshal
		return ""
	}

	return string(b)
}

// LegacyLine is the text form older shells parse.
func LegacyLine(shellSocket string) string { return legacyPrefix + shellSocket }

// Parse returns the shell socket announced by line, or ok=false for any other line, including
// announcements whose path is empty, relative or contains control characters.
func Parse(line string) (socket string, ok bool) {
	if strings.HasPrefix(line, "{") {
		var r ready
		if json.Unmarshal([]byte(line), &r) != nil || r.Event != "ready" {
			return "", false
		}

		socket = r.ShellSocket
	} else if path, found := strings.CutPrefix(line, legacyPrefix); found {
		socket = path
	}

	if socket == "" || !filepath.IsAbs(socket) || strings.ContainsAny(socket, "\x00\r\n") {
		return "", false
	}

	return socket, true
}
