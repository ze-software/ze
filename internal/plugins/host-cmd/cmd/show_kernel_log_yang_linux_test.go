// Design: show_kernel_log_linux.go -- kmsgLevelNames is indexed by the kernel's priority number
//
// Goal: prove show/system/kernel-log no longer declares retired YANG path
// leaves (level, count), that its pipe registration declares `| limit` with
// key `level` (and `| first`), and that every kmsgLevelNames entry round-trips
// through parseLevelArg to its exact priority index, while an unknown word or a
// number past the last priority is refused rather than read as debug.

//go:build linux

package cmd

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"

	// The blank import registers ze-host-cmd with the loader so the YANG leaf
	// absence check reads the live schema.
	_ "github.com/ze-software/ze/internal/plugins/host-cmd/yang"
)

const (
	kernelLogLevelLeaf = "show/system/kernel-log/level"
	kernelLogCountLeaf = "show/system/kernel-log/count"
)

// TestKernelLogLevelsMatchTheModel holds kmsgLevelNames, the pipe registration,
// and the retired YANG leaf absence together.
func TestKernelLogLevelsMatchTheModel(t *testing.T) {
	if _, err := configyang.EnumValues(kernelLogLevelLeaf); err == nil {
		t.Errorf("retired YANG leaf %s still exists; level filtering moved to | limit level <level>", kernelLogLevelLeaf)
	}
	if _, err := configyang.EnumValues(kernelLogCountLeaf); err == nil {
		t.Errorf("retired YANG leaf %s still exists; count bounding moved to | first <n>", kernelLogCountLeaf)
	}

	filters := command.PipeFiltersForCommand(cmdShowKernelLog)
	hasLimitLevel := false
	hasFirst := false
	for _, f := range filters {
		if f.Name == kernelLogPipeLimit && f.Argument == command.ArgText && slices.Contains(f.Keys, kernelLogLimitKeyLvl) {
			hasLimitLevel = true
		}
		if f.Name == kernelLogPipeFirst && f.Argument == command.ArgCount {
			hasFirst = true
		}
	}
	if !hasLimitLevel {
		t.Errorf("%s must register pipe filter | limit with key %q, got %+v", cmdShowKernelLog, kernelLogLimitKeyLvl, filters)
	}
	if !hasFirst {
		t.Errorf("%s must register pipe filter | first with ArgCount, got %+v", cmdShowKernelLog, filters)
	}

	for wantIndex, level := range kmsgLevelNames {
		index, refusal := parseLevelArg(level)
		if refusal != nil {
			t.Errorf("parseLevelArg(%q) refused a kernel level: %v", level, refusal)
			continue
		}
		if index != wantIndex || kmsgLevelNames[index] != level {
			t.Errorf("parseLevelArg(%q) = %d (%s), want %d", level, index, kmsgLevelNames[index], wantIndex)
		}
	}

	// The retired YANG enumeration refused a word outside the table; the pipe
	// must too, for an unknown word and for a number past the last priority,
	// so a typo never widens the filter to debug.
	for _, typed := range []string{"warn", "8"} {
		_, refusal := parseLevelArg(typed)
		if refusal == nil {
			t.Errorf("parseLevelArg(%q) accepted, want a refusal naming the kernel levels", typed)
			continue
		}
		assertKernelLevelRefusal(t, typed, refusal.Error())
	}
}
