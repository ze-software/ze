// Design: docs/architecture/core-design.md -- native precommit verification stages
//
// fleetweb.go implements the `le test functional fleet-web` action: builds
// isolated sample (`ze_fleet_ui,ze_fleet_ui_sample`) and real (`ze_fleet_ui`)
// ze binaries alongside le, runs each build's browser suite (`le test web -v
// -p fleet-`), and runs the shared narrow-window and keyboard integration test.

package testfunctional

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	fleetWebVerb   = "fleet-web"
	fleetWebAction = "functional/fleet-web"
	goTestRunFlag  = "-run"

	fleetUITag          = "ze_fleet_ui"
	fleetUISampleTag    = "ze_fleet_ui_sample"
	fleetNarrowTest     = "TestFleetPagesNarrowAndKeyboard"
	fleetNarrowPkg      = "./internal/component/web/testing"
	fleetNarrowTags     = "integration " + fleetUITag + " " + fleetUISampleTag
	fleetWebStageSamp   = "sample-web"
	fleetWebStageNK     = "sample-narrow-keyboard"
	fleetWebStageReal   = "real-web"
	fleetWebStageRealGo = "real-hub-go"
	fleetHubGoPkg       = "./cmd/ze/hub"
	fleetHubGoRun       = "^(TestFleet|TestDevicesCard|TestTreeView|TestBuildTag_FleetUI_Present)"
)

var fleetWebScopePrefixes = []string{
	"./internal/component/web",
	"./internal/component/managed",
	"./internal/plugins/hub",
	"./cmd/ze/hub",
	"./test/web",
}

type fleetWebRunner = exaBGPRunner

type fleetWebReport struct {
	Action    string              `json:"action"`
	Root      string              `json:"root"`
	Skipped   bool                `json:"skipped,omitempty"`
	Reason    string              `json:"reason,omitempty"`
	Artifacts []string            `json:"artifacts"`
	Children  []ExaBGPChildResult `json:"children"`
	Cleanup   []ExaBGPCleanup     `json:"cleanup,omitempty"`
	Error     string              `json:"error,omitempty"`
	Code      int                 `json:"code"`
}

// Text reports skip status, pass summary, or failing stage with concrete case
// names and copy-pasteable rerun commands.
func (r fleetWebReport) Text() string {
	var tb textbuf.Buffer
	action := r.Action
	if action == "" {
		action = fleetWebAction
	}
	if r.Skipped {
		return tb.Str(action).Str(": skipped (").Str(r.Reason).Str(")\n").String()
	}
	if r.Error != "" {
		tb.Str(action).Str(": ").Str(r.Error).Byte('\n')
	}
	failed := tb.Len() != 0
	for index := range r.Children {
		child := &r.Children[index]
		if child.Code == 0 {
			continue
		}
		failed = true
		tb.Str(action).Str(": stage ").Str(child.Stage).Str(" exited ").Int(int64(child.Code))
		if child.Error != "" {
			tb.Str(": ").Str(child.Error)
		}
		tb.Byte('\n')
		appendFleetWebFailureReruns(&tb, child)
	}
	for index := range r.Cleanup {
		clean := &r.Cleanup[index]
		if clean.Error != "" {
			failed = true
			tb.Str(action).Str(": cleanup of ").Str(clean.Path).Str(" failed: ").Str(clean.Error).Byte('\n')
		}
	}
	if failed {
		tb.Str("rerun: ./le test functional fleet-web\n")
		return tb.String()
	}
	return tb.Str(action).Str(": ").Int(int64(len(r.Children))).Str(" children passed\n").String()
}

