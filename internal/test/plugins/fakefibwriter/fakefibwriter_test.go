package fakefibwriter

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: refuse-start is accepted at commit and refused at start, and the
// plugin is a FIB writer that answers no data plane.
// PREVENTS: test/plugin/plugin-restart-removed-down.ci going vacuous: a commit
// that refuses the leaf never brings the plugin down, and a plugin that is no
// FIB writer skips the reload path that test drives.
func TestRefusesItsStartOnlyOnDemand(t *testing.T) {
	section := func(data string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: configRoot, Data: data}}
	}
	refusing := section(`{"fib":{"fake":{"refuse-start":"true"}}}`)

	if err := acceptCommit(refusing); err != nil {
		t.Errorf("commit refused refuse-start: %v", err)
	}
	if err := configureStart(refusing); !errors.Is(err, errRefusesStart) {
		t.Errorf("start with refuse-start true = %v, want %v", err, errRefusesStart)
	}
	for _, data := range []string{`{"fib":{"fake":{}}}`, `{"fib":{"fake":{"refuse-start":"false"}}}`, `{}`} {
		if err := configureStart(section(data)); err != nil {
			t.Errorf("start with %s refused: %v", data, err)
		}
	}

	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatalf("%s is not registered", Name)
	}
	if !reg.ProgramsFIB {
		t.Errorf("%s is no FIB writer", Name)
	}
	if reg.DataPlane != "" {
		t.Errorf("%s DataPlane = %q, want none: it would answer route producers", Name, reg.DataPlane)
	}
}
