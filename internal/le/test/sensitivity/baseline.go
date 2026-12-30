// Design: docs/architecture/testing/test-health.md -- the committed floors
//
// baseline.go reads the floors and applies the ratchet. The floors may only go
// DOWN: lower them in the same change that improves the number.

package testsensitivity

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Baseline is the committed floor for each detector.
type Baseline struct {
	AssertNothing int
	TagOrphan     int
	LoopOnly      int
	Sleeps        int
}

// ReadBaseline reads the floors from tree. Each floor is under the name of its
// detector.
//
// A missing file or floor is refused rather than read as zero. No command writes
// it back: `le test health update` refuses the same file, because it could only
// write today's count, which can hold a regression.
func ReadBaseline(tree string) (Baseline, error) {
	path := filepath.Join(tree, filepath.FromSlash(BaselinePath))
	raw, err := os.ReadFile(path) //nolint:gosec // fixed in-repo path
	if err != nil {
		return Baseline{}, fmt.Errorf("read baseline %s: %w (put the committed file back, which this prints: git show HEAD:%s)",
			BaselinePath, err, BaselinePath)
	}
	// A pointer keeps a missing or null floor apart from a floor of zero.
	var floors map[string]*int
	if err := json.Unmarshal(raw, &floors); err != nil {
		return Baseline{}, fmt.Errorf("parse baseline %s: %w", BaselinePath, err)
	}

	var baseline Baseline
	for _, detector := range []struct {
		reason string
		floor  *int
	}{
		{ReasonAssertNothing, &baseline.AssertNothing},
		{ReasonTagOrphan, &baseline.TagOrphan},
		{ReasonLoopOnly, &baseline.LoopOnly},
		{ReasonUnexplainedSleep, &baseline.Sleeps},
	} {
		committed := floors[detector.reason]
		if committed == nil {
			return Baseline{}, fmt.Errorf("baseline %s has no %q floor, so a new finding cannot be told from an accepted one "+
				"(put the key back from the committed file, which this prints: git show HEAD:%s)",
				BaselinePath, detector.reason, BaselinePath)
		}
		if *committed < 0 {
			return Baseline{}, fmt.Errorf("baseline %s has a negative %q floor: %d", BaselinePath, detector.reason, *committed)
		}
		*detector.floor = *committed
	}
	return baseline, nil
}

// Judge applies the ratchet: a count at or below its floor passes, and a count
// above it fails.
//
// The verdict is set on the RESULT rather than answered alone, because the
// payload a caller pipes must carry it: the earlier version kept `Valid` a
// field the scan always set to true, so the JSON half of the check reported
// findings and exited 0 -- a guard whose only enforcement path could never
// deny.
func Judge(result Result, baseline Baseline) Verdict {
	verdict := Verdict{Result: result, Baseline: baseline}
	verdict.Result.Valid = true
	for _, counted := range verdict.ratchets() {
		if len(counted.findings) > counted.floor {
			verdict.Result.Valid = false
		}
	}
	return verdict
}

// marshalResult encodes a scan without re-entering Verdict's own marshaller.
func marshalResult(result Result) ([]byte, error) {
	type plain Result
	return json.Marshal(plain(result))
}
