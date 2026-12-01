// Design: docs/research/l2tpv2-ze-integration.md -- shared schema defaults at the transport boundary
// Related: lcp.go -- loadLCPDefaults reads the module set DefaultLoader answers

package pppconfig

import (
	"errors"
	"testing"
	"time"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// lcpProbeModule is refused by the real compiler. Its error is supplied to
// the process-schema reader while the linked built-in LCP grouping stays valid.
const lcpProbeModule = `module ze-lcp-probe-conf {
    namespace "urn:ze:test:lcp-probe";
    prefix lcpprobe;
    import ze-extensions { prefix ze; }
    container lcp-probe {
        leaf interval { type uint8; ze:hepl "undeclared extension"; }
    }
}`

// TestLCPDefaultsAreTheSharedGroupingDefaults: the defaults an absent lcp block
// takes are the four the ze-ppp-lcp grouping declares, read from the process's
// module set. Method: read them with the set untouched, then parse an absent
// block through the transport parser.
func TestLCPDefaultsAreTheSharedGroupingDefaults(t *testing.T) {
	defaults, err := loadLCPDefaults()
	if err != nil {
		t.Fatalf("loadLCPDefaults: %v", err)
	}
	if want := [4]int{3000, 2, 10, 5}; defaults != want {
		t.Fatalf("defaults = %v, want %v", defaults, want)
	}
	c, err := ParseLCP("l2tp", nil)
	if err != nil {
		t.Fatalf("ParseLCP of an absent block: %v", err)
	}
	if c.RestartTimer() != 3000*time.Millisecond {
		t.Errorf("restart timer = %s, want 3s", c.RestartTimer())
	}
	if c.MaxTerminate() != 2 {
		t.Errorf("max-terminate = %d, want 2", c.MaxTerminate())
	}
	if c.MaxConfigure() != 10 {
		t.Errorf("max-configure = %d, want 10", c.MaxConfigure())
	}
	if c.MaxFailure() != 5 {
		t.Errorf("max-failure = %d, want 5", c.MaxFailure())
	}
}

// TestLCPDefaultsReadTheProcessModuleSet: the defaults come from the set
// yang.DefaultLoader already resolved, never from a loader of the function's
// own, and a refusal of that set reaches the operator as an error rather than
// as zero defaults.
//
// Method: the fixture's compiler refusal is the process schema verdict.
// Linking the registered modules independently still yields the LCP grouping.
func TestLCPDefaultsReadTheProcessModuleSet(t *testing.T) {
	builtins, err := configyang.LinkRegisteredModules()
	if err != nil {
		t.Fatalf("link builtin modules: %v", err)
	}
	if _, held := builtins.Module("ze-ppp-lcp"); !held {
		t.Fatal("the independent linked set lacks the LCP grouping's owner")
	}
	t.Cleanup(yangtest.UseModule(t, "ze-lcp-probe-conf.yang", lcpProbeModule))
	_, refusal := configyang.DefaultLoader()
	if !errors.Is(refusal, compiler.ErrUndeclaredExtension) {
		t.Fatalf("precondition: process set refusal = %v, want ErrUndeclaredExtension", refusal)
	}

	defaults, err := loadLCPDefaults()
	if err == nil {
		t.Fatalf("loadLCPDefaults answered %v from a module set of its own; the process's set refuses: %v", defaults, refusal)
	}
	if !errors.Is(err, refusal) {
		t.Fatalf("loadLCPDefaults refused with %v, want the process set's refusal %v", err, refusal)
	}

	_, err = ParseLCP("pppoe", nil)
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Fatalf("ParseLCP over a refused module set = %v, want opererr.Error", err)
	}
	if !errors.Is(err, refusal) {
		t.Fatalf("ParseLCP refusal %v does not carry the process set's refusal %v", err, refusal)
	}
}
