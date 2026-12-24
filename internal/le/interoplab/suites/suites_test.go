// VALIDATES: suites registers valid static carrier metadata for every interop lab
// and RegisterCatalog refuses metadata that disagrees with it.
// PREVENTS: silent drift between lightweight SuiteMeta and lab runner catalogs.
package suites

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

func TestSuiteMetaRegistersAllEightSuites(t *testing.T) {
	want := []string{
		BGPSuite, IPsecSuite, L2TPSuite, PPPoESuite,
		RADIUSSuite, RADIUSSubscriberSuite, RSVPTESuite, TopologySuite,
	}
	slices.Sort(want)
	got := interoplab.SuiteMetaNames()
	if !slices.Equal(got, want) {
		t.Fatalf("SuiteMetaNames() = %v, want %v", got, want)
	}
	for _, name := range want {
		meta, held := interoplab.SuiteMetaNamed(name)
		if !held {
			t.Fatalf("SuiteMetaNamed(%q) returned false", name)
		}
		if !strings.HasSuffix(meta.Package, "/") || meta.ScenarioRoot == "" || meta.SelectorVariable == "" || !strings.Contains(meta.Action, "/") {
			t.Errorf("incomplete SuiteMeta for %q: %+v", name, meta)
		}
	}
}

func TestRegisterCatalogRefusesMismatchedSuiteMeta(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("RegisterCatalog accepted metadata that disagrees with registered SuiteMeta")
		}
		msg, _ := r.(string)
		if !strings.Contains(msg, "disagrees with registered SuiteMeta") {
			t.Fatalf("unexpected panic: %v", r)
		}
	}()
	interoplab.RegisterCatalog(interoplab.Catalog{
		Suite:            BGP.Suite,
		Scenarios:        func(string) ([]interoplab.ScenarioSource, error) { return nil, nil },
		RunScenario:      func(context.Context, string, string) interoplab.SuiteReport { return interoplab.SuiteReport{} },
		Package:          BGP.Package,
		ScenarioRoot:     "test/interop/wrong",
		SelectorVariable: BGP.SelectorVariable,
		Action:           BGP.Action,
	})
}
