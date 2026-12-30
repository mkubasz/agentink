package preclarify

// SetAfterFinishHook installs a test-only callback invoked after finishInflight
// completes for a pre-clarification run.
func (r *Runner) SetAfterFinishHook(fn func(roundID string)) {
	r.mu.Lock()
	r.afterFinishHook = fn
	r.mu.Unlock()
}