func appendFleetWebFailureReruns(tb *textbuf.Buffer, child *ExaBGPChildResult) {
	if child.Stage == fleetWebStageNK {
		tb.Str("  failed case: ").Str(fleetNarrowTest).Byte('\n')
		tb.Str("  rerun case: go test -tags '").Str(fleetNarrowTags).Str("' ").
			Str(fleetNarrowPkg).Str(" -run ").Str(fleetNarrowTest).Byte('\n')
		return
	}
	if child.Stage == fleetWebStageRealGo {
		appendFleetHubGoFailureReruns(tb, child)
		return
	}
	var tags string
	switch child.Stage {
	case fleetWebStageSamp:
		tags = fleetUITag + "," + fleetUISampleTag
	case fleetWebStageReal:
		tags = fleetUITag
	default:
		return
	}
	cases := extractFailedWebCases(child.Stdout + "\n" + child.Stderr)
	if len(cases) == 0 {
		tb.Str("  rerun suite: env ZE_TAGS=").Str(tags).Str(" ./le test web -v -p fleet-\n")
		return
	}
	for _, wbPath := range cases {
		stem := strings.TrimSuffix(filepath.Base(wbPath), ".wb")
		tb.Str("  failed case: ").Str(wbPath).Byte('\n')
		tb.Str("  rerun case: env ZE_TAGS=").Str(tags).Str(" ./le test web -v -p ").Str(stem).Byte('\n')
	}
}

func appendFleetHubGoFailureReruns(tb *textbuf.Buffer, child *ExaBGPChildResult) {
	tags := commandFlagValue(child.Command, goTagsFlag)
	if tags == "" {
		tags = fleetCoreTag + " ze_web " + fleetUITag
	}
	tests := extractFailedGoTests(child.Stdout + "\n" + child.Stderr)
	if len(tests) == 0 {
		tb.Str("  rerun suite: ./le job run label fleet-hub-go command go test -race -tags '").
			Str(tags).Str("' ").Str(fleetHubGoPkg).Str(" -run '").Str(fleetHubGoRun).Str("'\n")
		return
	}
	for _, name := range tests {
		tb.Str("  failed case: ").Str(name).Byte('\n')
		tb.Str("  rerun case: ./le job run label fleet-hub-go command go test -race -tags '").
			Str(tags).Str("' ").Str(fleetHubGoPkg).Str(" -run '^").Str(name).Str("$'\n")
	}
}

func commandFlagValue(args []string, flag string) string {
	for idx := 0; idx+1 < len(args); idx++ {
		if args[idx] == flag {
			return args[idx+1]
		}
	}
	return ""
}

func extractFailedGoTests(output string) []string {
	const prefix = "--- FAIL: "
	var out []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, prefix) {
			continue
		}
		fields := strings.Fields(trimmed[len(prefix):])
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func extractFailedWebCases(output string) []string {
	var out []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(output, "\n") {
		if !isFailedWebLine(line) {
			continue
		}
		for token := range strings.FieldsSeq(stripANSISequences(line)) {
			trimmed := strings.Trim(token, `"'(),[]{}:;`)
			if trimmed == "" {
				continue
			}
			if !strings.HasSuffix(trimmed, ".wb") {
				continue
			}
			idx := strings.Index(trimmed, "test/web/")
			if idx < 0 {
				continue
			}
			rel := trimmed[idx:]
			if !seen[rel] {
				seen[rel] = true
				out = append(out, rel)
			}
		}
	}
	return out
}

func isFailedWebLine(line string) bool {
	clean := stripANSISequences(line)
	if strings.Contains(clean, `"status":"fail"`) {
		return true
	}
	for token := range strings.FieldsSeq(clean) {
		if token == "FAIL" {
			return true
		}
		if token == "TIME" {
			return true
		}
	}
	return false
}

func stripANSISequences(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var tb textbuf.Buffer
	i := 0
	for i < len(s) {
		if s[i] != '\x1b' {
			tb.Byte(s[i])
			i++
			continue
		}
		i++
		if i < len(s) && s[i] == '[' {
			i++
			for i < len(s) {
				c := s[i]
				i++
				if c < '@' {
					continue
				}
				if c <= '~' {
					break
				}
			}
		}
	}
	return tb.String()
}

type fleetWebScopeDecision struct {
	Run     bool
	Widened bool
	Reason  string
}

