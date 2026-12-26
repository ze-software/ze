// Design: docs/architecture/host/inventory.md -- `show system kernel` pipe contract and RBAC tests
// Related: show_system_kernel.go -- registered metadata and `ze-host:show-system-kernel` handler

package cmd

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

const (
	testKernelRelease    = "7.4.0-ze"
	testKernelArch       = "amd64"
	testKernelMachine    = "x86_64"
	testKernelSecretLUKS = "topsecret-luks-pass"  // secret-scan: allow
	testKernelSecretTok  = "supersecret-token-42" // secret-scan: allow
	testKernelDigestHex  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testKernelMismatchID = "ffffffffffffffffffffffffffffffffffffffff"
)

type syntheticKernelAuditDetector struct {
	root     string
	arch     string
	machine  string
	platform host.PlatformType
	calls    int
}

func (d *syntheticKernelAuditDetector) DetectKernelAudit() (*host.KernelAudit, error) {
	d.calls++
	return host.DetectKernelAuditFromRootForTest(d.root, d.arch, d.machine, d.platform)
}

type syntheticKernelFixtureOpts struct {
	manifestBuildIDOverride string
	manifestReleaseOverride string
	malformedManifest       bool
	omitManifest            bool
	platform                host.PlatformType
}

func buildSyntheticKernelFixture(t *testing.T, opts syntheticKernelFixtureOpts) *syntheticKernelAuditDetector {
	t.Helper()
	root := t.TempDir()

	writeTestFile := func(rel string, data []byte) {
		full := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, data, 0o600))
	}

	buildIDBytes := []byte{
		0xde, 0xad, 0xbe, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab,
		0xcd, 0xef, 0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80,
	}
	buildIDHex := hex.EncodeToString(buildIDBytes)

	configPlain := []byte("CONFIG_IKCONFIG=y\nCONFIG_IKCONFIG_PROC=y\n")
	configSum := sha256.Sum256(configPlain)
	configHex := hex.EncodeToString(configSum[:])

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	_, err := gz.Write(configPlain)
	require.NoError(t, err)
	require.NoError(t, gz.Close())

	writeTestFile("proc/sys/kernel/osrelease", []byte(testKernelRelease+"\n"))
	writeTestFile("proc/version", []byte(
		"Linux version "+testKernelRelease+
			" (builder@ze) (gcc (Debian 13.2.0-1) 13.2.0, GNU ld 2.40) #1 SMP PREEMPT_DYNAMIC Tue Dec 24 01:00:00 UTC 2026\n",
	))
	writeTestFile("proc/cmdline", []byte(
		"root=/dev/sda2 console=ttyS0,115200 panic=10 oops=panic luks.key="+
			testKernelSecretLUKS+" token="+testKernelSecretTok+"\n",
	))
	writeTestFile("proc/sys/kernel/tainted", []byte("0\n"))
	writeTestFile("proc/cpuinfo", []byte(
		"processor\t: 0\nmicrocode\t: 0xf4\nflags\t\t: fpu smep smap ibt ibrs ssbd\n",
	))
	writeTestFile("sys/kernel/notes", encodeTestELFGNUBuildIDNote(buildIDBytes))
	writeTestFile("proc/config.gz", gzBuf.Bytes())

	writeTestFile("sys/devices/system/cpu/vulnerabilities/meltdown", []byte("Not affected\n"))
	writeTestFile("sys/devices/system/cpu/vulnerabilities/retbleed", []byte("Mitigation: untrained return thunk\n"))
	writeTestFile("sys/devices/system/cpu/vulnerabilities/custom_synthetic_vuln", []byte("Vulnerable: synthetic unpatched vector\n"))

	require.NoError(t, os.MkdirAll(filepath.Join(root, "lib", "modules", testKernelRelease), 0o755))

	if !opts.omitManifest {
		if opts.malformedManifest {
			writeTestFile("etc/ze/kernel-manifest.json", []byte("{not valid json"))
		} else {
			manifestBuildID := buildIDHex
			if opts.manifestBuildIDOverride != "" {
				manifestBuildID = opts.manifestBuildIDOverride
			}
			manifestRelease := testKernelRelease
			if opts.manifestReleaseOverride != "" {
				manifestRelease = opts.manifestReleaseOverride
			}
			manifest := map[string]any{
				"schema-version":   1,
				"kernel-release":   manifestRelease,
				"architecture":     testKernelArch,
				"build-id":         manifestBuildID,
				"build-date":       "2026-12-24T01:00:00Z",
				"compiler":         "gcc (Debian 13.2.0-1) 13.2.0, GNU ld 2.40",
				"config-sha256":    configHex,
				"vmlinuz-sha256":   testKernelDigestHex,
				"upstream-version": "7.4",
				"source-url":       "https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-7.4.tar.xz",
				"source-sha256":    testKernelDigestHex,
				"source-revision":  "v7.4+sha256:" + testKernelDigestHex,
				"builder":          "docker",
				"profile":          "runtime",
				"patches": []map[string]any{
					{
						"name":               "0001-net-security-fix.patch",
						"sha256":             testKernelDigestHex,
						"subject":            "net: tighten packet validation",
						"security-backports": []string{"CVE-2026-0001"},
					},
				},
				"security-backports": []map[string]any{
					{
						"id":              "CVE-2026-0001",
						"patch":           "0001-net-security-fix.patch",
						"upstream-commit": "0123456789abcdef0123456789abcdef01234567",
						"description":     "backport net validation fix",
					},
				},
			}
			rawManifest, marshalErr := json.Marshal(manifest)
			require.NoError(t, marshalErr)
			writeTestFile("etc/ze/kernel-manifest.json", rawManifest)
		}
	}

	platform := opts.platform
	if platform == host.PlatformUnknown {
		platform = host.PlatformGokrazy
	}
	return &syntheticKernelAuditDetector{
		root:     root,
		arch:     testKernelArch,
		machine:  testKernelMachine,
		platform: platform,
	}
}

