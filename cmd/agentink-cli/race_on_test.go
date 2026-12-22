//go:build race

package main

// raceOn: the race detector slows parsing and masking twenty to thirty times,
// past the hook's 800 ms budget, so the timing checks loosen under it.
const raceOn = true
