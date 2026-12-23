// Design: docs/architecture/config/apply-ordering.md -- the operation that applies the settings before a network instance
// Related: operation.go -- decomposeSysctl
// Related: config_apply.go -- configApplier, which runs the operation
// Related: config_apply_test.go -- the same applier behind the section apply, and the helpers

package sysctl

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	networkNamed   = `{"network":{"instance":{"red":{"table":"1001","interface":["eth0"]}}}}`
	networkNothing = `{}`

	applyKeySocket = "net.ipv4.raw_l3mdev_accept"
)

// applyInput is the operation of decomposeSysctl for tree, as the engine sends it in transaction t1.
func applyInput(t *testing.T, tree map[string]any) sdk.ConfigOperationApplyInput {
	t.Helper()
	return sdk.ConfigOperationApplyInput{
		TransactionID: "t1",
		Operation: sdk.ConfigOperation{
			Type:   operationApplySettings,
			Params: sdk.ConfigOperationParams{Config: json.RawMessage(jsonText(t, tree))},
		},
	}
}

// VALIDATES: `sysctl` answers one operation with the whole candidate section when a socket
// setting changed and the candidate config has a named network instance, and none otherwise.
// PREVENTS: a commit with no instance that leaves the section apply for no reason, and a
// setting that lets go of its key only after the interface component set the socket values.
// MUTATION: removing the `!changed` return turns "nothing changed" red; removing the
// `!named` return turns "no instance" red; operationApplySettings in place of
// operationApplySettingsLast turns "only the running config has an instance" red;
// removing the root check turns "another root" red.
func TestDecomposeSysctl(t *testing.T) {
	before := settingsTree(map[string]string{applyKeyCookies: "1", applyKeySocket: "1"}, "")
	after := settingsTree(map[string]string{applyKeyCookies: "1"}, "")
	section := diffOf(t, before, after)
	changed := tx.DiffSection{Root: configRoot, Added: section.Added, Removed: section.Removed, Changed: section.Changed}
	for _, tt := range []struct {
		name    string
		root    string
		diff    tx.DiffSection
		network tx.RootSides
		want    sdk.ConfigOperationType
	}{
		{name: "a named instance", root: configRoot, diff: changed, network: tx.RootSides{Active: networkNamed, Candidate: networkNamed}, want: operationApplySettings},
		{name: "an instance that this commit adds", root: configRoot, diff: changed, network: tx.RootSides{Active: networkNothing, Candidate: networkNamed}, want: operationApplySettings},
		{name: "only the running config has an instance", root: configRoot, diff: changed, network: tx.RootSides{Active: networkNamed, Candidate: networkNothing}, want: operationApplySettingsLast},
		{name: "no instance", root: configRoot, diff: changed, network: tx.RootSides{Active: networkNothing, Candidate: networkNothing}},
		{name: "nothing changed", root: configRoot, diff: tx.DiffSection{Root: configRoot}, network: tx.RootSides{Active: networkNamed, Candidate: networkNamed}},
		{name: "another root", root: "interface", diff: changed, network: tx.RootSides{Active: networkNamed, Candidate: networkNamed}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			operations, err := decomposeSysctl(t.Context(), tx.DecomposeRequest{
				Root: tt.root, Diff: tt.diff,
				ActiveRoot: jsonText(t, before), CandidateRoot: jsonText(t, after),
				Further: map[string]tx.RootSides{networkinstance.ConfigRoot: tt.network},
			})
			require.NoError(t, err)
			if tt.want == "" {
				require.Empty(t, operations)
				return
			}
			require.Len(t, operations, 1)
			require.Equal(t, configRoot, operations[0].Root)
			require.Equal(t, configRoot, operations[0].Owner)
			require.Equal(t, tt.want, operations[0].Type)
			require.Equal(t, tx.VerbModify, operations[0].Verb)
			require.JSONEq(t, jsonText(t, after), string(operations[0].Params.Config))
		})
	}
}

