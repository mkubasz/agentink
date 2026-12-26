package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/inbox/askquestion"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/inbox/withdrawquestion"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// Why a machine's question, or its withdrawal, is not taken.
const (
	notItsQuestion = "the question is not of this machine"
	notItsMission  = "the mission is not of this machine"
	notGranted     = "the machine may not see this project: agentink-cli host allow"
)

var errNoAnswer = errors.New("app: the question has no confirmed answer")

// hostAnswers puts the answers of a machine's questions on its link (ADR 0022):
// the answer travels as data, and the machine's daemon wakes its agent.
type hostAnswers struct{ a *App }

func (h hostAnswers) SendAnswers(ctx context.Context, host string, x deliveranswer.HostAnswers) error {
	out := &hostpb.Answers{MissionId: x.MissionID, RoundId: x.RoundID, BatchId: x.BatchID}

	for _, id := range x.QuestionIDs {
		q, ok := h.a.questions.Get(id)
		if !ok || len(q.Answer) == 0 {
			return fmt.Errorf("%w: %s", errNoAnswer, id)
		}

		out.Answers = append(out.Answers, &hostpb.Answer{QuestionId: id, AnswerJson: q.Answer})
	}

	_, err := h.a.hostLink.Enqueue(ctx, host, &hostpb.Command{Body: &hostpb.Command_Answers{Answers: out}})

	return err //nolint:wrapcheck // the link names the machine
}

// resendHostAnswers puts on the link again the answers of machines' questions that
// were confirmed but neither delivered nor failed and wait in no command on the
// link: the hub may have stopped before they went. One command per round, as the worker sends it; the machine wakes its
// agent only for an answer it has not delivered yet (ADR 0022).
func (a *App) resendHostAnswers(ctx context.Context) {
	type key struct{ host, mission, round, batch string }

	rounds, onLink := map[key][]string{}, map[string]map[string]bool{}

	var order []key

	for _, q := range a.questions.HostAwaiting() {
		if _, ok := onLink[q.Host]; !ok {
			onLink[q.Host] = a.answersOnLink(q.Host)
		}

		if onLink[q.Host][q.QuestionID] {
			continue // its command waits for the machine: the machine settles it
		}

		var ans struct {
			RoundID string `json:"round_id"`
			BatchID string `json:"batch_id"`
		}

		_ = json.Unmarshal(q.Answer, &ans)

		k := key{q.Host, q.MissionID, cmp.Or(ans.RoundID, q.RoundID), ans.BatchID}
		if _, ok := rounds[k]; !ok {
			order = append(order, k)
		}

		rounds[k] = append(rounds[k], q.QuestionID)
	}

	for _, k := range order {
		x := deliveranswer.HostAnswers{MissionID: k.mission, RoundID: k.round, BatchID: k.batch, QuestionIDs: rounds[k]}
		if err := (hostAnswers{a}).SendAnswers(ctx, k.host, x); err != nil {
			for _, id := range x.QuestionIDs {
				q, _ := a.questions.Get(id)
				a.deliver.SettleHost(ctx, q.Project, id, k.batch, err.Error(), false)
			}
		}
	}
}

// answersOnLink is the questions whose answers wait on a machine's link in a
// command that has not ended yet.
func (a *App) answersOnLink(host string) map[string]bool {
	ids := map[string]bool{}

	for _, c := range a.hostLink.Waiting(host) {
		for _, ans := range c.GetAnswers().GetAnswers() {
			ids[ans.GetQuestionId()] = true
		}
	}

	return ids
}

// settleHostAnswers hears how the machine's wake went: each answer of the command
// is delivered, or it stays with its question with the machine's reason.
func (a *App) settleHostAnswers(ctx context.Context, c *hostpb.Answers, out hostlink.Outcome) {
	for _, ans := range c.GetAnswers() {
		q, ok := a.questions.Get(ans.GetQuestionId())
		if !ok {
			continue
		}

		a.deliver.SettleHost(ctx, q.Project, q.QuestionID, c.GetBatchId(), out.Reason, out.State == hostlink.Done)
	}
}

// takeHostQuestion writes down a question that an agent asked on the machine,
// under the number the machine gave it. A pane it names is the machine's, so the
// hub keeps none: the answer goes back to the machine.
func (a *App) takeHostQuestion(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	var q map[string]json.RawMessage
	if err := json.Unmarshal(it.Payload, &q); err != nil {
		return refusedItem("not a question")
	}

	var id, mission string

	_ = json.Unmarshal(q["question_id"], &id)
	_ = json.Unmarshal(q["mission_id"], &mission)

	delete(q, "question_id")
	delete(q, "agent")

	if had, ok := a.questions.Get(id); ok {
		if had.Host != host {
			return refusedItem(notItsQuestion)
		}

		return hostlink.Outcome{State: hostlink.Duplicate}, nil
	}

	if mission != it.MissionID {
		return refusedItem("the question names another mission than its item")
	}

	if !a.hosts.Granted(host, it.Project) {
		return refusedItem(notGranted)
	}

	// A mission's question is of this machine's mission, in the item's project (ADR
	// 0022). One of no mission, from a session opened by hand, is of the item's
	// project, which the link has checked is granted to the machine: its answer
	// wakes nobody, and `agentink-cli answer` on the machine takes it.
	if m, ok := a.missions.Get(mission); mission != "" && (!ok || m.Host != host || m.Project != it.Project) {
		return refusedItem(notItsMission)
	}

	raw, err := json.Marshal(q)
	if err != nil {
		return refusedItem("not a question")
	}

	_, err = a.inboxModule.Ask().HandleHost(ctx, askquestion.HostAsk{ID: id, Host: host, Project: it.Project, Question: raw})

	switch {
	case err == nil:
		return hostlink.Outcome{State: hostlink.Accepted}, nil
	case errors.Is(err, askquestion.ErrBadID), errors.Is(err, contracts.ErrInvalid), errors.Is(err, contracts.ErrSpecPath),
		errors.Is(err, askquestion.ErrNoProject):
		return refusedItem(err.Error())
	default:
		return hostlink.Outcome{}, err
	}
}

// takeHostWithdraw takes back a question that the machine's agent asked.
func (a *App) takeHostWithdraw(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	var w struct {
		QuestionID string `json:"question_id"`
		Reason     string `json:"reason"`
	}

	if err := json.Unmarshal(it.Payload, &w); err != nil {
		return refusedItem("not a withdrawal")
	}

	q, ok := a.questions.Get(w.QuestionID)
	if !ok {
		// The machine lost the question before the hub got it: nothing to take back.
		return hostlink.Outcome{State: hostlink.Duplicate}, nil
	}

	if q.Host != host || q.Project != it.Project {
		return refusedItem(notItsQuestion)
	}

	if q.Status == inboxdomain.StatusWithdrawn {
		return hostlink.Outcome{State: hostlink.Duplicate}, nil
	}

	_, err := a.inboxModule.Withdraw().Handle(ctx, w.QuestionID, api.WithdrawQuestionRequest{Reason: w.Reason, Actor: "agent on " + host})

	switch {
	case err == nil:
		return hostlink.Outcome{State: hostlink.Accepted}, nil
	case errors.Is(err, withdrawquestion.ErrNotPending):
		return refusedItem("the question is answered already")
	default:
		return hostlink.Outcome{}, err
	}
}
