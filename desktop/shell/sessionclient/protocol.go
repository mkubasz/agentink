package sessionclient

import (
	"encoding/json"
)

// The client side of session/v1/message (contracts/session/v1/message.schema.json). The hub's
// own types are unexported on purpose: the wire contract is the schema, not a shared struct.
const (
	// Subprotocol is the WebSocket subprotocol of the channel.
	Subprotocol = "agentink.v1"

	protocolVersion = 1

	typeHello   = "hello"
	typeWelcome = "welcome"
	typeCommand = "command"
	typeAck     = "ack"
	typeEvent   = "event"
	typePing    = "ping"
	typePong    = "pong"
	typeBye     = "bye"
)

// Replay modes of the welcome frame.
const (
	ReplayNone       = "none"
	ReplayFromCursor = "from_cursor"
	ReplayRefetch    = "refetch"
)

// Bye codes of the contract.
const (
	ByeRevoked       = "revoked"
	ByeUnauthorized  = "unauthorized"
	ByeSlowConsumer  = "slow_consumer"
	ByeShutdown      = "shutdown"
	ByeProtocolError = "protocol_error"
	ByeTooLarge      = "too_large"
)

// Ack statuses.
const (
	StatusAccepted = "accepted"
	StatusRejected = "rejected"
	StatusConflict = "conflict"
)

// Event is one ordered event of the profile's channel. ID is its ULID and the replay cursor.
type Event struct {
	ID   string
	Name string
	Data json.RawMessage
}

// Command is what the device asks the hub to do. ID may be empty (one is made); a retry of the
// same intent should reuse it. ExpectedVersion, when set, makes a stale command a conflict.
type Command struct {
	ID              string
	Name            string
	ExpectedVersion *uint64
	Payload         any
}

// AckError is the reason of a rejected or conflicting command.
type AckError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Ack is the hub's answer to one command.
type Ack struct {
	ID      string    `json:"id"`
	Status  string    `json:"status"`
	Version *uint64   `json:"version,omitempty"`
	Error   *AckError `json:"error,omitempty"`
}

// inbound is any hub frame; only the fields of its type are set.
type inbound struct {
	Type   string          `json:"type"`
	Replay string          `json:"replay"`
	Head   string          `json:"head"`
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Data   json.RawMessage `json:"data"`
	Seq    uint64          `json:"seq"`
	Code   string          `json:"code"`
	Reason string          `json:"reason"`
	Status string          `json:"status"`

	Version *uint64   `json:"version"`
	Error   *AckError `json:"error"`
}

func (f inbound) ack() Ack {
	return Ack{ID: f.ID, Status: f.Status, Version: f.Version, Error: f.Error}
}

func marshal(v any) ([]byte, error) { return json.Marshal(v) } //nolint:wrapcheck // callers wrap

type helloFrame struct {
	Type    string      `json:"type"`
	Version int         `json:"version"`
	Client  helloClient `json:"client"`
	Profile string      `json:"profile"`
	Cursor  string      `json:"cursor,omitempty"`
}

type helloClient struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	DeviceID string `json:"device_id"`
}

type commandFrame struct {
	Type            string          `json:"type"`
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	ExpectedVersion *uint64         `json:"expected_version,omitempty"`
	Payload         json.RawMessage `json:"payload"`
}

type seqFrame struct {
	Type string `json:"type"`
	Seq  uint64 `json:"seq"`
}