func widenFleetWeb(reason string) fleetWebScopeDecision {
	gaterun.Note("fleet-web: " + reason + ", so the stage runs")
	return fleetWebScopeDecision{Run: true, Widened: true, Reason: reason}
}

func fleetWebInScope(root string) fleetWebScopeDecision {
	scopeFile := strings.TrimSpace(env.Get(repochanged.ScopeFileKey))
	scopeTagsFile := strings.TrimSpace(env.Get(repochanged.ScopeTagsKey))
	if scopeFile == "" && scopeTagsFile == "" {
		return fleetWebScopeDecision{Run: true, Reason: "direct fleet-web run"}
	}

	if scopeTagsFile != "" {
		tags, err := readFleetScopeTags(scopeTagsFile)
		if err != nil {
			return widenFleetWeb("published tag scope unavailable: " + err.Error())
		}
		if slices.Contains(tags, fleetUITag) {
			return fleetWebScopeDecision{Run: true, Reason: "change set reaches fleet feature tags"}
		}
		if slices.Contains(tags, fleetUISampleTag) {
			return fleetWebScopeDecision{Run: true, Reason: "change set reaches fleet feature tags"}
		}
	}

	report, code := repochanged.Packages(root)
	if code != 0 {
		return widenFleetWeb("package scope unavailable")
	}
	if report.Widened {
		return widenFleetWeb("wide package scope")
	}
	if slices.Contains(report.Packages, "./...") {
		return widenFleetWeb("wide package scope")
	}
	if slices.Contains(report.Packages, ".") {
		return widenFleetWeb("wide package scope")
	}
	for _, pkg := range report.Packages {
		if matchesFleetScopePrefix(pkg) {
			return fleetWebScopeDecision{Run: true, Reason: "change set reaches " + pkg}
		}
	}
	return fleetWebScopeDecision{Run: false, Reason: "no changed package or tag reaches the fleet interface"}
}

func readFleetScopeTags(path string) ([]string, error) {
	body, err := os.ReadFile(path) //nolint:gosec // verify run published scope file path
	if err != nil {
		return nil, err
	}
	var tags []string
	for line := range strings.SplitSeq(string(body), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			tags = append(tags, trimmed)
		}
	}
	return tags, nil
}

func matchesFleetScopePrefix(pkg string) bool {
	for _, prefix := range fleetWebScopePrefixes {
		if pkg == prefix {
			return true
		}
		if strings.HasPrefix(pkg, prefix+"/") {
			return true
		}
	}
	return false
}

func runFleetWeb(ctx context.Context, root string, childRunner fleetWebRunner) (fleetWebReport, int) {
	report := fleetWebReport{
		Action:    fleetWebAction,
		Root:      root,
		Artifacts: []string{},
		Children:  []ExaBGPChildResult{},
	}
	if ctx == nil {
		return fleetWebSetupFailure(report, errors.New("fleet-web stage has no context"))
	}
	if root == "" {
		return fleetWebSetupFailure(report, errors.New("fleet-web stage has no repository root"))
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return fleetWebSetupFailure(report, fmt.Errorf("resolve fleet-web repository root: %w", err))
	}
	report.Root = absoluteRoot

	scope := fleetWebInScope(absoluteRoot)
	if !scope.Run {
		report.Skipped = true
		report.Reason = scope.Reason
		return report, 0
	}

	toolchain, err := gotoolchain.New(absoluteRoot)
	if err != nil {
		return fleetWebSetupFailure(report, fmt.Errorf("resolve fleet-web Go toolchain: %w", err))
	}

	sampleSet, err := fleetWebBinarySet(toolchain.Root, "fleet-web-sample")
	if err != nil {
		return fleetWebSetupFailure(report, err)
	}
	realSet, err := fleetWebBinarySet(toolchain.Root, "fleet-web-real")
	if err != nil {
		cleanupOneBinarySet(sampleSet, &report)
		return fleetWebSetupFailure(report, err)
	}
	var code int
	defer func() {
		cleanupOneBinarySet(sampleSet, &report)
		cleanupOneBinarySet(realSet, &report)
		for index := range report.Cleanup {
			if report.Cleanup[index].Error != "" && code == 0 {
				code = 1
				report.Code = 1
			}
		}
	}()

	builds, runs := fleetWebCommands(toolchain, sampleSet, realSet)
	for _, command := range builds {
		if command.Artifact != "" {
			report.Artifacts = append(report.Artifacts, command.Artifact)
		}
	}
	if childRunner == nil {
		childRunner = exaBGPProcessRunner{}
	}

	for _, command := range builds {
		child := exaBGPRunChild(ctx, childRunner, command)
		report.Children = append(report.Children, child)
		if child.Code != 0 {
			code = child.Code
			report.Code = child.Code
			return report, code
		}
		if command.Artifact != "" {
			if artifactErr := fleetWebCheckArtifact(command.Artifact); artifactErr != nil {
				last := len(report.Children) - 1
				report.Children[last].Code = 1
				report.Children[last].Error = artifactErr.Error()
				code = 1
				report.Code = 1
				return report, code
			}
		}
	}

	for _, command := range runs {
		child := exaBGPRunChild(ctx, childRunner, command)
		report.Children = append(report.Children, child)
		if child.Code != 0 && code == 0 {
			code = child.Code
			report.Code = child.Code
		}
	}
	return report, code
}

