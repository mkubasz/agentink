package domain_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_HostEvents(t *testing.T) {
	t.Parallel()

	const host = "vps-1"

	eventgolden.Check(t, "events/hosts/v1/host-joined", "host-joined", domain.Joined{ //nolint:gosec // fixture hash, not a credential
		Name: host, InstallID: "A7K2M4N6P8Q3R5S7T9V2W4X6Y8", TokenHash: "9f86d081884c7d65", Version: "7198e95",
	})
	eventgolden.Check(t, "events/hosts/v1/host-revoked", "host-revoked", domain.Revoked{Name: host})
	eventgolden.Check(t, "events/hosts/v1/host-address-set", "host-address-set", domain.AddressSet{Name: host, SSH: "owner@vps-1"})
	eventgolden.Check(t, "events/hosts/v1/host-projects-set", "host-projects-set", domain.ProjectsSet{Name: host, Projects: []string{"shop", "agentink"}})
}