func encodeTestELFGNUBuildIDNote(desc []byte) []byte {
	const (
		noteHeaderBytes = 12
		noteTypeBuildID = 3
	)
	name := []byte("GNU\x00")
	var buf bytes.Buffer
	var hdr [noteHeaderBytes]byte
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(name)))
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(desc)))
	binary.LittleEndian.PutUint32(hdr[8:12], noteTypeBuildID)
	buf.Write(hdr[:])
	buf.Write(name)
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
	buf.Write(desc)
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
	return buf.Bytes()
}

func newShowSystemKernelTestDispatcher(t *testing.T) (*plugindispatch.Dispatcher, *plugindispatch.CommandContext) {
	t.Helper()
	var (
		foundRPC    bool
		notReadOnly bool
	)
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.WireMethod == wireShowSystemKernel {
			foundRPC = true
			notReadOnly = reg.NotReadOnly
			break
		}
	}
	require.True(t, foundRPC, "ze-host:show-system-kernel must be registered in AllBuiltinRPCs")
	require.False(t, notReadOnly, "show system kernel must not opt out of read-only classification")

	d := plugindispatch.NewDispatcher()
	// Mirror pluginserver.NewServer's builtin registration (`ReadOnly: IsReadOnlyPath(name) && !reg.NotReadOnly`).
	require.NoError(t, d.RegisterWithOptions(
		cmdShowSystemKernel,
		handleShowSystemKernel,
		"Show running Linux kernel metadata, mitigations, and provenance.",
		plugindispatch.RegisterOptions{
			ReadOnly: plugindispatch.IsReadOnlyPath(cmdShowSystemKernel) && !notReadOnly,
		},
	))
	ctx := &plugindispatch.CommandContext{
		Sender:               plugin.OperatorSender(),
		RendersResidualChain: true,
	}
	return d, ctx
}

func assertNoKernelSecretsLeaked(t *testing.T, output string) {
	t.Helper()
	assert.NotContains(t, output, testKernelSecretLUKS, "sensitive luks.key value must never leak")
	assert.NotContains(t, output, testKernelSecretTok, "sensitive token value must never leak")
}