// VALIDATES: the settings of a commit that takes the last instance out come after each operation
// of the interface component that ends with the socket values, whatever order they are planned in.
// PREVENTS: an undo of the interface component that runs while the setting still has the key.
// MUTATION: removing a name from interfaceOperations turns its case red.
func TestLastSettingsComeAfterTheInterfaces(t *testing.T) {
	operation := func(root string, kind sdk.ConfigOperationType) tx.ConfigOperation {
		return tx.ConfigOperation{ID: string(kind), Root: root, Owner: root, Type: kind, Verb: tx.VerbModify}
	}
	settings := operation(configRoot, operationApplySettingsLast)
	for _, before := range []sdk.ConfigOperationType{"place-interfaces", "configure-interfaces"} {
		t.Run(string(before), func(t *testing.T) {
			other := operation("interface", before)
			for _, planned := range [][]tx.ConfigOperation{{settings, other}, {other, settings}} {
				graph, err := tx.BuildOperationGraph(planned, tx.ConstraintRules())
				require.NoError(t, err)
				sorted, err := tx.TopologicalSort(graph)
				require.NoError(t, err)
				require.Equal(t, []tx.ConfigOperation{other, settings}, sorted)
			}
		})
	}
}

// VALIDATES: a diff or a `network` section that cannot be read refuses the commit.
// PREVENTS: "no operation" being the answer to an input nobody read.
// MUTATION: returning nil for the error of diffHasKeys, or for the one of
// networkinstance.ParseConfig, in decomposeSysctl.
func TestDecomposeSysctlRefusesUnreadableInput(t *testing.T) {
	for _, tt := range []struct {
		name, changed, network string
	}{
		{name: "diff", changed: "{", network: networkNamed},
		{name: "network", changed: `{"sysctl/setting":{}}`, network: "{"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			operations, err := decomposeSysctl(t.Context(), tx.DecomposeRequest{
				Root:    configRoot,
				Diff:    tx.DiffSection{Root: configRoot, Changed: tt.changed},
				Further: map[string]tx.RootSides{networkinstance.ConfigRoot: {Active: networkNothing, Candidate: tt.network}},
			})
			require.Error(t, err)
			require.Empty(t, operations)
		})
	}
}

// VALIDATES: with a named network instance, only a commit that adds, changes or removes a socket
// setting gets the operation. Every other one stays a section apply, after the interfaces.
// PREVENTS: a commit that creates dum5 and sets a value of dum5 being refused, because the
// settings were applied before the interface was there.
// MUTATION: removing the `!changed` return after instanceSocketsChanged turns "another setting"
// and "the setting of a new interface" red.
func TestOnlyASocketSettingNeedsTheOperation(t *testing.T) {
	const device = "net.ipv4.conf.dum5.rp_filter"
	for _, tt := range []struct {
		name          string
		before, after map[string]string
		want          int
	}{
		{name: "another setting", before: map[string]string{applyKeySocket: "0"}, after: map[string]string{applyKeySocket: "0", applyKeyBacklog: "4096"}},
		{name: "the setting of a new interface", after: map[string]string{device: "1"}},
		{name: "socket setting added", after: map[string]string{applyKeySocket: "0"}, want: 1},
		{name: "socket setting changed", before: map[string]string{applyKeySocket: "1"}, after: map[string]string{applyKeySocket: "0"}, want: 1},
		{name: "socket setting removed", before: map[string]string{applyKeySocket: "1"}, want: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before, after := settingsTree(tt.before, ""), settingsTree(tt.after, "")
			section := diffOf(t, before, after)
			operations, err := decomposeSysctl(t.Context(), tx.DecomposeRequest{
				Root:       configRoot,
				Diff:       tx.DiffSection{Root: configRoot, Added: section.Added, Removed: section.Removed, Changed: section.Changed},
				ActiveRoot: jsonText(t, before), CandidateRoot: jsonText(t, after),
				Further: map[string]tx.RootSides{networkinstance.ConfigRoot: {Active: networkNamed, Candidate: networkNamed}},
			})
			require.NoError(t, err)
			require.Len(t, operations, tt.want)
		})
	}
}

// VALIDATES: a side of the `sysctl` root that is not JSON refuses the commit.
// PREVENTS: a root nobody read counting as one with no socket setting.
// MUTATION: removing the json.Valid check in instanceSocketSettings.
func TestDecomposeSysctlRefusesAnUnreadableRoot(t *testing.T) {
	for _, tt := range []struct {
		name, active, candidate string
	}{
		{name: "active", active: "{", candidate: "{}"},
		{name: "candidate", active: "{}", candidate: "{"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			operations, err := decomposeSysctl(t.Context(), tx.DecomposeRequest{
				Root:       configRoot,
				Diff:       tx.DiffSection{Root: configRoot, Changed: `{"sysctl/setting":{}}`},
				ActiveRoot: tt.active, CandidateRoot: tt.candidate,
				Further: map[string]tx.RootSides{networkinstance.ConfigRoot: {Active: networkNamed, Candidate: networkNamed}},
			})
			require.ErrorIs(t, err, errSysctlConfigJSON)
			require.Empty(t, operations)
		})
	}
}

