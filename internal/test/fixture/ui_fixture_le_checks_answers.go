// Design: docs/architecture/testing/runner-architecture.md -- semantic UI answer contracts.

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repocompiles "github.com/ze-software/ze/internal/le/repo/compiles"
)

func init() {
	Register("ui/le-checks-answers", uiDriver(runLEChecksAnswers))
}

type leChecksResult struct {
	stdout string
	stderr string
	code   int
}

type leChecksCase struct {
	name string
	args []string
}

func runLEChecksAnswers(ctx context.Context) error {
	root := os.Getenv("ZE_REPO_ROOT")
	if root == "" {
		return leChecksFailf("ZE_REPO_ROOT is not set")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return leChecksFailf("resolving ZE_REPO_ROOT: %v", err)
	}
	here, _, err := temporaryLEFixtureWorkspace("le-checks-answers-")
	if err != nil {
		return leChecksFailf("creating fixture directory: %v", err)
	}
	defer os.RemoveAll(here) //nolint:errcheck // fixture cleanup

	binary, err := nativeLEBinary()
	if err != nil {
		return leChecksFailf("locating native le binary: %v", err)
	}
	buildTree, buildEnv, err := leChecksBuildTree(ctx, here, root)
	if err != nil {
		return err
	}

	runLE := func(env map[string]string, args ...string) (leChecksResult, error) {
		if len(args) != 0 && args[0] == checkRepoCompiles {
			return leChecksRunEnvironment(ctx, buildTree, buildEnv, binary, leArgv(args)...)
		}
		return leChecksRun(ctx, here, env, binary, leArgv(args)...)
	}

	// These are the developer-facing invocations for every ported gate. A clean
	// checkout must pass each one, and these report/check forms must not leak
	// diagnostics to stderr.
	baseline := []leChecksCase{
		{checkConfigClaims, []string{checkConfigClaims}},
		{checkIfaceResolution, []string{checkIfaceResolution}},
		{checkCommandOwnership, []string{checkCommandOwnership}},
		{checkConfigCoercion, []string{checkConfigCoercion, actionCheck}},
		{checkConfigCoercion + " selftest", []string{checkConfigCoercion, actionSelftest}},
		{checkPortDefaults, []string{checkPortDefaults, actionCheck}},
		{checkPortDefaults + " selftest", []string{checkPortDefaults, actionSelftest}},
		{checkCLIGrammar, []string{checkCLIGrammar}},
		{checkFSPersistence, []string{checkFSPersistence, actionCheck}},
		{checkFSPersistence + " selftest", []string{checkFSPersistence, actionSelftest}},
		{checkGoVersion, []string{checkGoVersion, actionCheck}},
		{checkGoVersion + " selftest", []string{checkGoVersion, actionSelftest}},
		{checkPluginBoundary, []string{checkPluginBoundary, actionCheck}},
		{checkPluginBoundary + " selftest", []string{checkPluginBoundary, actionSelftest}},
		{checkPluginBoundary + " roots", []string{checkPluginBoundary, "roots"}},
		{checkYANGLeafMentions + " report", []string{checkYANGLeafMentions, actionReport}},
		{checkYANGLeafMentions + " selftest", []string{checkYANGLeafMentions, actionSelftest}},
		{checkStaticcheckFeatureMatrix + " rows", []string{checkStaticcheckFeatureMatrix, fieldRows}},
		{checkDashStdio, []string{checkDashStdio, actionCheck}},
		{checkDashStdio + " selftest", []string{checkDashStdio, actionSelftest}},
		{checkCIDispatch, []string{checkCIDispatch, actionCheck}},
		{checkCIDispatch + " selftest", []string{checkCIDispatch, actionSelftest}},
		{checkRepoCompiles + " selftest", []string{checkRepoCompiles, actionSelftest}},
		{checkTestSensitivity + " report", []string{checkTestSensitivity, actionReport}},
		{checkTestSensitivity + " selftest", []string{checkTestSensitivity, actionSelftest}},
	}
	for _, tc := range baseline {
		got, err := runLE(nil, tc.args...)
		if err != nil {
			return err
		}
		if got.code != 0 {
			return leChecksFailf("%s: this checkout does not pass the gate (exit %d): %s%s", tc.name, got.code, got.stdout, got.stderr)
		}
		if got.stderr != "" {
			return leChecksFailf("%s: the command wrote to stderr: %q", tc.name, got.stderr)
		}
	}

	// A config-claims report is one document containing two row sets.
	claimsResult, err := runLE(nil, "config claims", "|", renderJSON)
	if err != nil {
		return err
	}
	if claimsResult.code != 0 {
		return leChecksFailf("`le config claims | json` exited %d: %s", claimsResult.code, claimsResult.stderr)
	}
	claimsValue, err := leChecksJSON(claimsResult.stdout)
	if err != nil {
		return leChecksFailf("`le config claims | json` did not answer JSON: %v\n%s", err, leChecksPrefix(claimsResult.stdout, 400))
	}
	claims, err := leChecksObject(claimsValue, "the claim report")
	if err != nil {
		return err
	}
	if err := leChecksRequireKeys(claims, "the claim report", "roots", "claims", "allowlisted", "findings"); err != nil {
		return err
	}
	roots, err := leChecksInteger(claims["roots"], "claim roots")
	if err != nil {
		return err
	}
	if roots < 25 {
		return leChecksFailf("the gate enumerated %d config roots", roots)
	}
	claimCount, err := leChecksInteger(claims["claims"], "claims")
	if err != nil {
		return err
	}
	if claimCount < 50 {
		return leChecksFailf("the gate enumerated %d claims", claimCount)
	}
	if !leChecksNilOrEmptyRows(claims["findings"]) {
		return leChecksFailf("the gate reported findings: %#v", claims["findings"])
	}

	counted, err := runLE(nil, "config claims", "|", "count")
	if err != nil {
		return err
	}
	// A pipe refusal is a usage error (D-Q8): 2.
	if counted.code != 2 {
		return leChecksFailf("`le config claims | count` exited %d, want the usage refusal 2", counted.code)
	}
	if !strings.Contains(counted.stderr, "count") {
		return leChecksFailf("the refusal does not name the operator: %q", counted.stderr)
	}
	yaml, err := runLE(nil, "config claims", "|", "yaml")
	if err != nil {
		return err
	}
	if yaml.code != 0 {
		return leChecksFailf("`le config claims | yaml` was refused: %s", yaml.stderr)
	}

	// Gates whose complete answer is a row set accept row operators.
	for _, command := range []string{checkIfaceResolution, checkCommandOwnership} {
		rowsResult, err := runLE(nil, command, "|", renderJSON)
		if err != nil {
			return err
		}
		if rowsResult.code != 0 {
			return leChecksFailf("`le %s | json` exited %d", command, rowsResult.code)
		}
		rowsValue, err := leChecksJSON(rowsResult.stdout)
		if err != nil {
			return leChecksFailf("`le %s | json` answered invalid JSON: %v", command, err)
		}
		if !leChecksNilOrEmptyRows(rowsValue) {
			return leChecksFailf("`le %s | json` answered %q over a clean checkout", command, rowsResult.stdout)
		}
		countResult, err := runLE(nil, command, "|", "count")
		if err != nil {
			return err
		}
		if countResult.code != 0 || strings.TrimSpace(countResult.stdout) != "0" {
			return leChecksFailf("`le %s | count` exited %d and answered %q, want 0", command, countResult.code, countResult.stdout)
		}
	}

	portCases, err := runLE(nil, checkPortDefaults, "selftest", "|", renderJSON)
	if err != nil {
		return err
	}
	if portCases.code != 0 {
		return leChecksFailf("`le config ports selftest | json` exited %d", portCases.code)
	}
	portRows, err := leChecksPassedRows(portCases.stdout, checkPortDefaults)
	if err != nil {
		return err
	}
	portCount, err := runLE(nil, checkPortDefaults, "selftest", "|", "count")
	if err != nil {
		return err
	}
	if portCount.code != 0 {
		return leChecksFailf("`le config ports selftest | count` exited %d: %s", portCount.code, portCount.stderr)
	}
	if strings.TrimSpace(portCount.stdout) != strconv.Itoa(portRows) {
		return leChecksFailf("`le config ports selftest | count` answered %q, want %d JSON rows", portCount.stdout, portRows)
	}

	listing, err := runLE(nil, "config coercion")
	if err != nil {
		return err
	}
	if listing.code != 0 {
		return leChecksFailf("`le config coercion` exited %d", listing.code)
	}
	for _, word := range []string{actionCheck, actionSelftest, fieldChecks} {
		if !strings.Contains(listing.stdout, word) {
			return leChecksFailf("the listing does not carry %q:\n%s", word, listing.stdout)
		}
	}

	// The feature scope is handed to a fresh process through a file. The gate
	// must narrow the matrix to four rows and announce that narrowing on stderr.
	scopePath := filepath.Join(here, "scope-tags")
	if leChecksPathWithin(root, scopePath) {
		return leChecksFailf("the scope file %q is inside the checkout", scopePath)
	}
	const scopeContents = "ze_web\nze_ssh\n"
	if err := os.WriteFile(scopePath, []byte(scopeContents), 0o600); err != nil {
		return leChecksFailf("writing the feature scope: %v", err)
	}
	writtenScope, err := os.ReadFile(scopePath) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return leChecksFailf("reading back the feature scope: %v", err)
	}
	if string(writtenScope) != scopeContents {
		return leChecksFailf("the feature scope changed on disk: %q", writtenScope)
	}
	scopeEnv := map[string]string{"ZE_VERIFY_SCOPE_TAGS": scopePath}
	scoped, err := runLE(scopeEnv, checkStaticcheckFeatureMatrix, "rows")
	if err != nil {
		return err
	}
	if scoped.code != 0 {
		return leChecksFailf("the scoped matrix exited %d: %s", scoped.code, scoped.stderr)
	}
	if scoped.stdout == "" {
		return leChecksFailf("the scoped matrix wrote no report")
	}
	if !strings.Contains(scoped.stderr, "4 of") {
		return leChecksFailf("the scoped run judged every row, so the variable never reached it: %q", scoped.stderr)
	}
	scopedJSON, err := runLE(scopeEnv, checkStaticcheckFeatureMatrix, "rows", "|", renderJSON)
	if err != nil {
		return err
	}
	if scopedJSON.code != 0 {
		return leChecksFailf("the scoped JSON matrix exited %d: %s", scopedJSON.code, scopedJSON.stderr)
	}
	scopedValue, err := leChecksJSON(scopedJSON.stdout)
	if err != nil {
		return leChecksFailf("the scoped matrix did not answer JSON: %v", err)
	}
	scopedRows, ok := scopedValue.([]any)
	if !ok || len(scopedRows) != 4 {
		return leChecksFailf("the scoped matrix answered %#v, want four rows", scopedValue)
	}

	// cli grammar is a three-row-set document: row operators are refused while
	// any-shape rendering remains available.
	grammarCount, err := runLE(nil, checkCLIGrammar, "|", "count")
	if err != nil {
		return err
	}
	// A pipe refusal is a usage error (D-Q8): 2.
	if grammarCount.code != 2 {
		return leChecksFailf("`le cli grammar | count` exited %d, want the usage refusal 2", grammarCount.code)
	}
	if !strings.Contains(grammarCount.stderr, "count") {
		return leChecksFailf("the refusal does not name the operator: %q", grammarCount.stderr)
	}
	grammarResult, err := runLE(nil, checkCLIGrammar, "|", renderJSON)
	if err != nil {
		return err
	}
	if grammarResult.code != 0 {
		return leChecksFailf("`le cli grammar | json` exited %d", grammarResult.code)
	}
	grammarValue, err := leChecksJSON(grammarResult.stdout)
	if err != nil {
		return leChecksFailf("`le cli grammar | json` answered invalid JSON: %v", err)
	}
	grammar, err := leChecksObject(grammarValue, "the grammar report")
	if err != nil {
		return err
	}
	if err := leChecksRequireKeys(grammar, "the grammar report", "findings", "flag-in-yang", "demo-launch", "commands-checked", "roots-checked", "demo-scripts-checked", "valid"); err != nil {
		return err
	}
	valid, ok := grammar["valid"].(bool)
	if !ok || !valid {
		return leChecksFailf("this checkout fails the grammar gate: %#v", grammar)
	}
	for _, key := range []string{"commands-checked", "roots-checked", "demo-scripts-checked"} {
		population, err := leChecksInteger(grammar[key], key)
		if err != nil {
			return err
		}
		if population <= 0 {
			return leChecksFailf("the gate read no %s: a population it never walked", key)
		}
	}

	for _, tc := range []leChecksCase{
		{checkFSPersistence + " check", []string{checkFSPersistence, actionCheck}},
		{checkPluginBoundary + " check", []string{checkPluginBoundary, actionCheck}},
		{checkDashStdio + " check", []string{checkDashStdio, actionCheck}},
	} {
		rowsResult, err := runLE(nil, append(append([]string{}, tc.args...), "|", renderJSON)...)
		if err != nil {
			return err
		}
		if rowsResult.code != 0 {
			return leChecksFailf("`%s | json` exited %d", tc.name, rowsResult.code)
		}
		rowsValue, err := leChecksJSON(rowsResult.stdout)
		if err != nil {
			return leChecksFailf("`%s | json` answered invalid JSON: %v", tc.name, err)
		}
		if !leChecksNilOrEmptyRows(rowsValue) {
			return leChecksFailf("`%s | json` answered %q over a clean checkout", tc.name, rowsResult.stdout)
		}
		countArgs := append(append([]string{}, tc.args...), "|", "count")
		countResult, err := runLE(nil, countArgs...)
		if err != nil {
			return err
		}
		if countResult.code != 0 || strings.TrimSpace(countResult.stdout) != "0" {
			return leChecksFailf("`%s | count` exited %d and answered %q, want 0", tc.name, countResult.code, countResult.stdout)
		}
	}

	dispatchResult, err := runLE(nil, checkCIDispatch, "check", "|", renderJSON)
	if err != nil {
		return err
	}
	if dispatchResult.code != 0 {
		return leChecksFailf("`le cli dispatch check | json` exited %d", dispatchResult.code)
	}
	dispatchValue, err := leChecksJSON(dispatchResult.stdout)
	if err != nil {
		return leChecksFailf("the dispatch report did not answer JSON: %v", err)
	}
	dispatch, err := leChecksObject(dispatchValue, "the dispatch report")
	if err != nil {
		return err
	}
	if err := leChecksRequireKeys(dispatch, "the dispatch report", "schema-version", "commands-known", "emitters-checked", "pass-through", "findings"); err != nil {
		return err
	}
	commandsKnown, err := leChecksInteger(dispatch["commands-known"], "commands-known")
	if err != nil {
		return err
	}
	emittersChecked, err := leChecksInteger(dispatch["emitters-checked"], "emitters-checked")
	if err != nil {
		return err
	}
	if commandsKnown <= 100 || emittersChecked <= 50 {
		return leChecksFailf("the gate saw %d commands and %d emitters", commandsKnown, emittersChecked)
	}

	leafResult, err := runLE(nil, "config unread-leaves", "report", "|", renderJSON)
	if err != nil {
		return err
	}
	if leafResult.code != 0 {
		return leChecksFailf("`le config unread-leaves report | json` exited %d: %s", leafResult.code, leafResult.stderr)
	}
	leafValue, err := leChecksJSON(leafResult.stdout)
	if err != nil {
		return leChecksFailf("the leaf report did not answer JSON: %v", err)
	}
	mentions, err := leChecksObject(leafValue, "the leaf report")
	if err != nil {
		return err
	}
	if err := leChecksRequireKeys(mentions, "the leaf report", "modules", "leaves", "findings"); err != nil {
		return err
	}
	modules, err := leChecksInteger(mentions["modules"], "modules")
	if err != nil {
		return err
	}
	leaves, err := leChecksInteger(mentions["leaves"], "leaves")
	if err != nil {
		return err
	}
	if modules <= 0 || leaves <= 0 {
		return leChecksFailf("the report read %d modules and %d leaves", modules, leaves)
	}

	// The sensitivity check's verdict is stdout. Its independently captured
	// stderr is reserved for the ratchet notice.
	sensitivityCheck, err := runLE(nil, checkTestSensitivity, actionCheck)
	if err != nil {
		return err
	}
	if sensitivityCheck.code != 0 {
		return leChecksFailf("`le test sensitivity check` exited %d: %s%s", sensitivityCheck.code, sensitivityCheck.stdout, sensitivityCheck.stderr)
	}
	if strings.TrimSpace(sensitivityCheck.stdout) == "" {
		return leChecksFailf("`le test sensitivity check` wrote no verdict to stdout")
	}

	trackedResult, err := runLE(nil, checkTestSensitivity, "tracked", "|", renderJSON)
	if err != nil {
		return err
	}
	if trackedResult.code != 0 {
		return leChecksFailf("`le test sensitivity tracked | json` exited %d: %s", trackedResult.code, trackedResult.stderr)
	}
	trackedValue, err := leChecksJSON(trackedResult.stdout)
	if err != nil {
		return leChecksFailf("the tracked-population document did not answer JSON: %v", err)
	}
	tracked, err := leChecksObject(trackedValue, "the tracked-population document")
	if err != nil {
		return err
	}
	filesScanned, err := leChecksInteger(tracked["files-scanned"], "files-scanned")
	if err != nil {
		return err
	}
	testsScanned, err := leChecksInteger(tracked["tests-scanned"], "tests-scanned")
	if err != nil {
		return err
	}
	if filesScanned <= 100 || testsScanned <= 100 {
		return leChecksFailf("the tracked scan read %d files and %d tests", filesScanned, testsScanned)
	}

	compilesResult, err := runLE(nil, checkRepoCompiles, "check")
	if err != nil {
		return err
	}
	if compilesResult.code != 0 {
		return leChecksFailf("the commit does not compile: %s%s", compilesResult.stdout, compilesResult.stderr)
	}
	if strings.TrimSpace(compilesResult.stdout) == "" {
		return leChecksFailf("the compiles check wrote no report")
	}
	if !leChecksHasElapsedColumn(compilesResult.stdout) {
		return leChecksFailf("the compiles report has no elapsed-time column:\n%s", compilesResult.stdout)
	}

	matrixResult, err := runLE(nil, checkRepoCompiles, "matrix", "|", renderJSON)
	if err != nil {
		return err
	}
	if matrixResult.code != 0 {
		return leChecksFailf("the compiles matrix exited %d: %s", matrixResult.code, matrixResult.stderr)
	}
	matrixValue, err := leChecksJSON(matrixResult.stdout)
	if err != nil {
		return leChecksFailf("the compiles matrix did not answer JSON: %v", err)
	}
	flavors, ok := matrixValue.([]any)
	if !ok || len(flavors) == 0 {
		return leChecksFailf("the compiles matrix answered %#v, want flavor rows", matrixValue)
	}
	seenFlavors := make(map[string]struct{}, len(flavors))
	for i, value := range flavors {
		flavor, err := leChecksObject(value, fmt.Sprintf("compiles flavor %d", i))
		if err != nil {
			return err
		}
		if err := leChecksRequireKeys(flavor, "compiles flavor "+strconv.Itoa(i), fieldName, "tags", "anchor-files"); err != nil {
			return err
		}
		name, ok := flavor[fieldName].(string)
		if !ok || name == "" {
			return leChecksFailf("compiles flavor %d has invalid name %#v", i, flavor[fieldName])
		}
		if _, duplicate := seenFlavors[name]; duplicate {
			return leChecksFailf("the compiles matrix repeats flavor %q", name)
		}
		seenFlavors[name] = struct{}{}
		if _, ok := flavor["tags"].([]any); !ok {
			return leChecksFailf("flavor %q has invalid tags %#v", name, flavor["tags"])
		}
		if _, ok := flavor["anchor-files"].([]any); !ok {
			return leChecksFailf("flavor %q has invalid anchor-files %#v", name, flavor["anchor-files"])
		}
		if !strings.Contains(compilesResult.stdout, name) {
			return leChecksFailf("the compiles page does not name matrix flavor %q", name)
		}
	}

	staticMatrixResult, err := runLE(nil, checkStaticcheckFeatureMatrix, "rows", "|", renderJSON)
	if err != nil {
		return err
	}
	if staticMatrixResult.code != 0 {
		return leChecksFailf("`le go staticcheck rows | json` exited %d", staticMatrixResult.code)
	}
	staticMatrixValue, err := leChecksJSON(staticMatrixResult.stdout)
	if err != nil {
		return leChecksFailf("the staticcheck matrix did not answer JSON: %v", err)
	}
	combinations, ok := staticMatrixValue.([]any)
	if !ok || len(combinations) < 3 {
		return leChecksFailf("the matrix answered %#v, want a row per feature plus the two shipped combinations", staticMatrixValue)
	}
	first, err := leChecksObject(combinations[0], "the first staticcheck matrix row")
	if err != nil {
		return err
	}
	second, err := leChecksObject(combinations[1], "the second staticcheck matrix row")
	if err != nil {
		return err
	}
	if first[fieldName] != "all_features" {
		return leChecksFailf("the first two rows are %q and %q", first[fieldName], second[fieldName])
	}
	if second[fieldName] != "core_only" {
		return leChecksFailf("the first two rows are %q and %q", first[fieldName], second[fieldName])
	}

	// Case populations grow independently of the row-answer contract.
	for _, command := range []string{
		checkFSPersistence, checkPluginBoundary, checkYANGLeafMentions,
		checkPortDefaults, checkDashStdio, checkCIDispatch, checkRepoCompiles,
		checkTestSensitivity,
	} {
		answered, err := runLE(nil, command, "selftest", "|", renderJSON)
		if err != nil {
			return err
		}
		if answered.code != 0 {
			return leChecksFailf("`le %s selftest | json` exited %d", command, answered.code)
		}
		rows, err := leChecksPassedRows(answered.stdout, command)
		if err != nil {
			return err
		}
		counted, err := runLE(nil, command, "selftest", "|", "count")
		if err != nil {
			return err
		}
		if counted.code != 0 {
			return leChecksFailf("`le %s selftest | count` exited %d: %s", command, counted.code, counted.stderr)
		}
		if strings.TrimSpace(counted.stdout) != strconv.Itoa(rows) {
			return leChecksFailf("`le %s selftest | count` answered %q, want %d JSON rows", command, counted.stdout, rows)
		}
	}

	refused, err := runLE(nil, checkCLIGrammar, "internal")
	if err != nil {
		return err
	}
	// `cli grammar` is an area whose one action is check, so a stray word is
	// an unknown action: a usage refusal, exit 2, that names the actions.
	if refused.code != 2 {
		return leChecksFailf("`le cli grammar internal` exited %d, want the usage refusal 2", refused.code)
	}
	if !strings.Contains(refused.stderr, "no such action in cli grammar: internal") {
		return leChecksFailf("the refusal does not say why: %q", refused.stderr)
	}

	for _, command := range []string{
		checkConfigCoercion,
		checkFSPersistence,
		checkPluginBoundary,
		checkYANGLeafMentions,
		checkStaticcheckFeatureMatrix,
		checkDashStdio,
		checkCIDispatch,
		checkRepoCompiles,
		checkTestSensitivity,
	} {
		unknown, err := runLE(nil, command, "nonesuch")
		if err != nil {
			return err
		}
		if unknown.code != 2 {
			return leChecksFailf("an unknown action of %s answered %d, want 2", command, unknown.code)
		}
	}

	help, err := runLE(nil)
	if err != nil {
		return err
	}
	helpText := help.stdout + help.stderr
	for _, command := range []string{
		checkConfigClaims,
		checkIfaceResolution,
		checkCommandOwnership,
		checkConfigCoercion,
		checkPortDefaults,
		checkCLIGrammar,
		checkFSPersistence,
		checkPluginBoundary,
		checkYANGLeafMentions,
		checkStaticcheckFeatureMatrix,
		checkDashStdio,
		checkCIDispatch,
		checkRepoCompiles,
		checkTestSensitivity,
	} {
		if !strings.Contains(helpText, command) {
			return leChecksFailf("`le` does not list %q in its help", command)
		}
	}

	fmt.Println("OK")
	return nil
}

