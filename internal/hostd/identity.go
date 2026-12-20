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

// Join exchanges a one-use code for this machine's token and stores it. hub is an
// address on this machine, the near end of the tunnel.
func Join(ctx context.Context, dataDir, hub, code, version string) (Identity, error) {
	hub, err := config.LoopbackAddr(hub)
	if err != nil {
		return Identity{}, err
	}

	id, err := LoadIdentity(dataDir)
	if err != nil {
		return Identity{}, err
	}

	// Stored before the call: when the answer is lost, the next try with a new
	// code has to come from the same installation.
	if id.InstallID == "" {
		id.InstallID = rand.Text()
		if err := id.save(dataDir); err != nil {
			return Identity{}, err
		}
	}

	conn, err := grpcapi.Dial(hub)
	if err != nil {
		return Identity{}, err
	}
	defer conn.Close() //nolint:errcheck // one call, already answered

	reply, err := hostpb.NewHostLinkClient(conn).Join(ctx, &hostpb.JoinRequest{Code: code, InstallId: id.InstallID, Version: version})
	if status.Code(err) == codes.Unavailable {
		return Identity{}, fmt.Errorf("hostd: no hub answers at %s: is the tunnel up, and does inkd run with --host-listen?", hub)
	}

	if err != nil {
		return Identity{}, fmt.Errorf("hostd: join: %s", status.Convert(err).Message())
	}

	id.Host, id.Hub, id.Token = reply.GetHost(), hub, reply.GetToken()

	return id, id.save(dataDir)
}