func fleetWebBinarySet(root, label string) (BinarySet, error) {
	dirRoot, remove, err := binaryRoot(root, label)
	if err != nil {
		return BinarySet{}, fmt.Errorf("create %s binary root: %w", label, err)
	}
	binDir := filepath.Join(dirRoot, "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		return BinarySet{}, fmt.Errorf("create %s bin directory: %w", label, err)
	}
	return BinarySet{Dir: binDir, Remove: remove}, nil
}

func cleanupOneBinarySet(set BinarySet, report *fleetWebReport) {
	path := filepath.Dir(set.Dir)
	if path == "." {
		return
	}
	if path == "" {
		return
	}
	if !set.Remove {
		report.Cleanup = append(report.Cleanup, ExaBGPCleanup{Path: path, Kept: true})
		return
	}
	if err := os.RemoveAll(path); err != nil {
		report.Cleanup = append(report.Cleanup, ExaBGPCleanup{Path: path, Error: err.Error()})
		return
	}
	report.Cleanup = append(report.Cleanup, ExaBGPCleanup{Path: path, Removed: true})
}

func fleetWebCheckArtifact(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("fleet-web build did not produce %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("fleet-web build output is not a regular file: %s", path)
	}
	if info.Size() == 0 {
		return fmt.Errorf("fleet-web build output is empty: %s", path)
	}
	return nil
}

func fleetWebSetupFailure(report fleetWebReport, err error) (fleetWebReport, int) {
	report.Error = err.Error()
	report.Code = 1
	return report, 1
}

const (
	goTagsFlag   = "-tags"
	fleetCoreTag = "ze_core"
)

