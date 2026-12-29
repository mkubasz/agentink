package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersimprove "github.com/mkubasz/agentink/internal/orders/improve"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/editspec"
	stewardfactory "github.com/mkubasz/agentink/internal/steward/domain/factory"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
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
	runs, err := ordersdomain.OpenImproveStore(a.profilePaths.Improve(), nil)
	if err != nil {
		return err
	}

	models := improveCompleter{workDir: a.cfg.DataDir}

	var completer ordersdomain.Completer
	if withModels {
		completer = models
	}

	a.improveHandler = ordersimprove.New(ordersimprove.Options{
		Runs:        runs,
		Orders:      a.ordersStore,
		Sources:     improveSources{a},
		Bus:         a.bus,
		Completer:   completer,
		Models:      func() []api.ImproveModel { return improveModels(models.missing) },
		CallTimeout: improveCallTimeout,
		OnChanged:   a.notifyImprove,
		OnOrderMade: func(id string) { a.notifyOrdersUpdated("", id) },
		Logger:      a.logger,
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

	if run.Version != "" { // it wrote the Order
		a.notifyOrdersUpdated("", run.OrderID)
	}
}

// improveSources reads for the Orders what the spec flow and the log hold.
type improveSources struct{ a *App }

func (s improveSources) Spec(ctx context.Context, project, specID, folder string) (ordersdomain.Target, error) {
	proj, err := s.a.registry.Get(project)
	if err != nil {
		return ordersdomain.Target{}, fmt.Errorf("%w: project %q", ordersdomain.ErrNotFound, project)
	}

	spec, err := s.a.specflowModule.Checks().ReadText(ctx, proj, folder, specID)

	switch {
	case err != nil:
		return ordersdomain.Target{}, specErr(err)
	case spec.Over:
		return ordersdomain.Target{}, fmt.Errorf("%w: %s is closed, a run improves open specs", ordersdomain.ErrConflict, specID)
	}

	return ordersdomain.Target{
		Title: specID + " " + strings.TrimLeft(strings.TrimPrefix(spec.Title, specID), " —-:"), Folder: spec.Folder, File: spec.File,
		Text: spec.Text, Extra: spec.Extra, ExtraFile: spec.ExtraFile, Hash: specguard.TextHash(spec.Text),
	}, nil
}

func (s improveSources) Folders(ctx context.Context, project, specID string) ([]api.ImproveFolder, error) {
	proj, err := s.a.registry.Get(project)
	if err != nil {
		return nil, fmt.Errorf("%w: project %q", ordersdomain.ErrNotFound, project)
	}

	copies, err := s.a.specflowModule.Checks().Copies(ctx, proj, specID)
	if err != nil {
		return nil, specErr(err)
	}

	out := make([]api.ImproveFolder, len(copies))
	for i, c := range copies {
		out[i] = api.ImproveFolder{Folder: c.Folder, Branch: c.Branch, Step: c.Step, Status: c.Status, Newest: c.Newest, Building: c.Building}
	}

	return out, nil
}

// specErr is an error of the spec flow as the Orders know it.
func specErr(err error) error {
	switch {
	case errors.Is(err, specdomain.ErrConflict):
		return ordersdomain.ErrTextChanged
	case errors.Is(err, specdomain.ErrNotFound):
		return fmt.Errorf("%w: %w", ordersdomain.ErrNotFound, err)
	case errors.Is(err, specdomain.ErrNotACheckout):
		return fmt.Errorf("%w: %w", ordersdomain.ErrValidation, err)
	case errors.Is(err, editspec.ErrOver), errors.Is(err, specguard.ErrNotOnce), errors.Is(err, specguard.ErrProtected):
		return fmt.Errorf("%w: %w", ordersdomain.ErrConflict, err)
	default:
		return err
	}
}

func (s improveSources) ChangeSpec(ctx context.Context, run api.ImproveRun, p api.ImproveProposal) (ordersdomain.Target, error) {
	text, err := s.a.specflowModule.EditSpec().Handle(ctx, run.Project, editspec.Command{
		SpecID: run.SpecID, Folder: run.Folder, Hash: run.Hash, Old: p.OldText, New: p.NewText,
		Note: fmt.Sprintf("accepted change %d of an improvement run: %s", p.N, p.Why),
	})
	if err != nil && text == "" {
		return ordersdomain.Target{}, specErr(err)
	}

	if err != nil {
		s.a.logger.Error("a spec was changed but not shown on the board", "spec", run.SpecID, "err", err)
	}

	return ordersdomain.Target{Text: text, Hash: specguard.TextHash(text)}, nil
}

func (s improveSources) Cases(_ context.Context, project string) (*ordersdomain.CaseBook, error) {
	if _, err := s.a.registry.Get(project); err != nil {
		return nil, fmt.Errorf("%w: project %q", ordersdomain.ErrNotFound, project)
	}

	book := ordersdomain.NewCaseBook()
	if err := s.a.store.ReplayProject(project, book.Apply); err != nil {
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
func improveModels(missing func(cfg stewardprovider.Config) string) []api.ImproveModel {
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

func builtInProvider(id string) (stewardprovider.Config, bool) {
	all := stewardvault.DefaultProviders()

	i := slices.IndexFunc(all, func(c stewardprovider.Config) bool { return c.ID == id })
	if i < 0 {
		return stewardprovider.Config{}, false
	}

	return all[i], true
}

// improveCompleter calls the built-in programs as they are in the catalog, never
// as they are in the Steward's settings: those can be changed over the socket, and
// would send the text to another company.
type improveCompleter struct{ workDir string }

func (c improveCompleter) provider(cfg stewardprovider.Config) (stewardprovider.AIProvider, error) {
	return stewardfactory.BuildProvider(cfg, stewardprovider.FactoryOptions{
		WorkDir: c.workDir, Timeout: improveCallTimeout, PromptOnStdin: true,
	})
}

// missing says why the program cannot be called, or nothing.
func (c improveCompleter) missing(cfg stewardprovider.Config) string {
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

	if providerID == ordersdomain.ProviderClaude {
		// Without these Claude Code adds the owner's own CLAUDE.md to every judgement.
		cfg.Env = map[string]string{"CLAUDE_CODE_SAFE_MODE": "1", "CLAUDE_CODE_DISABLE_CLAUDE_MDS": "1"}
	}

	p, err := c.provider(cfg)
	if err != nil {
		return "", "", "", err
	}

	var b strings.Builder

	err = p.StreamChat(ctx, stewardprovider.ChatRequest{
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