// VALIDATES: spec-show-system-kernel AC-1, AC-2, and AC-5 -- `show system kernel`
// registers ShapeDoc, child-boundary isolation, lowercase kebab-case column
// orders, pipe views (`status`, `summary`, `get`, `depth`, `recursive`), branch
// aliases (`runtime`, `provenance`, `mitigations`, `patches`, `verification`),
// canonical examples, zero `| limit` keys, zero default selector, and the
// `ze-host:show-system-kernel` RPC handler returns a contract-valid KernelAudit
// payload across every declared view, filter, and renderer with secrets redacted.
// PREVENTS: metadata drift, leaked child declarations, broken pipe projections,
// secret leakage, or unknown trailing words accepted silently.
func TestShowSystemKernelPipeContract(t *testing.T) {
	t.Run("declared metadata, child boundary, zero limit keys, and display gates", func(t *testing.T) {
		shape, declared := command.ShapeForCommand(cmdShowSystemKernel)
		require.True(t, declared, "show system kernel must declare its answer shape")
		assert.Equal(t, command.ShapeDoc, shape)

		// Child boundary prevents metadata from leaking onto any child path.
		const syntheticChild = cmdShowSystemKernel + " child"
		_, childShapeDeclared := command.ShapeForCommand(syntheticChild)
		assert.False(t, childShapeDeclared, "child boundary must confine ShapeDoc to show system kernel")
		assert.Empty(t, command.PipeFiltersForCommand(syntheticChild))
		assert.Empty(t, command.AliasesForCommand(syntheticChild))
		assert.Empty(t, command.ColumnsForCommand(syntheticChild))

		// Zero default selector because `show system kernel` declares zero `| limit` keys.
		_, hasDefaultSelector := command.DefaultSelectorForCommand(cmdShowSystemKernel)
		assert.False(t, hasDefaultSelector, "show system kernel must declare zero default selector")

		decl := command.DeclaredForCommand(cmdShowSystemKernel)
		require.NotEmpty(t, decl.Columns, "show system kernel must register column orders")
		require.NotEmpty(t, command.ExamplesForCommand(cmdShowSystemKernel), "show system kernel must register examples")

		// Pipe filters: status, summary, get, depth, recursive -- zero limit filter/keys.
		gotOps := make(map[string]command.PipeFilter, len(decl.Operations))
		for _, op := range decl.Operations {
			gotOps[op.Name] = op
			assert.NotEqual(t, "limit", op.Name, "show system kernel must declare zero | limit filter")
			assert.Empty(t, op.Keys, "show system kernel must declare zero | limit keys on %q", op.Name)
		}
		for _, wantOp := range []string{hostPipeStatus, hostPipeSummary, hostPipeGet, hostPipeDepth, hostPipeRecursive} {
			assert.Contains(t, gotOps, wantOp, "show system kernel must register pipe filter %q", wantOp)
		}

		// Branch aliases: runtime, provenance, mitigations, patches, verification.
		gotAliases := make(map[string]string, len(decl.Aliases))
		for _, a := range decl.Aliases {
			gotAliases[a.Name] = a.Expansion
		}
		wantAliases := map[string]string{
			kernelFieldRuntime:      "get runtime",
			kernelFieldProvenance:   "get provenance",
			"mitigations":           "get runtime.mitigations",
			kernelFieldPatches:      "get provenance.patches",
			kernelFieldVerification: "get verification",
		}
		assert.Equal(t, wantAliases, gotAliases)

		// Builtin RPC registration for ze-host:show-system-kernel.
		foundRPC := false
		for _, reg := range plugindispatch.AllBuiltinRPCs() {
			if reg.WireMethod == wireShowSystemKernel {
				foundRPC = true
				assert.False(t, reg.RequiresSelector, "display command must not require a selector")
				break
			}
		}
		assert.True(t, foundRPC, "ze-host:show-system-kernel must be registered via pluginserver.RegisterRPCs")

		// Gate 1 and Gate 3 checks.
		metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
			Command:          cmdShowSystemKernel,
			PipeLayerReached: true,
			ShapeDeclared:    decl.ShapeDeclared,
			Shape:            decl.Shape,
			ColumnOrders:     len(decl.Columns),
		}})
		assert.Empty(t, metaFindings, "Gate 1 CheckDisplayMetadata findings: %+v", metaFindings)

		pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{{
			Command:    cmdShowSystemKernel,
			Operations: decl.Operations,
		}})
		assert.Empty(t, pipeFindings, "Gate 3 CheckPipeNaming findings: %+v", pipeFindings)

		aliasFindings := grammar.CheckPipeAliasFields([]grammar.PipeAliasEntry{{
			Command:      cmdShowSystemKernel,
			Aliases:      decl.Aliases,
			ColumnOrders: decl.Columns,
		}})
		assert.Empty(t, aliasFindings, "Gate 3 CheckPipeAliasFields findings: %+v", aliasFindings)

		// Unknown trailing word is refused by the dispatcher (no default selector).
		refusal := showHostRefusal(t, cmdShowSystemKernel+" bogus")
		assert.Contains(t, refusal.Problem(), "which show system kernel does not take")
		assert.Contains(t, refusal.Fix(), "show system kernel | ")
	})

	t.Run("verified appliance views, row filters, renderers, and secret redaction", func(t *testing.T) {
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{})
		t.Cleanup(setKernelAuditDetectorForTest(det))

		d, ctx := newShowSystemKernelTestDispatcher(t)

		// Full document.
		raw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | json")
		assertNoKernelSecretsLeaked(t, string(raw))

		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		for _, key := range []string{
			kernelFieldInstallationMode,
			kernelFieldRuntime,
			kernelFieldProvenance,
			kernelFieldVerification,
			kernelFieldUnavailable,
		} {
			assert.Contains(t, doc, key, "show system kernel payload must include %q", key)
		}
		assert.Equal(t, host.KernelInstallModeAppliance, doc[kernelFieldInstallationMode])

		runtimeDoc, ok := doc[kernelFieldRuntime].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, testKernelRelease, runtimeDoc[kernelFieldRelease])
		assert.Equal(t, true, runtimeDoc["command-line-redacted"])
		assert.Contains(t, runtimeDoc["command-line"], redact.Placeholder)
		assert.Contains(t, runtimeDoc["command-line"], "console=ttyS0,115200")

		verDoc, ok := doc[kernelFieldVerification].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, host.KernelVerifyVerified, verDoc[kernelFieldStatus])

		// | status and | summary views include provenance status and verification status.
		statusRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | status | json")
		var statusDoc map[string]any
		require.NoError(t, json.Unmarshal(statusRaw, &statusDoc))
		assert.Equal(t, host.KernelInstallModeAppliance, statusDoc[kernelFieldInstallationMode])
		assert.Equal(t, host.KernelProvenancePresent, statusDoc[kernelFieldProvenance])
		assert.Equal(t, host.KernelVerifyVerified, statusDoc[kernelFieldStatus])
		assert.Contains(t, statusDoc, "checks")
		assert.Contains(t, statusDoc, kernelFieldDiscrepancies)
		assert.Contains(t, statusDoc, kernelFieldUnavailable)

		summaryRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | summary | json")
		var summaryDoc map[string]any
		require.NoError(t, json.Unmarshal(summaryRaw, &summaryDoc))
		assert.Equal(t, host.KernelProvenancePresent, summaryDoc[kernelFieldProvenance])
		assert.Equal(t, host.KernelVerifyVerified, summaryDoc[kernelFieldStatus])
		assert.Contains(t, summaryDoc, kernelFieldBuildID)
		assert.Contains(t, summaryDoc, "upstream-version")
		assert.Contains(t, summaryDoc, "source-revision")

		// | recursive and | depth 2 match the full document.
		recursiveRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | recursive | json")
		depth2Raw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | depth 2 | json")
		assert.JSONEq(t, string(raw), string(recursiveRaw))
		assert.JSONEq(t, string(raw), string(depth2Raw))

		// Declared branch aliases match explicit | get <path>.
		aliasCases := []struct {
			alias     string
			getPath   string
			wantField string
		}{
			{kernelFieldRuntime, kernelFieldRuntime, kernelFieldRelease},
			{kernelFieldProvenance, kernelFieldProvenance, "source-revision"},
			{"mitigations", "runtime.mitigations", "mitigations"},
			{kernelFieldPatches, "provenance.patches", kernelFieldPatches},
			{kernelFieldVerification, kernelFieldVerification, "checks"},
		}
		for _, tc := range aliasCases {
			aliasRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | "+tc.alias+" | json")
			getRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | get "+tc.getPath+" | json")
			assert.JSONEq(t, string(aliasRaw), string(getRaw))
			assertNoKernelSecretsLeaked(t, string(aliasRaw))

			var branch map[string]any
			require.NoError(t, json.Unmarshal(aliasRaw, &branch))
			assert.Contains(t, branch, tc.wantField)
		}

		// Explicit | get unavailable returns a named list envelope.
		unavailRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | get unavailable | json")
		var unavailDoc map[string]any
		require.NoError(t, json.Unmarshal(unavailRaw, &unavailDoc))
		unavailRows, ok := unavailDoc[kernelFieldUnavailable].([]any)
		require.True(t, ok)
		assert.NotEmpty(t, unavailRows)

		// Lone registered view word runs as its pipe form.
		loneMitRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" mitigations")
		pipeMitRaw := dispatchHostJSON(t, d, ctx, cmdShowSystemKernel+" | mitigations")
		assert.JSONEq(t, string(pipeMitRaw), string(loneMitRaw))

		// Generic row filtering and counting compose over | mitigations.
		_, whereFmt, prepErr := command.ProcessPipesDefaultFormatResult(
			cmdShowSystemKernel+" | mitigations | where status == vulnerable | json", "",
		)
		require.Empty(t, prepErr)
		filtered, pipeErr := whereFmt(string(pipeMitRaw))
		require.Empty(t, pipeErr)
		var filteredDoc map[string]any
		require.NoError(t, json.Unmarshal([]byte(filtered), &filteredDoc))
		rows, ok := filteredDoc["mitigations"].([]any)
		require.True(t, ok)
		require.Len(t, rows, 1)
		row0, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "custom_synthetic_vuln", row0[kernelFieldName])
		assert.Equal(t, host.KernelMitigationVulnerable, row0[kernelFieldStatus])

		_, countFmt, countPrepErr := command.ProcessPipesDefaultFormatResult(
			cmdShowSystemKernel+" | mitigations | where status == vulnerable | count", "",
		)
		require.Empty(t, countPrepErr)
		counted, countErr := countFmt(string(pipeMitRaw))
		require.Empty(t, countErr)
		assert.JSONEq(t, "1", counted)

		// | json, | yaml, and | table render cleanly across base and views without leaking secrets.
		for _, view := range []struct {
			pipeSuffix string
			payload    []byte
		}{
			{"", raw},
			{" | status", statusRaw},
			{" | summary", summaryRaw},
			{" | mitigations", pipeMitRaw},
			{" | get unavailable", unavailRaw},
		} {
			for _, renderer := range []string{"json", "yaml", "table"} {
				line := cmdShowSystemKernel + view.pipeSuffix + " | " + renderer
				_, renderFmt, rPrepErr := command.ProcessPipesDefaultFormatResult(line, "")
				require.Empty(t, rPrepErr, "prepare %q", line)
				rendered, rErr := renderFmt(string(view.payload))
				require.Empty(t, rErr, "render %q", line)
				assert.NotEmpty(t, rendered, "render %q produced empty output", line)
				assertNoKernelSecretsLeaked(t, rendered)
			}
		}

		// Conflicting get+view chains reach the handler and return structured operator errors.
		for _, conflictLine := range []string{
			cmdShowSystemKernel + " | get runtime | status",
			cmdShowSystemKernel + " | get runtime | summary",
		} {
			resp, err := d.Dispatch(ctx, conflictLine)
			require.Error(t, err, "conflicting chain %q must fail", conflictLine)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr)
			assert.Contains(t, opErr.Fix(), cmdShowSystemKernel)
		}

		// Two replacing views handed directly to the handler return command.TwoViewsFault.
		twoViewsResp, twoViewsErr := handleShowSystemKernel(
			ctx,
			commandtest.Args().WithPipeOperations([]command.PipeOperation{
				{Name: hostPipeStatus},
				{Name: hostPipeSummary},
			}),
		)
		require.Error(t, twoViewsErr)
		require.NotNil(t, twoViewsResp)
		assert.Equal(t, plugin.StatusError, twoViewsResp.Status)
		assert.Equal(t, command.TwoViewsFault(cmdShowSystemKernel, hostPipeStatus, hostPipeSummary).Error(), twoViewsErr.Error())

		// In a typed chain `| status | summary`, partition stops claiming at `| status`
		// and runs `| summary` as the generic pipe summary over the status document.
		_, statusSumFmt, statusSumPrepErr := command.ProcessPipesDefaultFormatResult(
			cmdShowSystemKernel+" | status | summary | json", "",
		)
		require.Empty(t, statusSumPrepErr)
		statusSumRendered, statusSumPipeErr := statusSumFmt(string(statusRaw))
		require.Empty(t, statusSumPipeErr)
		assert.True(t, json.Valid([]byte(statusSumRendered)), "generic | summary over | status must render valid JSON")

		// Unknown trailing words are refused BEFORE the detector runs.
		callsBefore := det.calls
		resp, err := d.Dispatch(ctx, cmdShowSystemKernel+" bogus")
		require.Error(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Equal(t, callsBefore, det.calls, "unknown trailing word must be refused before detector runs")
	})

	t.Run("populated KernelAudit payload satisfies Gate 4 command contract", func(t *testing.T) {
		// Use a build-id mismatch fixture so every declared ColumnOrder key
		// (including verification.discrepancies[].field) is emitted in one document.
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{
			manifestBuildIDOverride: testKernelMismatchID,
		})
		t.Cleanup(setKernelAuditDetectorForTest(det))

		d, ctx := newShowSystemKernelTestDispatcher(t)
		for _, line := range []string{
			cmdShowSystemKernel + " | json",
			cmdShowSystemKernel + " | recursive | json",
			cmdShowSystemKernel + " | depth 2 | json",
		} {
			raw := dispatchHostJSON(t, d, ctx, line)
			assertNoKernelSecretsLeaked(t, string(raw))
			commandtest.AssertCommandPayloadContract(t, cmdShowSystemKernel, raw)
		}
	})
}

