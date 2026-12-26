package eventlog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func TestEnvelope_V1IsByteCompatible(t *testing.T) {
	t.Parallel()

	e := sample(eventlog.NewID(time.Now()), time.Now())
	old, _ := e.MarshalJSON()

	e.SchemaVersion = 1
	v1, _ := e.MarshalJSON()

	if !bytes.Equal(old, v1) || bytes.Contains(v1, []byte("schema_version")) {
		t.Fatalf("v1 line differs: %s vs %s", old, v1)
	}

	e.SchemaVersion = 2
	v2, _ := e.MarshalJSON()

	var back eventlog.Envelope
	if err := json.Unmarshal(v2, &back); err != nil || back.SchemaVersion != 2 || back.Version() != 2 {
		t.Fatalf("v2 round trip = %+v, %v", back, err)
	}

	var plain eventlog.Envelope
	if err := json.Unmarshal(old, &plain); err != nil || plain.Version() != 1 {
		t.Fatalf("unversioned = %+v, %v", plain, err)
	}
}

func rename(field string) eventlog.Upcaster {
	return func(e eventlog.Envelope) (eventlog.Envelope, error) {
		e.Data = json.RawMessage(`{"` + field + `":true}`)

		return e, nil
	}
}

func TestUpcasters_ChainFromUnversioned(t *testing.T) {
	t.Parallel()

	var u eventlog.Upcasters

	for v, f := range []string{"b", "c"} {
		if err := u.Register("QuestionAsked", v+1, rename(f)); err != nil {
			t.Fatal(err)
		}
	}

	if got := u.Current("QuestionAsked"); got != 3 {
		t.Fatalf("Current = %d", got)
	}

	e := sample(eventlog.NewID(time.Now()), time.Now())
	e.Type = "QuestionAsked"

	out, err := u.Upcast(e) // unversioned == v1
	if err != nil || out.SchemaVersion != 3 || string(out.Data) != `{"c":true}` {
		t.Fatalf("Upcast = %+v, %v", out, err)
	}

	other := e
	other.Type = "SpecChanged"

	same, err := u.Upcast(other)
	if err != nil || same.SchemaVersion != 0 {
		t.Fatalf("untouched type changed: %+v, %v", same, err)
	}

	if err := u.Register("QuestionAsked", 1, rename("x")); err == nil {
		t.Fatal("duplicate register accepted")
	}
}

func TestUpcasters_FutureVersionIsTypedError(t *testing.T) {
	t.Parallel()

	var u eventlog.Upcasters

	e := sample(eventlog.NewID(time.Now()), time.Now())
	e.SchemaVersion = 2

	_, err := u.Upcast(e)

	var ve *eventlog.VersionError
	if !errors.Is(err, eventlog.ErrUnknownVersion) || !errors.As(err, &ve) || ve.Version != 2 || ve.Known != 1 {
		t.Fatalf("err = %v", err)
	}
}
