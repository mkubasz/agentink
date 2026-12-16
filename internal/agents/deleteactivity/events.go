package deleteactivity

// A mission's delete leaves domain.EventMissionActivityDeleted in its
// project's log, with the mission's id and nothing of what was deleted. An
// expedition has no project log of missions, so its delete leaves none.
