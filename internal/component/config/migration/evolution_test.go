package migration

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/version"
)

func TestCompareReleases(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"26.22.21", "26.22.21", 0},
		{"26.22.11", "26.22.21", -1},
		{"26.22.31", "26.22.21", 1},
		{"26.18.41", "26.18.51", -1},
		{"26.01.31", "26.01.41", -1},
		{"26.53.51", "26.53.41", 1},
	}
	for _, tc := range cases {
		got := version.CompareReleases(tc.a, tc.b)
		if got != tc.want {
			t.Errorf("version.CompareReleases(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCompareReleasesUnparseable(t *testing.T) {
	if got := version.CompareReleases("dev", "26.22.21"); got != -1 {
		t.Errorf("unparseable a is infinitely old, want -1, got %d", got)
	}
	if got := version.CompareReleases("26.22.21", "dev"); got != 1 {
		t.Errorf("unparseable b is infinitely old, want 1, got %d", got)
	}
	if got := version.CompareReleases("dev", "dev"); got != 0 {
		t.Errorf("both unparseable should be equal, got %d", got)
	}
}

func TestRegisterEvolutionInvalidRelease(t *testing.T) {
	err := RegisterEvolution(Evolution{
		Release: "bad",
		Name:    "test",
		Detect:  func(*config.Tree) bool { return false },
		Apply:   func(t *config.Tree) (*config.Tree, error) { return t, nil },
	})
	if err == nil {
		t.Fatal("expected error for invalid release")
	}
}

func TestEvolveNoEvolutions(t *testing.T) {
	tree := config.NewTree()
	tree.Set("bgp", "test")

	result, err := Evolve(tree, "26.22.21")
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Error("expected nil result when no evolutions registered")
	}
}

func TestEvolveNilTree(t *testing.T) {
	_, err := Evolve(nil, "26.22.21")
	if err == nil {
		t.Fatal("expected error for nil tree")
	}
}

func TestEvolveAppliesNewerEvolutions(t *testing.T) {
	// Save and restore global state.
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	if err := RegisterEvolution(Evolution{
		Release:     "26.23.11",
		Name:        "add-marker",
		Description: "adds a marker leaf",
		Detect: func(t *config.Tree) bool {
			_, ok := t.Get("marker")
			return !ok
		},
		Apply: func(t *config.Tree) (*config.Tree, error) {
			result := t.Clone()
			result.Set("marker", "evolved")
			return result, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	tree := config.NewTree()
	tree.Set("bgp", "test")

	result, err := Evolve(tree, "26.22.21")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected evolution to apply")
	}
	if len(result.Applied) != 1 || result.Applied[0] != "add-marker" {
		t.Errorf("Applied = %v, want [add-marker]", result.Applied)
	}

	v, ok := result.Tree.Get("marker")
	if !ok || v != "evolved" {
		t.Errorf("marker = %q, ok = %v, want 'evolved'", v, ok)
	}
}

func TestEvolveSkipsOlderEvolutions(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	if err := RegisterEvolution(Evolution{
		Release:     "26.14.31",
		Name:        "old-change",
		Description: "older than stamp",
		Detect:      func(*config.Tree) bool { return true },
		Apply: func(t *config.Tree) (*config.Tree, error) {
			return t, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	tree := config.NewTree()
	result, err := Evolve(tree, "26.22.21")
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Error("expected nil result when all evolutions are older than stamp")
	}
}

func TestEvolveDevStampRunsAll(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	if err := RegisterEvolution(Evolution{
		Release:     "26.23.11",
		Name:        "future-change",
		Description: "should run for dev stamp",
		Detect:      func(*config.Tree) bool { return true },
		Apply: func(t *config.Tree) (*config.Tree, error) {
			result := t.Clone()
			result.Set("evolved", "yes")
			return result, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	tree := config.NewTree()
	result, err := Evolve(tree, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected evolution to apply for dev stamp")
	}
	if len(result.Applied) != 1 {
		t.Errorf("Applied = %v, want 1 entry", result.Applied)
	}
}

func TestEvolveEmptyStampRunsAll(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	if err := RegisterEvolution(Evolution{
		Release:     "26.23.11",
		Name:        "test-change",
		Description: "should run for empty stamp",
		Detect:      func(*config.Tree) bool { return true },
		Apply: func(t *config.Tree) (*config.Tree, error) {
			result := t.Clone()
			result.Set("evolved", "yes")
			return result, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	tree := config.NewTree()
	result, err := Evolve(tree, "")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected evolution to apply for empty stamp")
	}
}

func TestRegisterEvolutionDuplicate(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	e := Evolution{
		Release: "26.27.31", Name: "dup",
		Detect: func(*config.Tree) bool { return false },
		Apply:  func(t *config.Tree) (*config.Tree, error) { return t, nil },
	}
	if err := RegisterEvolution(e); err != nil {
		t.Fatal(err)
	}
	if err := RegisterEvolution(e); err == nil {
		t.Fatal("expected error for duplicate registration")
	}
}

func TestEvolveNewerStampSkipsAll(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	_ = RegisterEvolution(Evolution{
		Release: "26.27.31", Name: "check",
		Detect: func(*config.Tree) bool { return true },
		Apply: func(t *config.Tree) (*config.Tree, error) {
			result := t.Clone()
			result.Set("touched", "yes")
			return result, nil
		},
	})

	tree := config.NewTree()
	result, err := Evolve(tree, "26.31.61")
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Error("expected nil result when stamp is newer than all evolutions")
	}
}

func TestEvolveChainOrder(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	var order []string

	_ = RegisterEvolution(Evolution{
		Release: "26.27.31", Name: "second",
		Detect: func(*config.Tree) bool { return true },
		Apply: func(t *config.Tree) (*config.Tree, error) {
			order = append(order, "second")
			return t.Clone(), nil
		},
	})
	_ = RegisterEvolution(Evolution{
		Release: "26.23.11", Name: "first",
		Detect: func(*config.Tree) bool { return true },
		Apply: func(t *config.Tree) (*config.Tree, error) {
			order = append(order, "first")
			return t.Clone(), nil
		},
	})

	tree := config.NewTree()
	result, err := Evolve(tree, "26.18.51")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected evolutions to apply")
	}
	if len(order) != 2 || order[0] != "first" || order[1] != "second" {
		t.Errorf("execution order = %v, want [first second]", order)
	}
}

// TestEvolveStampedOnlyNeedsADatedStamp checks that an evolution marked StampedOnly
// runs for a file stamped by an older dated release and never for an unstamped or
// dev-stamped one, while an unmarked evolution beside it still runs for every stamp.
// Method: register both, evolve under four stamps, read Applied.
func TestEvolveStampedOnlyNeedsADatedStamp(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	mark := func(leaf string) func(*config.Tree) (*config.Tree, error) {
		return func(t *config.Tree) (*config.Tree, error) {
			t.Set(leaf, "yes")
			return t, nil
		}
	}
	if err := RegisterEvolution(Evolution{
		Release: "26.23.11", Name: "old-default", StampedOnly: true,
		Detect: func(*config.Tree) bool { return true }, Apply: mark("old-default"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterEvolution(Evolution{
		Release: "26.23.11", Name: "shape",
		Detect: func(*config.Tree) bool { return true }, Apply: mark("shape"),
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		stamp string
		want  []string
	}{
		{"26.22.71", []string{"old-default", "shape"}},
		{"26.23.11", nil},
		{"", []string{"shape"}},
		{"dev", []string{"shape"}},
	}
	for _, tc := range cases {
		result, err := Evolve(config.NewTree(), tc.stamp)
		if err != nil {
			t.Fatalf("stamp %q: %v", tc.stamp, err)
		}
		var applied []string
		if result != nil {
			applied = result.Applied
		}
		if !slices.Equal(applied, tc.want) {
			t.Errorf("stamp %q: applied %v, want %v", tc.stamp, applied, tc.want)
		}
	}
}

// TestEvolveCarriesTheNoticeOfABehaviorChange checks that Evolve hands back the
// Notice of an applied evolution that carries one, and nothing for a shape-only
// evolution beside it, so the hub can warn about the first and stay quiet about
// the second.
// Method: register one evolution with a Notice and one without, evolve, read Notices.
func TestEvolveCarriesTheNoticeOfABehaviorChange(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	defer func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	}()

	keep := func(t *config.Tree) (*config.Tree, error) { return t, nil }
	if err := RegisterEvolution(Evolution{
		Release: "26.23.11", Name: "old-default", Notice: "wrote the old default",
		Detect: func(*config.Tree) bool { return true }, Apply: keep,
	}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterEvolution(Evolution{
		Release: "26.23.11", Name: "shape",
		Detect: func(*config.Tree) bool { return true }, Apply: keep,
	}); err != nil {
		t.Fatal(err)
	}

	result, err := Evolve(config.NewTree(), "26.22.71")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected both evolutions to apply")
	}
	want := []EvolveNotice{{Evolution: "old-default", Text: "wrote the old default"}}
	if !slices.Equal(result.Notices, want) {
		t.Errorf("notices %v, want %v", result.Notices, want)
	}
}

// TestEvolveSameDayReleasesAndDevDatedStamp verifies that evolutions accept
// YY.WW.DR releases, order them by week, weekday and release, refuse a week outside its ISO year
// with an error naming YY.WW.DR, and treat dev-YY.WW.DR stamps
// like dev (skipping StampedOnly evolutions while applying shape evolutions).
//
// VALIDATES: spec-release-build AC-3, AC-4, AC-5, AC-6, and AC-7 (Q-9).
// PREVENTS: same-day evolutions ordering wrongly or
// dev-YY.WW.DR stamps triggering StampedOnly default-preservation migrations.
func TestEvolveSameDayReleasesAndDevDatedStamp(t *testing.T) {
	evolutionMu.Lock()
	saved := evolutions
	evolutions = nil
	evolutionMu.Unlock()
	t.Cleanup(func() {
		evolutionMu.Lock()
		evolutions = saved
		evolutionMu.Unlock()
	})

	// A week outside its ISO year is refused with the expected form in the error.
	if err := RegisterEvolution(Evolution{
		Release: "27.53.11",
		Name:    "bad-week",
		Detect:  func(*config.Tree) bool { return false },
		Apply:   func(t *config.Tree) (*config.Tree, error) { return t, nil },
	}); err == nil {
		t.Fatal("RegisterEvolution accepted week 53 of the 52-week ISO year 2027 (27.53.11)")
	}

	var order []string
	record := func(name string) func(*config.Tree) (*config.Tree, error) {
		return func(t *config.Tree) (*config.Tree, error) {
			order = append(order, name)
			return t.Clone(), nil
		}
	}

	for _, e := range []Evolution{
		{Release: "26.40.19", Name: "ninth", Detect: func(*config.Tree) bool { return true }, Apply: record("ninth")},
		{Release: "26.40.13", Name: "second", Detect: func(*config.Tree) bool { return true }, Apply: record("second")},
		{Release: "26.40.12", Name: "stamped-only", StampedOnly: true, Detect: func(*config.Tree) bool { return true }, Apply: record("stamped-only")},
	} {
		if err := RegisterEvolution(e); err != nil {
			t.Fatalf("RegisterEvolution(%s): %v", e.Release, err)
		}
	}

	// From 26.40.11, all three apply in release order: 26.40.12, 26.40.13, 26.40.19.
	res, err := Evolve(config.NewTree(), "26.40.11")
	if err != nil {
		t.Fatalf("Evolve(26.40.11): %v", err)
	}
	if res == nil || !slices.Equal(order, []string{"stamped-only", "second", "ninth"}) {
		t.Errorf("Evolve(26.40.11) order = %v, want [stamped-only second ninth]", order)
	}

	// From dev-26.49.41, StampedOnly is skipped while shape evolutions run in numeric order.
	order = nil
	res, err = Evolve(config.NewTree(), "dev-26.49.41")
	if err != nil {
		t.Fatalf("Evolve(dev-26.49.41): %v", err)
	}
	if res == nil || !slices.Equal(order, []string{"second", "ninth"}) {
		t.Errorf("Evolve(dev-26.49.41) order = %v, want [second ninth]", order)
	}
}
