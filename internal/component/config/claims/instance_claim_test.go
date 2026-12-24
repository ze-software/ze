package claims

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: a plugin that declares a block in each network instance claims that
// block, in the schema and in a config with an instance, and claims no other
// block of the instance.
// PREVENTS: a phantom claim for a path whose "*" stands for the entry of a list,
// and a block that nobody receives hidden by the claim beside it.
// MUTATION: return claim from schemaPath and the phantom claim is back. Compare
// claim[i] with path[i] alone in sameSegments and the config of red reports the
// static block.
func TestInstanceClaimNamesItsBlock(t *testing.T) {
	cs := []Claim{{Path: "network/instance/*/static", Source: "plugin:static"}}
	schema := tree("ze-network-conf", "network/instance/static/route", "network/instance/orphan/value")
	report := Audit(schema, cs, nil)
	if got := findings(report, KindPhantomClaim); len(got) != 0 {
		t.Errorf("phantom claims = %v; want none", got)
	}
	got := findings(report, KindUnclaimed)
	if len(got) != 1 {
		t.Fatalf("unclaimed = %v; want the orphan block alone", got)
	}
	if got[0].Path != "network/instance/orphan" {
		t.Errorf("unclaimed path = %q; want the orphan block", got[0].Path)
	}
	wrong := Audit(schema, append(cs, Claim{Path: "network/instance/*/statik", Source: "plugin:typo"}), nil)
	if got := findings(wrong, KindPhantomClaim); len(got) != 1 {
		t.Errorf("phantom claims = %v; want the one with the typing error", got)
	}

	written := config.NewTree()
	red := config.NewTree()
	red.GetOrCreateContainer("static").Set("route", "a")
	red.GetOrCreateContainer("orphan").Set("value", "b")
	written.GetOrCreateContainer("network").AddListEntry("instance", "red", red)
	configured := AuditConfigured(FromConfigTree(written), cs, nil)
	if len(configured) != 1 {
		t.Fatalf("configured findings = %v; want the orphan block alone", configured)
	}
	if configured[0].Path != "network/instance/red/orphan" {
		t.Errorf("configured path = %q; want the orphan block of red", configured[0].Path)
	}
}
