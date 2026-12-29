// Package health builds the hub's /healthz dependency checks.
package health

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// New is the health handler: the data dir must be a directory and the index must answer.
func New(dataDir string, duck *duckindex.Index, logger *slog.Logger) *httpapi.HealthHandler {
	return httpapi.NewHealthHandler([]httpapi.DependencyCheck{
		{
			Name: "eventlog",
			Check: func(context.Context) error {
				info, err := os.Stat(dataDir)
				if err != nil {
					return err
				}

				if !info.IsDir() {
					return fmt.Errorf("health: data dir %q is not a directory", dataDir)
				}

				return nil
			},
		},
		{
			Name:  "duckdb",
			Check: duck.Ping,
		},
	}, logger)
}
