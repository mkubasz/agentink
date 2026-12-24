package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersimprove "github.com/mkubasz/agentink/internal/orders/improve"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	stewarddomain "github.com/mkubasz/agentink/internal/steward/domain"
)

const (
	// eventImproveChanged tells the panel to read an improvement run again.
	eventImproveChanged = "improve_changed"

	improveCallTimeout = 5 * time.Minute
	improveEffort      = "medium"
	// Not every call wants JSON: a golden test is answered as its prompt says.
	improveClosing = "Answer now."
)

func (a *App) initImprove(withModels bool) error {
	runs, err := ordersdomain.OpenImproveStore(filepath.Join(a.cfg.DataDir, "improve.json"), nil)
	if err != nil {
		return err
	}

	models := improveCompleter{workDir: a.cfg.DataDir}

	var completer ordersdomain.Completer
	if withModels {
		completer = models
	}

	a.improveHandler = ordersimprove.New(ordersimprove.Options{
		Runs: runs, Orders: a.ordersStore, Sources: improveSources{a}, Completer: completer,
		Models: func() []api.ImproveModel { return improveModels(models.missing) }, CallTimeout: improveCallTimeout,
		OnChanged: a.notifyImprove, Logger: a.logger,
	})

	return nil
}

func (a *App) notifyImprove(run api.ImproveRun) {
	if a.sse == nil {
		return
	}

	now := time.Now().UTC()
	a.sse.Publish(api.EventStreamMessage{
		ID: eventlog.NewID(now), Type: eventImproveChanged, Project: run.Project, Subject: "improve/" + run.ID, At: now,
	})
}

// improveSources reads for the Orders what the spec flow and the log hold.
type improveSources struct{ a *App }

func (s improveSources) Spec(ctx context.Context, project, specID, folder string) (ordersdomain.Target, error) {
	proj, err := s.a.registry.Get(project)
	if err != nil {
		return ordersdomain.Target{}, fmt.Errorf("%w: project %q", ordersdomain.ErrNotFound, project)
	}

	spec, err := s.a.checks.ReadText(ctx, proj, folder, specID)

	switch {
	case errors.Is(err, specdomain.ErrNotFound):
		return ordersdomain.Target{}, fmt.Errorf("%w: %w", ordersdomain.ErrNotFound, err)
	case errors.Is(err, specdomain.ErrNotACheckout):
		return ordersdomain.Target{}, fmt.Errorf("%w: %w", ordersdomain.ErrValidation, err)
	case err != nil:
		return ordersdomain.Target{}, err
	case spec.Over:
		return ordersdomain.Target{}, fmt.Errorf("%w: %s is closed, a run improves open specs", ordersdomain.ErrConflict, specID)
	}

	return ordersdomain.Target{
		Title: specID + " " + strings.TrimLeft(strings.TrimPrefix(spec.Title, specID), " —-:"), Folder: spec.Folder, File: spec.File,
		Text: spec.Text, Extra: spec.Extra, Hash: specguard.TextHash(spec.Text),
	}, nil
}

func (s improveSources) Cases(_ context.Context, project string) (*ordersdomain.CaseBook, error) {
	if _, err := s.a.registry.Get(project); err != nil {
		return nil, fmt.Errorf("%w: project %q", ordersdomain.ErrNotFound, project)
	}

	book := ordersdomain.NewCaseBook()
	if _, err := eventlog.Read(s.a.store.LogPath(project), book.Apply); err != nil {
		return nil, err
	}

	return book, nil
}

// improveCompanies are the programs that may write or judge: they run without
// tools. Each one's text goes to one company.
var improveCompanies = []struct{ provider, company, prefix string }{
	{ordersdomain.ProviderClaude, "Anthropic", ""},
	{ordersdomain.ProviderPi, "Google", "gemini-"},
}

// improveModels are the models of the built-in catalog that may write or judge.
// Missing says why a program is not there.
func improveModels(missing func(cfg stewarddomain.ProviderConfig) string) []api.ImproveModel {
	var out []api.ImproveModel

	for _, c := range improveCompanies {
		cfg, ok := builtInProvider(c.provider)
		if !ok {
			continue
		}

		hint := ""
		if missing != nil {
			hint = missing(cfg)
		}

		for _, m := range cfg.Models {
			if strings.HasPrefix(m, c.prefix) {
				out = append(out, api.ImproveModel{Provider: cfg.ID, Model: m, Company: c.company, Available: hint == "", Hint: hint})
			}
		}
	}

	return out
}

func builtInProvider(id string) (stewarddomain.ProviderConfig, bool) {
	all := stewarddomain.DefaultProviders()

	i := slices.IndexFunc(all, func(c stewarddomain.ProviderConfig) bool { return c.ID == id })
	if i < 0 {
		return stewarddomain.ProviderConfig{}, false
	}

	return all[i], true
}

// improveCompleter calls the built-in programs as they are in the catalog, never
// as they are in the Steward's settings: those can be changed over the socket, and
// would send the text to another company.
type improveCompleter struct{ workDir string }

func (c improveCompleter) provider(cfg stewarddomain.ProviderConfig) (stewarddomain.AIProvider, error) {
	return stewarddomain.BuildProvider(cfg, stewarddomain.ProviderFactoryOptions{WorkDir: c.workDir, Timeout: improveCallTimeout})
}

// missing says why the program cannot be called, or nothing.
func (c improveCompleter) missing(cfg stewarddomain.ProviderConfig) string {
	p, err := c.provider(cfg)
	if err != nil {
		return err.Error()
	}

	if got := p.TestConnection(context.Background(), "", false); !got.OK {
		return got.Message
	}

	return ""
}

func (c improveCompleter) Complete(
	ctx context.Context, providerID, model, systemPrompt, userPrompt string,
) (output, usedProvider, usedModel string, err error) {
	cfg, ok := builtInProvider(providerID)
	if !ok {
		return "", "", "", fmt.Errorf("%w: %q", ordersdomain.ErrProviderConfig, providerID)
	}

	p, err := c.provider(cfg)
	if err != nil {
		return "", "", "", err
	}

	var b strings.Builder

	err = p.StreamChat(ctx, stewarddomain.ChatRequest{
		Model: model, Effort: improveEffort, SystemPrompt: systemPrompt, Closing: improveClosing,
		Messages: []api.StewardMessage{{Role: "user", Content: userPrompt}},
	}, func(chunk api.StewardStreamChunk) error {
		if chunk.Type == "text_delta" {
			b.WriteString(chunk.Text)
		}

		return nil
	})

	return b.String(), cfg.ID, model, err
}