// VALIDATES: the operation applies the whole section, its rollback gives the settings and the
// profiles back also after the commit step, and a second rollback changes nothing.
// PREVENTS: a reload that fails after `sysctl` committed and keeps the refused settings.
// MUTATION: removing the entry from a.operations in commitOperation, or not storing it in
// applyOperation, leaves 4096 in the kernel.
func TestOperationAppliesAndRollsBack(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), "1"))
	kernelBefore := kernel.kernelValues(t)
	input := applyInput(t, settingsTree(map[string]string{applyKeyBacklog: "4096"}, "2"))
	require.NoError(t, applier.verifyOperation(sdk.ConfigOperationVerifyInput{TransactionID: "t1", Operation: input.Operation}))
	_, err := applier.applyOperation(input)
	require.NoError(t, err)
	require.Equal(t, "4096", kernel.values[applyKeyBacklog])
	require.Equal(t, "0", kernel.values[applyKeyCookies])
	require.Equal(t, "2", profileFilter())
	require.NoError(t, applier.commitOperation(sdk.ConfigOperationCommitInput{TransactionID: "t1"}))

	require.NoError(t, applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "another"}))
	require.Equal(t, "4096", kernel.values[applyKeyBacklog], "the rollback of another transaction")

	require.NoError(t, applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "t1"}))
	require.Equal(t, kernelBefore, kernel.kernelValues(t))
	require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
	require.Equal(t, "1", profileFilter())

	kernel.writes = nil
	require.NoError(t, applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "t1"}))
	require.Empty(t, kernel.writes)
}

// VALIDATES: an operation whose own apply fails puts everything back and keeps no undo.
// PREVENTS: settings of a refused commit that stay, because the engine does not roll back the
// operation that failed.
// MUTATION: in applyCandidate, replacing `undo()` in the failure branch with nil.
func TestFailedOperationUndoesItself(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), "1"))
	kernelBefore := kernel.kernelValues(t)
	kernel.refused[applyKeyCookies+"=0"] = true
	_, err := applier.applyOperation(applyInput(t, settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "0"}, "2")))
	require.ErrorIs(t, err, errTestSysctlWrite)
	require.Equal(t, kernelBefore, kernel.kernelValues(t))
	require.Equal(t, "1", profileFilter())
	require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "t1"}), "no undo is left")
}

// VALIDATES: an accepted transaction drops its undo and no other.
// PREVENTS: an undo of an old commit that a later rollback runs.
// MUTATION: removing the delete in complete lets the rollback write 1024.
func TestCompleteDropsTheUndo(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	_, err := applier.applyOperation(applyInput(t, settingsTree(map[string]string{applyKeyBacklog: "4096"}, "")))
	require.NoError(t, err)

	require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "another", Accepted: true}))
	require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "t1", Accepted: true}))

	require.NoError(t, applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "t1"}))
	require.Equal(t, "4096", kernel.values[applyKeyBacklog])
}

// VALIDATES: the end of a refused transaction runs an undo that no rollback asked for.
// PREVENTS: the settings of a refused commit that stay, because the answer of the operation came
// too late and the engine then sends no rollback.
// MUTATION: returning before undo() in complete leaves 4096.
func TestCompleteRunsTheUndoThatNoRollbackAskedFor(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	_, err := applier.applyOperation(applyInput(t, settingsTree(map[string]string{applyKeyBacklog: "4096"}, "")))
	require.NoError(t, err)
	require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "t1"}))
	require.Equal(t, "1024", kernel.values[applyKeyBacklog])
	require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
}

// VALIDATES: the plugin refuses an operation type it does not declare, and changes nothing.
// PREVENTS: another operation read as "apply this section", with a section it does not carry.
// MUTATION: removing the type check in verifyOperation or in applyOperation.
func TestOperationRefusesAnotherType(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	input := applyInput(t, map[string]any{})
	input.Operation.Type = "add-address"
	require.ErrorIs(t, applier.verifyOperation(sdk.ConfigOperationVerifyInput{Operation: input.Operation}), errSysctlOperation)
	_, err := applier.applyOperation(input)
	require.ErrorIs(t, err, errSysctlOperation)
	require.Empty(t, kernel.writes)
}