func fleetWebTagString(tc gotoolchain.Toolchain, includeSample bool) string {
	var tags []string
	seen := map[string]bool{}
	add := func(tag string) {
		if tag == "" {
			return
		}
		if !includeSample && tag == fleetUISampleTag {
			return
		}
		if seen[tag] {
			return
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	for _, base := range []string{fleetCoreTag, "ze_distro", "ze_setup", "zetest"} {
		add(base)
	}
	for _, feat := range tc.Features {
		add(feat)
	}
	add(fleetUITag)
	if includeSample {
		add(fleetUISampleTag)
	}
	for _, extra := range tc.ExtraTags {
		add(extra)
	}
	return strings.Join(tags, " ")
}

func fleetHubGoTagString(tc gotoolchain.Toolchain) string {
	var tags []string
	seen := map[string]bool{}
	add := func(tag string) {
		if tag == "" {
			return
		}
		if tag == fleetUISampleTag {
			return
		}
		if seen[tag] {
			return
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	add(fleetCoreTag)
	for _, feat := range tc.Features {
		add(feat)
	}
	add(fleetUITag)
	for _, extra := range tc.ExtraTags {
		add(extra)
	}
	return strings.Join(tags, " ")
}

func fleetWebCommands(tc gotoolchain.Toolchain, sampleSet, realSet BinarySet) (builds, runs []exaBGPCommand) {
	buildEnv := tc.Environment(gotoolchain.EnvOptions{})
	buildReportEnv := tc.Overrides(gotoolchain.EnvOptions{})
	leTags := tagString(tc, append([]string{repofeaturetags.LEBase}, tc.Features...)...)
	leOut := filepath.Join(sampleSet.Dir, LE)
	sampleZeOut := filepath.Join(sampleSet.Dir, "ze")
	realZeOut := filepath.Join(realSet.Dir, "ze")

	newBuild := func(stage, tags, out string) exaBGPCommand {
		return exaBGPCommand{
			Stage:             stage,
			Arguments:         []string{"go", goBuild, goTagsFlag, tags, "-o", out, "./cmd/ze"},
			Directory:         tc.Root,
			Environment:       append([]string(nil), buildEnv...),
			ReportEnvironment: append([]string(nil), buildReportEnv...),
			Artifact:          out,
		}
	}

	builds = []exaBGPCommand{
		newBuild("build-le", leTags, leOut),
		newBuild("build-ze-sample", fleetWebTagString(tc, true), sampleZeOut),
		newBuild("build-ze-real", fleetWebTagString(tc, false), realZeOut),
	}

	webSuiteEnv := func(zePath string) ([]string, []string) {
		fullEnv := append(
			env.Without(tc.Environment(gotoolchain.EnvOptions{}), "ze.le.build.name"),
			leBuildNameCleared,
			runner.EnvNoBuild+"=1",
			"ZE_BIN="+zePath,
		)
		repEnv := append(
			tc.Overrides(gotoolchain.EnvOptions{}),
			runner.EnvNoBuild+"=1",
			"ZE_BIN="+zePath,
		)
		return fullEnv, repEnv
	}

	sampleRunEnv, sampleReportEnv := webSuiteEnv(sampleZeOut)
	realRunEnv, realReportEnv := webSuiteEnv(realZeOut)
	narrowOpts := gotoolchain.EnvOptions{Test: true}
	// The race detector cannot run without cgo.
	hubGoOpts := gotoolchain.EnvOptions{Test: true, CGO: true}

	runs = []exaBGPCommand{
		{
			Stage:             fleetWebStageSamp,
			Arguments:         []string{leOut, leTestWord, suiteWeb, "-v", "-p", "fleet-"},
			Directory:         tc.Root,
			Environment:       sampleRunEnv,
			ReportEnvironment: sampleReportEnv,
		},
		{
			Stage: fleetWebStageNK,
			Arguments: []string{
				"go", testWord, "-v", goTagsFlag, fleetNarrowTags, fleetNarrowPkg, goTestRunFlag, fleetNarrowTest,
			},
			Directory:         tc.Root,
			Environment:       tc.Environment(narrowOpts),
			ReportEnvironment: tc.Overrides(narrowOpts),
		},
		{
			Stage:             fleetWebStageReal,
			Arguments:         []string{leOut, leTestWord, suiteWeb, "-v", "-p", "fleet-"},
			Directory:         tc.Root,
			Environment:       realRunEnv,
			ReportEnvironment: realReportEnv,
		},
		{
			Stage: fleetWebStageRealGo,
			Arguments: []string{
				"go", testWord, "-race", "-v", goTagsFlag, fleetHubGoTagString(tc), fleetHubGoPkg, goTestRunFlag, fleetHubGoRun,
			},
			Directory:         tc.Root,
			Environment:       tc.Environment(hubGoOpts),
			ReportEnvironment: tc.Overrides(hubGoOpts),
		},
	}
	return builds, runs
}