// leChecksBuildTree exercises the real archive/build matrix on owned inputs.
// The default package floor is a public non-vacuity guard, not a snapshot of
// this checkout. Keep it intact and supply that many buildable packages.
func leChecksBuildTree(ctx context.Context, parent, checkout string) (string, []string, error) {
	root := filepath.Join(parent, "compiles")
	files := map[string]string{
		fileGoMod:                            "module fixture.invalid/compiles\n\ngo 1.26\n",
		fileFeatureGates:                     "ze_probe\tinternal/p0\n",
		fileZeMain:                           contentEmptyMain,
		"cmd/ze/ze_core_dispatch.go":         "//go:build ze_core\n\npackage main\n",
		"cmd/ze/setup_features_distro.go":    "//go:build ze_distro\n\npackage main\n",
		"cmd/ze/setup_features_appliance.go": "//go:build ze_appliance\n\npackage main\n",
		"cmd/ze/setup_dispatch.go":           "//go:build ze_setup && !ze_core\n\npackage main\n",
		"cmd/ze/setup_features_setup.go":     "//go:build ze_setup\n\npackage main\n",
		"cmd/ze-installer/main.go":           contentEmptyMain,
	}
	// The two command packages count too: land exactly on the real floor.
	for i := range repocompiles.DefaultPackageFloor - 2 {
		files[fmt.Sprintf("internal/p%d/package.go", i)] = "package fixture\n\nconst Value = 1\n"
	}
	for relative, body := range files {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return "", nil, leChecksFailf("create build fixture directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return "", nil, leChecksFailf("write build fixture %s: %v", relative, err)
		}
	}
	baseEnv := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			baseEnv = append(baseEnv, entry)
		}
	}
	childEnv := childEnvironment(baseEnv, map[string]string{
		envRepoRoot:           root,
		envGoCache:            gotoolchain.GoCache(checkout),
		envGitConfigGlobal:    os.DevNull,
		envGitConfigSystem:    "1",
		envGitAuthorName:      gitFixtureName,
		envGitAuthorEmail:     gitFixtureEmail,
		envGitCommitName:      gitFixtureName,
		envGitCommitEmail:     gitFixtureEmail,
		envGitAuthorDate:      gitFixtureTimestamp,
		envGitCommitDate:      gitFixtureTimestamp,
		repocompiles.RevKey:   "HEAD",
		repocompiles.FloorKey: strconv.Itoa(repocompiles.DefaultPackageFloor),
		repocompiles.KeepKey:  valueFalse,
	})
	for _, args := range [][]string{
		{argInit, argQuiet, gitInitNoTemplate, gitInitFixtureBranch},
		{argAdd, "--", "."},
		{"-c", "core.hooksPath=" + os.DevNull, "-c", gitCommitNoSign, argCommit, argQuiet, "-m", "Build fixture"},
	} {
		result, err := leChecksRunEnvironment(ctx, root, childEnv, "git", args...)
		if err != nil {
			return "", nil, err
		}
		if result.code != 0 {
			return "", nil, leChecksFailf("git %v exited %d: %s%s", args, result.code, result.stdout, result.stderr)
		}
	}
	return root, childEnv, nil
}

