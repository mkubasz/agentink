package domain_test

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const testProject = "shop"

func addedKind(t *testing.T, name, kind, hash string) eventlog.Envelope {
	t.Helper()

	a := domain.Added{Name: name, Kind: kind, TokenHash: hash}
	if kind != domain.KindClient {
		a.Projects = []string{testProject}
	}

	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}

	data, _ := json.Marshal(a)
	at := time.Now()

	return eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventDeviceAdded, At: at, Project: domain.HubProject, Subject: "device/" + name, Rev: 1, Data: data}
}

func revoked(name string) eventlog.Envelope {
	data, _ := json.Marshal(map[string]string{"name": name})
	at := time.Now()

	return eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventDeviceRevoked, At: at, Project: domain.HubProject, Subject: "device/" + name, Rev: 1, Data: data}
}

func TestAdded_Validate_Kind(t *testing.T) {
	t.Parallel()

	client := domain.Added{Name: "ipad", Kind: domain.KindClient}
	if err := client.Validate(); err != nil || client.Profile == "" {
		t.Fatalf("client needs no project: %+v %v", client, err)
	}

	reader := domain.Added{Name: "manta", Projects: []string{testProject}}
	if err := reader.Validate(); err != nil || reader.Kind != domain.KindReader {
		t.Fatalf("empty kind is a reader: %+v %v", reader, err)
	}

	bad := domain.Added{Name: "x", Kind: "admin", Projects: []string{testProject}}
	if err := bad.Validate(); !errors.Is(err, domain.ErrBadKind) {
		t.Fatalf("err = %v", err)
	}
}

func TestDevices_OldEventWithoutKindIsAReader(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	token, hash, _ := domain.NewToken()

	data := []byte(`{"name":"manta","profile":"supernote-manta","token_hash":"` + hash + `","projects":["shop"]}`)
	at := time.Now()

	if err := ds.Apply(eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventDeviceAdded, At: at, Data: data}); err != nil {
		t.Fatal(err)
	}

	if d, ok := ds.Get("manta"); !ok || d.Kind != domain.KindReader {
		t.Fatalf("device = %+v", d)
	}

	if _, ok := ds.Authenticate("manta", token); !ok {
		t.Fatal("reader no longer logs in to WebDAV")
	}

	if _, ok := ds.AuthenticateBearer(token); ok {
		t.Fatal("a reader token opened the remote API")
	}
}

func TestDevices_ClientTokenIsBearerOnly(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	token, hash, _ := domain.NewToken()

	if err := ds.Apply(addedKind(t, "ipad", domain.KindClient, hash)); err != nil {
		t.Fatal(err)
	}

	d, ok := ds.AuthenticateBearer(token)
	if !ok || d.Name != "ipad" || d.Kind != domain.KindClient {
		t.Fatalf("bearer: %+v %v", d, ok)
	}

	if _, ok := ds.Authenticate("ipad", token); ok {
		t.Fatal("a client token opened WebDAV")
	}

	for _, bad := range []string{"", "wrong", token + "x", hash} {
		if _, ok := ds.AuthenticateBearer(bad); ok {
			t.Fatalf("token %q accepted", bad)
		}
	}

	if ds.ActiveClients() != 1 {
		t.Fatalf("active clients = %d", ds.ActiveClients())
	}

	if err := ds.Apply(revoked("ipad")); err != nil {
		t.Fatal(err)
	}

	if _, ok := ds.AuthenticateBearer(token); ok {
		t.Fatal("revoked client token accepted")
	}

	if ds.ActiveClients() != 0 {
		t.Fatalf("active clients after revoke = %d", ds.ActiveClients())
	}
}

func TestDevices_OnRevokedFiresOnceAfterTheStateChanged(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	token, hash, _ := domain.NewToken()

	if err := ds.Apply(addedKind(t, "ipad", domain.KindClient, hash)); err != nil {
		t.Fatal(err)
	}

	var (
		mu    sync.Mutex
		names []string
		stale bool
	)

	cancel := ds.OnRevoked(func(name string) {
		// The hook may call back into the projection: it must not hold its lock.
		_, ok := ds.AuthenticateBearer(token)

		mu.Lock()

		names = append(names, name)
		stale = stale || ok

		mu.Unlock()
	})

	if err := ds.Apply(revoked("ipad")); err != nil {
		t.Fatal(err)
	}

	if err := ds.Apply(revoked("ipad")); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(names) != 1 || names[0] != "ipad" || stale {
		t.Fatalf("hook calls = %v, token still valid inside hook = %v", names, stale)
	}

	cancel()
	cancel() // idempotent
}

func TestDevices_OnRevokedCancelStopsCalls(t *testing.T) {
	t.Parallel()

	ds := domain.NewDevices()
	_, hash, _ := domain.NewToken()

	if err := ds.Apply(addedKind(t, "ipad", domain.KindClient, hash)); err != nil {
		t.Fatal(err)
	}

	called := false
	cancel := ds.OnRevoked(func(string) { called = true })
	cancel()

	if err := ds.Apply(revoked("ipad")); err != nil {
		t.Fatal(err)
	}

	if called {
		t.Fatal("cancelled hook was called")
	}
}
