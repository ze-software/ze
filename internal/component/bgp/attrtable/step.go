// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value is not freed at once
// Related: step_stop.go -- a race or debug build, where a test can stop at a step
// Related: step_free.go -- every other build, where a step is nothing

package attrtable

// step names a point of the delayed free at which a test can stop a reader, a
// release, a drain or the worker, to put another event exactly there.
//
// A test reaches a step through stops.at. That method is empty, and compiled
// away, in every build but a race or a debug one, so production pays nothing.
type step uint8

const (
	stepUnspecified     step = iota
	stepReadCounts           // a read has read the epoch, and is not counted in it yet
	stepReadCounted          // a read is counted, and has not read the epoch again yet
	stepReadLeaves           // a read ends, and is still counted
	stepReleaseCounts        // a release holds the lock, and has not lowered the count yet
	stepReleaseAtZero        // the count is 0, and the release has not read the epoch yet
	stepTurn                 // a turn begins
	stepListFreed            // a list is freed and the lock let go, its values are still held
	stepEpochMoves           // a drain found no reader, and has not moved the epoch yet
	stepWorkerRound          // the worker begins a round over every queue
	stepWorkerHolds          // the worker took the lock of a section
	stepWorkerFoundRead      // the worker found a reader, and does not sleep yet
	stepWorkerRests          // the worker said that it waits for a read
)
