package runtime

import (
	"fmt"
	"strings"
)

// WakePrompt is what an agent is told when its answers are confirmed: the question
// ids and the `agentink-cli answer` command, never the owner's words (security.md §3 #13).
// One question is one line; a round, or a batch, is one prompt for all of them.
func WakePrompt(batchID, roundID string, ids []string) string {
	if len(ids) == 1 && batchID == "" {
		return fmt.Sprintf("AgentInk answer confirmed for question %s. Retrieve it with: agentink-cli answer %s --json", ids[0], ids[0])
	}

	cmds := make([]string, 0, len(ids))
	for _, id := range ids {
		cmds = append(cmds, fmt.Sprintf("agentink-cli answer %s --json", id))
	}

	header := "batch " + batchID
	if roundID != "" {
		header = fmt.Sprintf("round %s (batch %s)", roundID, batchID)
	}

	return fmt.Sprintf(
		"AgentInk %s confirmed %d answer(s) [%s]. Retrieve with: %s",
		header, len(ids), strings.Join(ids, ", "), strings.Join(cmds, " && "),
	)
}
