// Design: docs/architecture/config/transaction-protocol.md -- a plugin's verify, apply and rollback of one parsed config

package filter_modify

import (
	"encoding/json"
	"testing"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestConfigTxUnchangedSubtreeIsNoop proves AC-5 for bgp-filter-modify: a reload that
// edits bgp outside the modifier definitions and attribute defaults installs nothing, so every filter call keeps
// reading the very state it read before, and the rollback of that
// transaction installs nothing either. Method: the stored pointer is compared
// across a verify, apply and rollback whose candidate differs from the
// running config only in another peer's description.
// VALIDATES: spec-plugin-reload-applies-or-refuses AC-5 for bgp-filter-modify.
// PREVENTS: a shared-root edit rebuilding the filter's state, which would
// also fail when the plugin's parsed config stops comparing deeply equal.
// MUTATION: delete the reflect.DeepEqual short-circuit in sdk.ConfigTx.Apply
// and the apply check fails.
// Not parallel: defsByName is package state.
func TestConfigTxUnchangedSubtreeIsNoop(t *testing.T) {
	previous := defsByName.Load()
	t.Cleanup(func() { defsByName.Store(previous) })
	tx := newModifyConfigTx(acceptingNotifier())
	if err := tx.Configure(withOtherPeer(t, bgpSections(t, attributeDefaultsTree("100", nil)), "first")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	installed := defsByName.Load()
	if installed == nil {
		t.Fatal("configure installed nothing")
	}

	if err := tx.Verify(withOtherPeer(t, bgpSections(t, attributeDefaultsTree("100", nil)), "second")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if defsByName.Load() != installed {
		t.Fatal("an edit outside the modifier definitions and attribute defaults installed a new config")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if defsByName.Load() != installed {
		t.Fatal("the rollback of an edit outside the modifier definitions and attribute defaults installed a config")
	}
}

// withOtherPeer returns sections with peer "other" added to the bgp section,
// which bgpSections puts first, and the policy section kept as it was: a peer
// no filter names, carrying description, so two calls that differ only in
// description differ only outside the plugin's subtree.
func withOtherPeer(t *testing.T, sections []sdk.ConfigSection, description string) []sdk.ConfigSection {
	t.Helper()
	var tree map[string]any
	if err := json.Unmarshal([]byte(sections[0].Data), &tree); err != nil {
		t.Fatalf("section data: %v", err)
	}
	bgpCfg, ok := tree["bgp"].(map[string]any)
	if !ok {
		t.Fatal("section data holds no bgp object")
	}
	peers, ok := bgpCfg["peer"].(map[string]any)
	if !ok {
		peers = map[string]any{}
		bgpCfg["peer"] = peers
	}
	peers["other"] = map[string]any{
		"connection":  map[string]any{"remote": map[string]any{"ip": "192.0.2.99"}},
		"description": description,
	}
	data, err := json.Marshal(tree)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return append([]sdk.ConfigSection{{Root: sections[0].Root, Data: string(data)}}, sections[1:]...)
}