func leChecksRun(ctx context.Context, dir string, overrides map[string]string, program string, args ...string) (leChecksResult, error) {
	return leChecksRunEnvironment(ctx, dir, leChecksEnvironment(overrides), program, args...)
}

func leChecksRunEnvironment(ctx context.Context, dir string, childEnv []string, program string, args ...string) (leChecksResult, error) {
	if err := ctx.Err(); err != nil {
		return leChecksResult{}, leChecksFailf("fixture context ended before %q ran: %v", program, err)
	}
	cmd := exec.CommandContext(ctx, program, args...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Dir = dir
	cmd.Env = childEnv
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := leChecksResult{stdout: stdout.String(), stderr: stderr.String()}
	if err == nil {
		return result, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		result.code = exitErr.ExitCode()
		return result, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, leChecksFailf("%q was interrupted: %v", program, ctxErr)
	}
	return result, leChecksFailf("starting %q: %v", program, err)
}

func leChecksEnvironment(overrides map[string]string) []string {
	return childEnvironment(os.Environ(), overrides)
}

func leChecksJSON(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("more than one JSON value")
		}
		return nil, fmt.Errorf("trailing data: %w", err)
	}
	return value, nil
}

func leChecksObject(value any, description string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, leChecksFailf("%s answered %#v, want an object", description, value)
	}
	return object, nil
}

