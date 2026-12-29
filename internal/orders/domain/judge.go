package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// JudgeOrderID is the Order that holds the judge's prompt.
const JudgeOrderID = "ord-improve-judge"

// Judge is the judge's instructions, from its Order. The Order is made from the
// built-in text when there is none.
func (s *Store) Judge() (string, error) {
	order, ok := s.Get(JudgeOrderID)
	if !ok {
		var err error

		order, err = s.Create(api.CreateOrderRequest{ID: JudgeOrderID, Name: "Improvement judge", Role: "Judge", Prompt: judgeInstructions})
		if errors.Is(err, ErrConflict) { // made by another request just now
			return s.Judge()
		}

		if err != nil {
			return "", err
		}
	}

	if strings.TrimSpace(order.Prompt) == "" {
		return "", fmt.Errorf("%w: the judge has no instructions, the prompt of %s is empty", ErrConflict, JudgeOrderID)
	}

	return order.Prompt, nil
}

// AskPrediction asks the judge which option the owner chose in decisions that were
// kept from it, going by the ones it may know.
func AskPrediction(known, held []Case) string {
	type option struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}

	var b, questions strings.Builder

	for _, c := range held {
		options := make([]option, len(c.Options))
		for i, o := range c.Options {
			options[i] = option{o.Key, o.Label}
		}

		raw, _ := json.Marshal(struct { //nolint:errchkjson // strings always marshal
			Ref     string   `json:"question"`
			Title   string   `json:"title"`
			Body    string   `json:"body"`
			Options []option `json:"options"`
		}{c.Ref, c.Title, c.Body, options})

		questions.Write(raw)
		questions.WriteByte('\n')
	}

	b.WriteString("This is a check of how well you know the owner. There is no text to judge. " + dataNotice + "\n\n")
	tagged(&b, "decisions_the_owner_made", caseLines(known))
	tagged(&b, "questions", questions.String())
	b.WriteString("The owner answered each of these questions too. Say which option they chose.\n" +
		"Answer with this JSON alone, one entry for each question:\n" + `{"answers":[{"question":"H1","choice":"A"}]}`)

	return b.String()
}

// ReadPrediction counts how many of the owner's choices the judge named.
func ReadPrediction(raw string, held []Case) (int, error) {
	var data struct {
		Answers []struct {
			Question string `json:"question"`
			Choice   string `json:"choice"`
		} `json:"answers"`
	}

	if err := readObject(raw, &data); err != nil {
		return 0, err
	}

	said := map[string]string{}
	for _, a := range data.Answers {
		said[a.Question] = strings.ToUpper(strings.TrimSpace(a.Choice))
	}

	hits, answered := 0, false

	for _, c := range held {
		choice, ok := said[c.Ref]
		answered = answered || ok

		if ok && choice == c.Chosen {
			hits++
		}
	}

	if !answered {
		return 0, errors.New("it answers none of the questions")
	}

	return hits, nil
}

// HeldBackCheck starts the count for a run on the judge's own prompt.
func HeldBackCheck(held Selection) *api.ImproveHeldBackCheck {
	if len(held.Cases) == 0 {
		return nil
	}

	check := &api.ImproveHeldBackCheck{Of: len(held.Cases), LeftOut: held.LeftOut}

	for _, c := range held.Cases {
		if c.Kind == CaseRecommended {
			check.Rule++
		}
	}

	return check
}
