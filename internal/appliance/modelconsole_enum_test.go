// Design: docs/architecture/appliance/kernel-profiles.md -- the hardware model registry
// Overview: modelconsole.go -- consoleSpeeds, the speeds a model's console can state

package appliance

import (
	"slices"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"

	_ "github.com/ze-software/ze/internal/component/config/system/yang" // registers ze-system-conf.yang, which declares the console speed
)

// TestConsoleSpeedsMatchTheModel ties the speeds a hardware model can state to
// the speeds the configuration of an installed box can state.
//
// The Go side carries the number each word stands for, and the builder reads a
// model file where no configuration is loaded.
//
// VALIDATES: the enumeration at system/console/device/speed and consoleSpeeds
// are one set.
// PREVENTS: a box that boots with a console speed its own configuration cannot
// name.
func TestConsoleSpeedsMatchTheModel(t *testing.T) {
	const path = "system/console/device/speed"

	declared, err := configyang.EnumValues(path)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", path, err)
	}
	if len(declared) == 0 {
		t.Fatalf("the model declares no speed at %s", path)
	}

	known := make([]string, 0, len(consoleSpeeds))
	for _, speed := range consoleSpeeds {
		known = append(known, speed.text)
	}
	slices.Sort(known)
	if !slices.Equal(declared, known) {
		t.Errorf("the model declares %v at %s, and a hardware model takes %v", declared, path, known)
	}
}
