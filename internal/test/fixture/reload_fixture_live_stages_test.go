package fixture

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// VALIDATES: a step that sends a command once carries one or more needles, and
// one without a needle, or with an empty part, is refused.
// PREVENTS: an empty needle, which every answer contains, passing as a check.
func TestLiveStagesNeedles(t *testing.T) {
	command, needles, err := liveStagesNeedles("clear bgp rib out 127.0.0.2 => 127.0.0.2 => ipv4/unicast")
	if err != nil {
		t.Fatal(err)
	}
	if command != "clear bgp rib out 127.0.0.2" {
		t.Fatalf("command = %q", command)
	}
	if want := []string{"127.0.0.2", "ipv4/unicast"}; !slices.Equal(needles, want) {
		t.Fatalf("needles = %q, want %q", needles, want)
	}
	for _, spec := range []string{"", "show bgp", "show bgp => ", "show bgp => a =>  => b", " => a"} {
		if _, needles, err := liveStagesNeedles(spec); err == nil {
			t.Errorf("%q was accepted with the needles %q", spec, needles)
		}
	}
}

// VALIDATES: the first needle that is absent is named, wherever it stands.
// PREVENTS: a check that is content with one of several needles.
func TestMissingNeedle(t *testing.T) {
	if missing, found := missingNeedle("one two three", []string{"one", "three"}); found {
		t.Fatalf("%q was reported missing", missing)
	}
	for _, needles := range [][]string{{"four", "one"}, {"one", "four"}} {
		missing, found := missingNeedle("one two three", needles)
		if !found || missing != "four" {
			t.Errorf("needles %q: missing %q, found %v, want four", needles, missing, found)
		}
	}
}

// VALIDATES: remove-file removes a file of the work directory, and refuses one
// that is absent or outside it.
// PREVENTS: a script that goes on although the state it ends never held.
func TestLiveStagesRemoveFile(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("filter-fails", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := liveStagesRemoveFile("filter-fails"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("filter-fails"); !os.IsNotExist(err) {
		t.Fatalf("the file is still there (stat: %v)", err)
	}
	if err := liveStagesRemoveFile("filter-fails"); err == nil {
		t.Error("an absent file was removed")
	}
	if err := liveStagesRemoveFile(outside); err == nil {
		t.Error("a file outside the work directory was accepted")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("the file outside the work directory is gone: %v", err)
	}
}
