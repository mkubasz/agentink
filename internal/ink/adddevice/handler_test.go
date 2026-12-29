package adddevice_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/ink/adddevice"
	"github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// applyBus folds what the slice publishes into the projection, as the hub's bus does.
type applyBus struct {
	ds     *domain.Devices
	events []eventlog.Envelope
}

func (b *applyBus) Publish(_ context.Context, e eventlog.Envelope) error {
	b.events = append(b.events, e)

	return b.ds.Apply(e)
}

func TestHandle_ClientDeviceNeedsNoProjectAndIsBearerOnly(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	bus := &applyBus{ds: ds}
	h := adddevice.New(bus, ds, nil, nil)

	res, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "ipad", Kind: domain.KindClient})
	if err != nil {
		t.Fatal(err)
	}

	if res.Device.Kind != domain.KindClient || res.Token == "" {
		t.Fatalf("response = %+v", res)
	}

	if d, ok := ds.AuthenticateBearer(res.Token); !ok || d.Name != "ipad" {
		t.Fatalf("bearer = %+v %v", d, ok)
	}

	// The log keeps the hash, never the token.
	for _, e := range bus.events {
		if strings.Contains(string(e.Data), res.Token) {
			t.Fatalf("token in the event: %s", e.Data)
		}

		if !strings.Contains(string(e.Data), domain.HashToken(res.Token)) {
			t.Fatalf("hash missing from the event: %s", e.Data)
		}
	}
}

func TestHandle_ReaderStaysTheDefault(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	h := adddevice.New(&applyBus{ds: ds}, ds, nil, nil)

	if _, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "manta"}); !errors.Is(err, domain.ErrNoProject) {
		t.Fatalf("reader without a project: %v", err)
	}

	res, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "manta", Projects: []string{"shop"}})
	if err != nil || res.Device.Kind != domain.KindReader {
		t.Fatalf("reader: %+v %v", res, err)
	}
}

func TestHandle_UnknownKindIsRefused(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	h := adddevice.New(&applyBus{ds: ds}, ds, nil, nil)

	if _, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "x", Kind: "root", Projects: []string{"p"}}); !errors.Is(err, domain.ErrBadKind) {
		t.Fatalf("err = %v", err)
	}
}

// INK-69 H6: a client is bound to a profile that exists, and the scope reaches the event and the projection.
func TestHandle_ClientScopeNeedsAnExistingProfile(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	bus := &applyBus{ds: ds}
	h := adddevice.New(bus, ds, nil, nil)
	h.RequireProfile(func(user, profile string) bool { return user == "owner" && profile == "work" })

	res, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "ipad", Kind: domain.KindClient, Scope: &api.DeviceScope{Profile: "work"}})
	if err != nil || res.Device.Scope == nil || *res.Device.Scope != (api.DeviceScope{User: "owner", Profile: "work"}) {
		t.Fatalf("Handle = %+v, %v", res.Device.Scope, err)
	}

	if !strings.Contains(string(bus.events[0].Data), `"scope":{"user":"owner","profile":"work"}`) {
		t.Errorf("the event does not record the scope: %s", bus.events[0].Data)
	}

	if _, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "tab", Kind: domain.KindClient, Scope: &api.DeviceScope{Profile: "ghost"}}); !errors.Is(err, domain.ErrNoSuchProfile) {
		t.Errorf("a ghost profile = %v", err)
	}

	if _, err := h.Handle(t.Context(), api.AddDeviceRequest{Name: "tab", Kind: domain.KindClient, Scope: &api.DeviceScope{Profile: "../x"}}); !errors.Is(err, domain.ErrBadScope) {
		t.Errorf("a traversing profile = %v", err)
	}
}
