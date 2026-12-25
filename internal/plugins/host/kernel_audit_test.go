// Design: docs/architecture/host/inventory.md -- offline `show system kernel` fallback parity tests
// Related: kernel_audit.go -- offline fallback handler
// Related: register.go -- offline data fallback registration

package host

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	hostinv "github.com/ze-software/ze/internal/component/host"
)

const (
	offlineTestKernelRelease   = "7.4.0-ze"
	offlineTestKernelSecret    = "offline-secret-token-99" // secret-scan: allow
	offlineTestKernelDigestHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

type syntheticOfflineKernelDetector struct {
	root  string
	calls int
}

func (d *syntheticOfflineKernelDetector) DetectKernelAudit() (*hostinv.KernelAudit, error) {
	d.calls++
	return hostinv.DetectKernelAuditFromRootForTest(d.root, "amd64", "x86_64", hostinv.PlatformGokrazy)
}

func buildSyntheticOfflineKernelDetector(t *testing.T) *syntheticOfflineKernelDetector {
	t.Helper()
	root := t.TempDir()

	writeFile := func(rel string, data []byte) {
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

	writeFile("proc/sys/kernel/osrelease", []byte(offlineTestKernelRelease+"\n"))
	writeFile("proc/version", []byte(
		"Linux version "+offlineTestKernelRelease+
			" (builder@ze) (gcc (Debian 13.2.0-1) 13.2.0, GNU ld 2.40) #1 SMP PREEMPT_DYNAMIC Tue Dec 24 01:00:00 UTC 2026\n",
	))
	writeFile("proc/cmdline", []byte(
		"root=/dev/sda2 console=ttyS0,115200 token="+offlineTestKernelSecret+"\n",
	))
	writeFile("proc/sys/kernel/tainted", []byte("0\n"))
	writeFile("proc/cpuinfo", []byte("processor\t: 0\nmicrocode\t: 0xf4\nflags\t\t: smep smap ibt\n"))
	writeFile("sys/kernel/notes", encodeOfflineTestELFNote(buildIDBytes))
	writeFile("proc/config.gz", gzBuf.Bytes())

	writeFile("sys/devices/system/cpu/vulnerabilities/meltdown", []byte("Not affected\n"))
	writeFile("sys/devices/system/cpu/vulnerabilities/retbleed", []byte("Mitigation: untrained return thunk\n"))
	writeFile("sys/devices/system/cpu/vulnerabilities/custom_synthetic_vuln", []byte("Vulnerable: synthetic unpatched vector\n"))

	require.NoError(t, os.MkdirAll(filepath.Join(root, "lib", "modules", offlineTestKernelRelease), 0o755))

	manifest := map[string]any{
		"schema-version":   1,
		"kernel-release":   offlineTestKernelRelease,
		"architecture":     "amd64",
		"build-id":         buildIDHex,
		"build-date":       "2026-12-24T01:00:00Z",
		"compiler":         "gcc (Debian 13.2.0-1) 13.2.0, GNU ld 2.40",
		"config-sha256":    configHex,
		"vmlinuz-sha256":   offlineTestKernelDigestHex,
		"upstream-version": "7.4",
		"source-url":       "https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-7.4.tar.xz",
		"source-sha256":    offlineTestKernelDigestHex,
		"source-revision":  "v7.4+sha256:" + offlineTestKernelDigestHex,
		"builder":          "docker",
		"profile":          "runtime",
		"patches": []map[string]any{
			{
				"name":               "0001-net-security-fix.patch",
				"sha256":             offlineTestKernelDigestHex,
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
	writeFile("etc/ze/kernel-manifest.json", rawManifest)

	return &syntheticOfflineKernelDetector{root: root}
}

func encodeOfflineTestELFNote(desc []byte) []byte {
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

// VALIDATES: spec-show-system-kernel AC-1 and AC-2 (Wiring Test row 2) -- the
// offline `show system kernel` fallback is registered, refuses unknown trailing
// words before invoking the detector, and answers every declared view with JSON
// identical field-for-field to `host.EvaluateShowSystemKernel` without leaking
// redacted command-line secrets.
// PREVENTS: missing offline registration, silent positional arguments, or
// daemon/offline schema divergence.
func TestOfflineShowSystemKernelMatchesDaemonShape(t *testing.T) {
	t.Run("unknown trailing word is refused before detector runs", func(t *testing.T) {
		det := buildSyntheticOfflineKernelDetector(t)
		t.Cleanup(setOfflineKernelAuditDetectorForTest(det))

		code, served, stdout, stderr := runOfflineCapture(t, "show system kernel bogus")
		require.True(t, served, "show system kernel must be served by the offline fallback route")
		assert.Equal(t, 1, code, "unknown trailing word must exit 1, stderr: %s", stderr)
		assert.Empty(t, stdout, "refused invocation must print no payload")
		assert.Contains(t, stderr, "fix: ", "refusal must name its fix")
		assert.Equal(t, 0, det.calls, "refused word must not invoke detector")
	})

	t.Run("offline JSON matches daemon EvaluateShowSystemKernel across all views", func(t *testing.T) {
		det := buildSyntheticOfflineKernelDetector(t)
		t.Cleanup(setOfflineKernelAuditDetectorForTest(det))

		cases := []struct {
			input string
			req   hostinv.ShowSystemKernelRequest
		}{
			{"show system kernel | json", hostinv.ShowSystemKernelRequest{View: hostinv.ShowSystemKernelViewDefault}},
			{"show system kernel | status | json", hostinv.ShowSystemKernelRequest{View: hostinv.ShowSystemKernelViewStatus}},
			{"show system kernel | summary | json", hostinv.ShowSystemKernelRequest{View: hostinv.ShowSystemKernelViewSummary}},
			{"show system kernel | runtime | json", hostinv.ShowSystemKernelRequest{GetPaths: []string{"runtime"}}},
			{"show system kernel | provenance | json", hostinv.ShowSystemKernelRequest{GetPaths: []string{"provenance"}}},
			{"show system kernel | mitigations | json", hostinv.ShowSystemKernelRequest{GetPaths: []string{"runtime.mitigations"}}},
			{"show system kernel | patches | json", hostinv.ShowSystemKernelRequest{GetPaths: []string{"provenance.patches"}}},
			{"show system kernel | verification | json", hostinv.ShowSystemKernelRequest{GetPaths: []string{"verification"}}},
			{"show system kernel | get unavailable | json", hostinv.ShowSystemKernelRequest{GetPaths: []string{"unavailable"}}},
			{"show system kernel | recursive | json", hostinv.ShowSystemKernelRequest{View: hostinv.ShowSystemKernelViewRecursive}},
			{"show system kernel | depth 2 | json", hostinv.ShowSystemKernelRequest{View: hostinv.ShowSystemKernelViewRecursive}},
		}

		for _, tc := range cases {
			t.Run(tc.input, func(t *testing.T) {
				code, served, stdout, stderr := runOfflineCapture(t, tc.input)
				require.True(t, served, "%s must be served by offline fallback", tc.input)
				require.Equal(t, 0, code, "%s must exit 0, stderr: %s", tc.input, stderr)
				assert.NotContains(t, stdout, offlineTestKernelSecret, "secret token must not leak")

				daemonData, err := hostinv.EvaluateShowSystemKernel(det, tc.req)
				require.NoError(t, err)
				daemonJSON, err := json.Marshal(daemonData)
				require.NoError(t, err)

				// Run the daemon payload through the same residual pipe chain
				// (which applies `| json`, including single-key array unwrapping
				// on row-list branches like `| mitigations | json`).
				_, format, prepErr := command.ProcessPipesDefaultFormatResult(tc.input, "")
				require.Empty(t, prepErr, "prepare pipes for %q", tc.input)
				daemonRendered, pipeErr := format(string(daemonJSON))
				require.Empty(t, pipeErr, "render pipes for %q", tc.input)

				assert.JSONEq(t, daemonRendered, stdout,
					"offline %q must match daemon pipe-rendered output field-for-field", tc.input)
			})
		}

		// Pre-pipe raw payload parity on row-list branches: offline LocalAnswer.Payload
		// preserves the exact named list envelope returned by EvaluateShowSystemKernel
		// before residual `| json` unwrapping.
		for _, path := range []string{"runtime.mitigations", "provenance.patches", "unavailable"} {
			offlineAns := runShowSystemKernelOffline(
				commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: offlinePipeGet, Args: []string{path}}}),
				command.NewDaemonUnanswered("no daemon", "ze start"),
			)
			require.Equal(t, 0, offlineAns.Code)
			offlineRaw, err := json.Marshal(offlineAns.Payload)
			require.NoError(t, err)

			daemonData, err := hostinv.EvaluateShowSystemKernel(det, hostinv.ShowSystemKernelRequest{GetPaths: []string{path}})
			require.NoError(t, err)
			daemonRaw, err := json.Marshal(daemonData)
			require.NoError(t, err)
			assert.JSONEq(t, string(daemonRaw), string(offlineRaw),
				"pre-pipe offline payload for | get %s must match EvaluateShowSystemKernel", path)
		}

		// Generic row filtering composes identically offline.
		code, served, stdout, stderr := runOfflineCapture(t, "show system kernel | mitigations | where status == vulnerable | json")
		require.True(t, served)
		require.Equal(t, 0, code, "stderr: %s", stderr)
		var filtered map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &filtered))
		rows, ok := filtered["mitigations"].([]any)
		require.True(t, ok)
		require.Len(t, rows, 1)
		row0, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "custom_synthetic_vuln", row0["name"])

		// Conflicting get+view chains exit 1 with an actionable refusal.
		for _, conflictLine := range []string{
			"show system kernel | get runtime | status",
			"show system kernel | get runtime | summary",
		} {
			conflictCode, conflictServed, conflictOut, conflictErr := runOfflineCapture(t, conflictLine)
			require.True(t, conflictServed, "%s must be served by offline fallback", conflictLine)
			assert.Equal(t, 1, conflictCode, "%s must exit 1", conflictLine)
			assert.Empty(t, conflictOut)
			assert.Contains(t, conflictErr, "fix: show system kernel | get runtime")
		}

		// Two replacing views handed directly to the offline handler return TwoViewsFault.
		twoViewsAns := runShowSystemKernelOffline(
			commandtest.Args().WithPipeOperations([]command.PipeOperation{
				{Name: offlinePipeStatus},
				{Name: offlinePipeSummary},
			}),
			command.NewDaemonUnanswered("no daemon", "ze start"),
		)
		assert.Equal(t, 1, twoViewsAns.Code)
		assert.Equal(
			t,
			command.LocalErrorLine(command.TwoViewsFault(cmdOfflineShowSystemKernel, offlinePipeStatus, offlinePipeSummary)),
			twoViewsAns.Diagnostic,
		)
	})
}
