package mission

import (
	"github.com/mkubasz/agentink/internal/platform/api"
)

// What a queued mission waits for.
const (
	WaitsForFolder       = "folder"        // another mission works there, or is before it
	WaitsForUnsureFolder = "folder_unsure" // the agent of an ended mission may still work there
	WaitsForSlots        = "slots"         // as many missions run as the owner allows
	WaitsForRuntime      = "runtime"       // the hub was restarted, and Rex has not answered it yet
	WaitsForLaunching    = "launching_off" // launching agents, or Rex, is switched off
)

// Holder is the mission that keeps a folder from the next one.
type Holder struct {
	MissionID string
	Unsure    bool // it has ended, and nobody knows whether its agent has too
}

func (h Holder) wait() api.MissionWait {
	if h.Unsure {
		return api.MissionWait{Reason: WaitsForUnsureFolder, MissionID: h.MissionID}
	}

	return api.MissionWait{Reason: WaitsForFolder, MissionID: h.MissionID}
}

// FolderHeldError refuses to start an agent where another mission works.
type FolderHeldError struct{ Holder }

func (e *FolderHeldError) Error() string {
	if e.Unsure {
		return "agents: the agent of an ended mission may still work in this folder: " + e.MissionID
	}

	return "agents: another mission works in this folder: " + e.MissionID
}

// Waiter is one mission of the queue.
type Waiter struct {
	MissionID string
	Folder    string // where it will write; empty for a folder without the limit
	Share     bool   // the owner lets it start where another one works
	Restored  bool   // it waited already before the hub was restarted
}

// QueueInput is what DecideQueue looks at.
type QueueInput struct {
	Waiting   []Waiter          // the oldest first
	Held      map[string]Holder // by folder
	InFlight  int
	MaxActive int  // no limit when 0
	Silent    bool // Rex has not answered since the hub was restarted
}

// DecideQueue says what each mission of the queue waits for; one that is not in the
// answer may start now. A mission whose folder is taken holds nobody up but the
// younger ones of the same folder. While Rex is silent the restored ones wait: Rex
// starts with the machine too, and a launch that fails ends the mission.
func DecideQueue(in QueueInput) map[string]api.MissionWait {
	waits := map[string]api.MissionWait{}
	claimed := map[string]Holder{} // by the older ones of the queue
	inFlight := in.InFlight

	for _, w := range in.Waiting {
		older, taken := claimed[w.Folder]

		holder, held := in.Held[w.Folder]
		if !held {
			holder, held = older, taken
		}

		if w.Folder != "" && !taken {
			claimed[w.Folder] = Holder{MissionID: w.MissionID}
		}

		switch {
		case in.Silent && w.Restored:
			waits[w.MissionID] = api.MissionWait{Reason: WaitsForRuntime}
		case held && !w.Share:
			waits[w.MissionID] = holder.wait()
		case in.MaxActive > 0 && inFlight >= in.MaxActive:
			waits[w.MissionID] = api.MissionWait{Reason: WaitsForSlots}
		default:
			inFlight++
		}
	}

	return waits
}
