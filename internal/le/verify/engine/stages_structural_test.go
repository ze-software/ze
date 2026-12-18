package verifyengine

import (
	"strconv"
	"testing"
)

// VALIDATES: the Staticcheck feature matrix runs as staticcheckParts stages,
// one per piece, consecutive in the population, in both modes.
// PREVENTS: two pieces landing on one CI shard, which puts most of the matrix
// back on a single job's clock. `.github/workflows/verify.yml` deals the stage
// list round robin, so consecutive stages reach different shards and separated
// ones can collide.
func TestTheStaticcheckMatrixRunsOnePiecePerStage(t *testing.T) {
	for _, mode := range []string{Mode, FastMode} {
		var positions []int
		for index, one := range StagesForMode(mode) {
			if one.Identity.Command != "go staticcheck" {
				continue
			}
			positions = append(positions, index)
			want := []string{"check", "part", strconv.Itoa(len(positions)), "of", strconv.Itoa(staticcheckParts)}
			for argument := range want {
				if argument >= len(one.Identity.Args) || one.Identity.Args[argument] != want[argument] {
					t.Errorf("mode %q stage %q carries args %q, want %q",
						mode, one.Identity.Name, one.Identity.Args, want)
					break
				}
			}
		}
		if len(positions) != staticcheckParts {
			t.Fatalf("mode %q runs %d matrix pieces, want %d", mode, len(positions), staticcheckParts)
		}
		for piece := 1; piece < len(positions); piece++ {
			if positions[piece] != positions[piece-1]+1 {
				t.Errorf("mode %q separates matrix piece %d from its predecessor: positions %v",
					mode, piece+1, positions)
			}
		}
	}
}

// TestTheHeavyStagesOpenTheFullPopulation proves the heavy stages are the first
// stages of the full population, in the order HeavyStages gives them.
// VALIDATES: a round-robin deal over at least that many shards gives shard <i>
// heavy stage <i>. PREVENTS: a light stage placed among them, which would move
// every later heavy stage to another shard, whose caches hold other work.
func TestTheHeavyStagesOpenTheFullPopulation(t *testing.T) {
	full := StagesForMode(Mode)
	heavy := HeavyStages()
	if len(heavy) == 0 {
		t.Fatal("HeavyStages names no stage")
	}
	for index, one := range heavy {
		if index >= len(full) || full[index].Identity.Name != one.Identity.Name {
			t.Fatalf("stage %d of the full population is not heavy stage %q", index+1, one.Identity.Name)
		}
	}
}

// TestTheFastPopulationLeavesOutEveryWholeTreeStage proves the per-edit
// population holds no piece of the cached pass, no evidence vet and no
// allocation benchmark, and drops nothing else.
// PREVENTS: a cut of the cached pass renaming its stages past the filter, so a
// per-edit run tests the whole tree.
func TestTheFastPopulationLeavesOutEveryWholeTreeStage(t *testing.T) {
	want := cachedParts + 2
	if got := len(StagesForMode(Mode)) - len(StagesForMode(FastMode)); got != want {
		t.Errorf("the fast population drops %d stages, want the %d pieces of the cached pass, the evidence vet and the allocation benchmarks", got, cachedParts)
	}
	for _, one := range StagesForMode(FastMode) {
		if one.Identity.Command != "verify deps" {
			continue
		}
		switch one.Identity.Args[0] {
		case "unit-cached", "evidence-vet", "alloc":
			t.Errorf("the fast population runs %q, whose subject is the whole tree", one.Identity.Name)
		}
	}
}

// TestPatchStampsRunsInBothModes proves `go patch-stamps check` is a stage of
// the full and the changed population (AC-26, AC-27): a stale review stamp
// refuses ./le verify whichever mode certifies the tree.
func TestPatchStampsRunsInBothModes(t *testing.T) {
	for _, mode := range []string{Mode, FastMode} {
		found := false
		for _, one := range StagesForMode(mode) {
			if one.Identity.Command == "go patch-stamps" && len(one.Identity.Args) == 1 && one.Identity.Args[0] == "check" {
				found = true
			}
		}
		if !found {
			t.Errorf("mode %q does not run go patch-stamps check", mode)
		}
	}
}