func leChecksRequireKeys(object map[string]any, description string, required ...string) error {
	for _, key := range required {
		if _, exists := object[key]; !exists {
			keys := make([]string, 0, len(object))
			for existing := range object {
				keys = append(keys, existing)
			}
			slices.Sort(keys)
			return leChecksFailf("%s answered no %q key: %v", description, key, keys)
		}
	}
	return nil
}

func leChecksInteger(value any, description string) (int, error) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, leChecksFailf("%s is %#v, want an integer", description, value)
	}
	integer, err := strconv.Atoi(number.String())
	if err != nil {
		return 0, leChecksFailf("%s is %q, want an integer", description, number.String())
	}
	return integer, nil
}

func leChecksNilOrEmptyRows(value any) bool {
	if value == nil {
		return true
	}
	rows, ok := value.([]any)
	return ok && len(rows) == 0
}

func leChecksPassedRows(text, command string) (int, error) {
	value, err := leChecksJSON(text)
	if err != nil {
		return 0, leChecksFailf("`le %s selftest | json` answered invalid JSON: %v", command, err)
	}
	rows, ok := value.([]any)
	if !ok {
		return 0, leChecksFailf("`le %s selftest` answered %#v, want case rows", command, value)
	}
	if len(rows) == 0 {
		return 0, leChecksFailf("`le %s selftest` answered no cases", command)
	}
	seen := make(map[string]bool, len(rows))
	for i, value := range rows {
		row, ok := value.(map[string]any)
		if !ok {
			return 0, leChecksFailf("%s selftest row %d is %#v, want an object", command, i, value)
		}
		name, ok := row["case"].(string)
		if !ok {
			return 0, leChecksFailf("%s selftest row %d has no case name: %#v", command, i, row)
		}
		if strings.TrimSpace(name) == "" {
			return 0, leChecksFailf("%s selftest row %d has an empty case name", command, i)
		}
		if seen[name] {
			return 0, leChecksFailf("%s selftest repeated case %q", command, name)
		}
		seen[name] = true
		passed, ok := row["passed"].(bool)
		if !ok {
			return 0, leChecksFailf("%s selftest case %q has no boolean verdict", command, name)
		}
		if !passed {
			return 0, leChecksFailf("a %s selftest case failed: %#v", command, row)
		}
	}
	return len(rows), nil
}

func leChecksHasElapsedColumn(page string) bool {
	for i := 0; i+4 <= len(page); i++ {
		if page[i] < '0' || page[i] > '9' {
			continue
		}
		j := i
		for j < len(page) && page[j] >= '0' && page[j] <= '9' {
			j++
		}
		if j >= len(page) || page[j] != '.' {
			continue
		}
		j++
		if j >= len(page) || page[j] < '0' || page[j] > '9' {
			continue
		}
		j++
		if j < len(page) && page[j] == 's' && i > 0 && (page[i-1] == ' ' || page[i-1] == '\t') {
			return true
		}
	}
	return false
}

func leChecksPathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func leChecksPrefix(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

func leChecksFailf(format string, args ...any) error {
	return fmt.Errorf("FAIL: "+format, args...)
}
