// Package hostd is the side of the host link that runs on a registered machine
// (ADR 0022): what the machine knows about itself, and later its daemon.
package hostd

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// Identity is who this machine is to its hub. It holds the token, so only the
// account that runs the daemon reads it.
type Identity struct {
	InstallID string `json:"install_id"` // made once, stays through a new registration
	Host      string `json:"host,omitempty"`
	Hub       string `json:"hub,omitempty"`
	Token     string `json:"token,omitempty"`
}

func identityPath(dataDir string) string { return filepath.Join(dataDir, "host", "identity.json") }

// LoadIdentity reads the identity; on a machine that never joined it is empty.
func LoadIdentity(dataDir string) (Identity, error) {
	var id Identity

	raw, err := os.ReadFile(identityPath(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return id, nil
	}

	if err != nil {
		return id, fmt.Errorf("hostd: identity: %w", err)
	}

	if err := json.Unmarshal(raw, &id); err != nil {
		return id, fmt.Errorf("hostd: identity %s: %w", identityPath(dataDir), err)
	}

	return id, nil
}

func (id Identity) save(dataDir string) error {
	raw, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return fmt.Errorf("hostd: identity: %w", err)
	}

	if err := atomicfile.Write(identityPath(dataDir), append(raw, '\n')); err != nil {
		return fmt.Errorf("hostd: identity: %w", err)
	}

	return nil
}

// changeIdentity is the only way to write the identity. A join may run beside the
// daemon, so each change starts from what is on the disk, under a lock.
func changeIdentity(dataDir string, change func(*Identity)) (Identity, error) {
	lock, err := lockFile(filepath.Join(dataDir, "host", "identity.lock"), syscall.LOCK_EX)
	if err != nil {
		return Identity{}, err
	}
	defer lock.Close() //nolint:errcheck // only a lock

	id, err := LoadIdentity(dataDir)
	if err != nil {
		return Identity{}, err
	}

	before := id
	if change(&id); id == before {
		return id, nil
	}

	return id, id.save(dataDir)
}

// lockFile takes a lock that the system lets go when the process ends, however it
// ends. The file itself stays.
func lockFile(path string, how int) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("hostd: lock: %w", err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // in the daemon's own data directory
	if err != nil {
		return nil, fmt.Errorf("hostd: lock: %w", err)
	}

	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		_ = f.Close()

		return nil, fmt.Errorf("hostd: lock: %w", err)
	}

	return f, nil
}

// Join exchanges a one-use code for this machine's token and stores it. hub is an
// address on this machine, the near end of the tunnel.
func Join(ctx context.Context, dataDir, hub, code, version string) (Identity, error) {
	hub, err := config.LoopbackAddr(hub)
	if err != nil {
		return Identity{}, err
	}

	// Stored before the call: when the answer is lost, the next try with a new
	// code has to come from the same installation.
	id, err := changeIdentity(dataDir, func(id *Identity) {
		if id.InstallID == "" {
			id.InstallID = rand.Text()
		}
	})
	if err != nil {
		return Identity{}, err
	}

	conn, err := grpcapi.Dial(hub)
	if err != nil {
		return Identity{}, err
	}
	defer conn.Close() //nolint:errcheck // one call, already answered

	reply, err := hostpb.NewHostLinkClient(conn).Join(ctx, &hostpb.JoinRequest{Code: code, InstallId: id.InstallID, Version: version})
	if status.Code(err) == codes.Unavailable {
		return Identity{}, fmt.Errorf("hostd: no hub answers at %s: is the tunnel up, and does agentink-service run with --host-listen?", hub)
	}

	if err != nil {
		return Identity{}, fmt.Errorf("hostd: join: %s", status.Convert(err).Message())
	}

	return changeIdentity(dataDir, func(id *Identity) {
		id.Host, id.Hub, id.Token = reply.GetHost(), hub, reply.GetToken()
	})
}
