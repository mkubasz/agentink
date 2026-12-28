// Package session is the hub side of the WebSocket session channel (INK-68, ADR 0067):
// `GET /v1/session` upgrades an authenticated client device to a JSON channel on which
// commands are ordered by one activation per profile, events fan out to every device of
// the profile, and a reconnecting device resumes from its cursor.
package session

import (
	"encoding/json"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activation"
)

// Subprotocol is the WebSocket subprotocol of the channel.
const Subprotocol = "agentink.v1"

// Contract is the name of the message schema (contracts/session/v1/message.schema.json).
const Contract = "session/v1/message"

// Message types.
const (
	typeHello   = "hello"
	typeWelcome = "welcome"
	typeCommand = "command"
	typeAck     = "ack"
	typeEvent   = "event"
	typePing    = "ping"
	typePong    = "pong"
	typeBye     = "bye"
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

// protocolVersion is the only version of the channel.
const protocolVersion = 1

// envelope peeks at the type of any inbound frame.
type envelope struct {
	Type string `json:"type"`
}

type helloFrame struct {
	Version int `json:"version"`
	Client  struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		DeviceID string `json:"device_id"`
	} `json:"client"`
	Profile string `json:"profile"`
	Cursor  string `json:"cursor"`
}

type commandFrame struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	ExpectedVersion *uint64         `json:"expected_version"`
	Payload         json.RawMessage `json:"payload"`
}

type pingFrame struct {
	Seq uint64 `json:"seq"`
}

type welcomeOut struct {
	Type      string `json:"type"`
	Version   int    `json:"version"`
	SessionID string `json:"session_id"`
	Profile   string `json:"profile"`
	Replay    string `json:"replay"`
	Head      string `json:"head,omitempty"`
}

type ackOut struct {
	Type    string    `json:"type"`
	ID      string    `json:"id"`
	Status  string    `json:"status"`
	Version *uint64   `json:"version,omitempty"`
	Error   *errorOut `json:"error,omitempty"`
}

type errorOut struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type eventOut struct {
	Type string          `json:"type"`
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

type pingOut struct {
	Type string `json:"type"`
	Seq  uint64 `json:"seq"`
}

type byeOut struct {
	Type   string `json:"type"`
	Code   string `json:"code"`
	Reason string `json:"reason,omitempty"`
}

func marshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil { // every frame type here is made of strings and numbers
		panic("session: marshal frame: " + err.Error())
	}

	return b
}

func ackFrame(a activation.Ack) []byte {
	out := ackOut{Type: typeAck, ID: a.ID, Status: string(a.Status)}
	v := a.Version
	out.Version = &v

	if a.Error != nil {
		out.Error = &errorOut{Code: a.Error.Code, Message: a.Error.Message}
	}

	return marshal(out)
}

func rejectedAck(id, code, message string) []byte {
	return marshal(ackOut{Type: typeAck, ID: id, Status: string(activation.StatusRejected), Error: &errorOut{Code: code, Message: message}})
}

func eventFrame(e activation.Event) []byte {
	data := e.Data
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}

	return marshal(eventOut{Type: typeEvent, ID: e.ID, Name: e.Name, Data: data})
}

func byeFrame(code, reason string) []byte {
	return marshal(byeOut{Type: typeBye, Code: code, Reason: reason})
}

// Defaults of [Config].
const (
	defaultMaxFrame      = 64 << 10
	hardLimitFactor      = 4
	defaultPingInterval  = 15 * time.Second
	defaultHelloTimeout  = 10 * time.Second
	defaultWriteTimeout  = 10 * time.Second
	defaultOutboundQueue = 64
	defaultReplayWindow  = 10000
	heartbeatMisses      = 3
	revokeGrace          = 250 * time.Millisecond
)
