// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: sysctl.go -- applyConfig, which finds the settings
// Related: config_apply.go -- configApplier, which answers the refusal
// Related: waiting_text.go -- the text of a setting that waits

package sysctl

import (
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// absentSettings is the settings that a commit adds or changes, and whose key the kernel does
// not have and gives to no device.
type absentSettings struct {
	values map[string]string // key -> value
}

func (a *absentSettings) Error() string {
	return "the kernel does not have these configured sysctl keys: " + strings.Join(a.keys(), ", ")
}

func (a *absentSettings) keys() []string { return slices.Sorted(maps.Keys(a.values)) }

// refusal is the text for the operator.
func (a *absentSettings) refusal() error {
	return opererr.New(a.Error(),
		"the name is wrong, or the kernel module or option that gives the key is not there, so Ze cannot set the value",
		strings.Join(a.deletions(), "\n"))
}

func (a *absentSettings) deletions() []string {
	lines := make([]string, 0, len(a.values))
	for _, key := range a.keys() {
		lines = append(lines, deleteSettingFix(key))
	}
	return lines
}
