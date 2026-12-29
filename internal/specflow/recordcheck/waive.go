package recordcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/platform/textclip"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

var errConfirmed = errors.New("recordcheck: the row is confirmed: there is nothing to waive")

// maxCell is how much of a cell of the gate table goes into a question.
const maxCell = 1000

// Waive asks the owner to let the spec go on without the row's result. While a
// question about it waits or its answer holds, that one is the answer.
func (h *Handler) Waive(ctx context.Context, project, specID, row string, cmd WaiveCommand) (api.CheckWaiver, error) {
	why, err := words(cmd.Why)
	if err != nil {
		return api.CheckWaiver{}, fmt.Errorf("%w: %w", errBadReason, err)
	}

	h.asking.Lock()
	defer h.asking.Unlock()

	at, err := h.open(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.CheckWaiver{}, err
	}

	about, err := h.checks.WaiverCase(ctx, at, row)

	switch {
	case err != nil:
		return api.CheckWaiver{}, err //nolint:wrapcheck // the domain's own error
	case about.Row.State == api.CheckConfirmed:
		return api.CheckWaiver{}, fmt.Errorf("%w: %s", errConfirmed, row)
	case about.Standing != nil:
		return *about.Standing, nil
	}

	question, err := json.Marshal(waiverQuestion(at, about, why, cmd))
	if err != nil {
		return api.CheckWaiver{}, fmt.Errorf("recordcheck: marshal question: %w", err)
	}

	asked, err := h.inbox.Handle(ctx, api.AskRequest{Project: project, Question: question})
	if err != nil {
		return api.CheckWaiver{}, err //nolint:wrapcheck // the inbox's own error
	}

	e, err := waiverAsked(project, about.CheckWaiverAsked(at, asked.QuestionID, why), h.now())
	if err != nil {
		return api.CheckWaiver{}, err
	}

	if err := h.bus.Publish(ctx, e); err != nil {
		return api.CheckWaiver{}, err //nolint:wrapcheck // the bus's own error
	}

	return api.CheckWaiver{Row: row, QuestionID: asked.QuestionID, State: api.WaiverWaiting, Why: why}, nil
}

type (
	question struct {
		Kind      string          `json:"kind"`
		Title     string          `json:"title"`
		Body      string          `json:"body"`
		SpecID    string          `json:"spec_id"`
		MissionID string          `json:"mission_id,omitempty"`
		Agent     json.RawMessage `json:"agent,omitempty"`
		Options   []option        `json:"options"`
	}

	option struct {
		Key         string `json:"key"`
		Label       string `json:"label"`
		Recommended bool   `json:"recommended,omitempty"`
	}
)

// waiverQuestion is written by the hub, in the owner's language: an agent adds
// its reason to it and chooses none of the other words.
func waiverQuestion(at domain.SpecCheckout, about domain.WaiverCase, why string, cmd WaiveCommand) question {
	id, row := at.Spec.Summary.ID, about.Row

	q := question{
		Kind: "decision", SpecID: id, MissionID: cmd.MissionID, Agent: cmd.Agent,
		Title: fmt.Sprintf("%s: przepuścić %s bez wyniku?", id, row.ID),
		Options: []option{
			{Key: domain.WaiverKeep, Label: "Nie, ma zostać sprawdzone", Recommended: true},
			{Key: domain.WaiverGive, Label: "Tak, przepuść bez wyniku"},
		},
	}

	var b strings.Builder

	promise, until := cell(row.Behaviour), "Zgoda dotyczy tylko tego wiersza. Kończy się, gdy zmieni się jego treść albo pojawi się nowszy wynik."

	switch row.ID {
	case specguard.RowPlan:
		q.Title = id + ": iść dalej bez przyjętego planu?"
		promise = "Specyfikacja ma przyjęty plan z wierszami do sprawdzenia."
		until = "Zgoda dotyczy całej specyfikacji: hub nie zapyta już o plan ani o wyniki, także przy QA i Done."
	case specguard.RowGate:
		q.Title = id + ": przepuścić bez weryfikacji projektu?"
		promise = "Weryfikacja projektu przechodzi: " + cell(row.Command)
		until = fmt.Sprintf("Zgoda dotyczy tylko kodu, jaki jest teraz (%.8s). Po następnej zmianie w kodzie trzeba to sprawdzić albo zapytać jeszcze raz.", at.Tree.ID)
	}

	fmt.Fprintf(&b, "**Co miało być sprawdzone:** %s\n", promise)

	if row.Where != "" && row.ID != specguard.RowGate {
		fmt.Fprintf(&b, "\n**Jak i gdzie:** %s · %s\n", cell(row.Command), cell(row.Where))
	}

	fmt.Fprintf(&b, "\n**Stan:** %s\n", stateInPolish(about))

	if files := changedInPolish(row); files != "" {
		fmt.Fprintf(&b, "\n**Zmienione od tamtej pory:** %s\n", files)
	}

	fmt.Fprintf(&b, "\n**Słowa agenta** (hub ich nie sprawdził):\n\n> %s\n\n%s\n", why, until)

	q.Body = b.String()

	return q
}

func cell(s string) string { return textclip.Head(plaintext.Line(s), maxCell) }

func stateInPolish(about domain.WaiverCase) string {
	names := map[string]string{
		api.CheckNotRun: "nie sprawdzone", api.CheckConfirmed: "przeszło", api.CheckFailed: "nie przeszło",
	}

	switch {
	case about.Row.ID == specguard.RowPlan:
		return "plan nie jest przyjęty albo ma luki"
	case about.Dropped:
		return "wiersz był w przyjętym planie, a teraz nie ma go w tabeli"
	case about.Row.State == api.CheckStale:
		return fmt.Sprintf("wynik jest nieaktualny, kod się zmienił (ostatnio: %s, %s)",
			names[about.Row.Last], about.Row.At.Local().Format("2006-01-02 15:04"))
	default:
		return names[about.Row.State]
	}
}

func changedInPolish(row api.CheckRow) string {
	switch {
	case row.ChangedUnknown:
		return "nie wiadomo, tamtego kodu już nie ma"
	case row.ChangedMore > 0:
		return fmt.Sprintf("%s i jeszcze %d", cell(strings.Join(row.ChangedFiles, ", ")), row.ChangedMore)
	default:
		return cell(strings.Join(row.ChangedFiles, ", "))
	}
}

// HandleWaive handles POST /v1/projects/{slug}/specs/{id}/checks/{row}/waiver.
func (h *Handler) HandleWaive(w http.ResponseWriter, r *http.Request) {
	var cmd WaiveCommand
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	out, err := h.Waive(r.Context(), r.PathValue("slug"), r.PathValue("id"), r.PathValue("row"), cmd)
	answer(w, out, err)
}
