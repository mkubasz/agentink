package recordactivity

// The records themselves never enter the event log (ADR 0016): they live in
// the mission's own activity file. The only events this slice leads to are
// the mission's state changes, decided in the agents domain.