func snapshotDirTree(t *testing.T, root string) map[string]int64 {
	t.Helper()
	entries := make(map[string]int64)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		entries[rel] = info.Size()
		return nil
	})
	require.NoError(t, err)
	return entries
}

// VALIDATES: spec-show-system-kernel AC-13 and AC-14 -- built-in `read-only`
// and `admin` RBAC profiles allow `show system kernel` (and piped views) with
// identical typed payloads, unauthorized or denied profiles are rejected by
// `authz` before the handler runs, and zero filesystem writes occur.
// PREVENTS: broken read-only authorization on `show system kernel`,
// unauthorized handler execution, or accidental mutation during inspection.
func TestKernelAuditRBAC(t *testing.T) {
	require.True(t, plugindispatch.IsReadOnlyPath(cmdShowSystemKernel),
		"show system kernel must be classified as read-only for RBAC")

	det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{})
	t.Cleanup(setKernelAuditDetectorForTest(det))

	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	store.AddProfile(authz.Profile{
		Name: "deny-kernel",
		Run: authz.Section{
			Default: authz.Allow,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Deny, Match: cmdShowSystemKernel},
			},
		},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AddProfile(authz.Profile{
		Name: "deny-all",
		Run:  authz.Section{Default: authz.Deny},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AssignProfiles("auditor", []string{"read-only"})
	store.AssignProfiles("operator", []string{"admin"})
	store.AssignProfiles("restricted", []string{"deny-kernel"})
	store.AssignProfiles("denied", []string{"deny-all"})

	// Direct Store.Authorize checks across profiles and piped views.
	for _, cmdLine := range []string{cmdShowSystemKernel, cmdShowSystemKernel + " | mitigations"} {
		assert.Equal(t, authz.Allow, store.Authorize("auditor", cmdLine, true))
		assert.Equal(t, authz.Allow, store.Authorize("operator", cmdLine, true))
		assert.Equal(t, authz.Deny, store.Authorize("restricted", cmdLine, true))
		assert.Equal(t, authz.Deny, store.Authorize("denied", cmdLine, true))
		assert.Equal(t, authz.Deny, store.Authorize("unassigned", cmdLine, true))
	}

	d, _ := newShowSystemKernelTestDispatcher(t)
	d.SetAuthorizer(authz.StoreAuthorizer{Store: store})

	beforeTree := snapshotDirTree(t, det.root)

	// Allowed profiles (`read-only` and `admin`) succeed with identical payloads.
	roCtx := &plugindispatch.CommandContext{
		Username:             "auditor",
		Sender:               plugin.OperatorSender(),
		RendersResidualChain: true,
	}
	adminCtx := &plugindispatch.CommandContext{
		Username:             "operator",
		Sender:               plugin.OperatorSender(),
		RendersResidualChain: true,
	}

	for _, line := range []string{
		cmdShowSystemKernel + " | json",
		cmdShowSystemKernel + " | mitigations | json",
	} {
		roRaw := dispatchHostJSON(t, d, roCtx, line)
		adminRaw := dispatchHostJSON(t, d, adminCtx, line)
		assert.JSONEq(t, string(adminRaw), string(roRaw),
			"read-only and admin profiles must receive identical payload for %q", line)
	}

	// Denied and unassigned identities fail authorization before the handler runs.
	callsBeforeDenials := det.calls
	for _, user := range []string{"restricted", "denied", "unassigned"} {
		for _, line := range []string{
			cmdShowSystemKernel + " | json",
			cmdShowSystemKernel + " | mitigations | json",
		} {
			denyCtx := &plugindispatch.CommandContext{
				Username:             user,
				Sender:               plugin.OperatorSender(),
				RendersResidualChain: true,
			}
			resp, err := d.Dispatch(denyCtx, line)
			require.ErrorIs(t, err, plugindispatch.ErrUnauthorized, "user %q must be denied for %q", user, line)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
		}
	}
	assert.Equal(t, callsBeforeDenials, det.calls, "denied callers must never invoke the kernel audit detector")

	afterTree := snapshotDirTree(t, det.root)
	assert.Equal(t, beforeTree, afterTree, "show system kernel must perform zero filesystem mutations")
}
