package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// validConfig is a minimal valid BGP configuration for testing.
const validConfig = `bgp {
	router-id 203.0.113.253;
	peer peer1 {
		connection {
			remote {
				ip 127.0.0.1;
			}
			local {
				ip 127.0.0.1;
			}
		}
		session {
			asn {
				remote 65533;
				local 65533;
			}
		}
	}
}`

// TestValidateRunValidConfig verifies valid config returns exit code 0.
//
// VALIDATES: Valid config produces success exit code.
// PREVENTS: Regression in config validation acceptance.
func TestValidateRunValidConfig(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "ze-validate-test-*.conf")
	require.NoError(t, err)
	t.Cleanup(func() { os.Remove(tmpFile.Name()) }) //nolint:errcheck,gosec // test cleanup

	_, err = tmpFile.WriteString(validConfig)
	require.NoError(t, err)
	require.NoError(t, tmpFile.Close())

	code := cmdValidate([]string{"-q", tmpFile.Name()})
	assert.Equal(t, 0, code, "valid config should return exit code 0")
}

// TestValidateRunInvalidConfig verifies invalid config returns exit code 1.
//
// VALIDATES: Invalid config produces error exit code.
// PREVENTS: Silent acceptance of broken configs.
func TestValidateRunInvalidConfig(t *testing.T) {
	content := `not valid config syntax`
	tmpFile, err := os.CreateTemp("", "ze-validate-test-*.conf")
	require.NoError(t, err)
	t.Cleanup(func() { os.Remove(tmpFile.Name()) }) //nolint:errcheck,gosec // test cleanup

	_, err = tmpFile.WriteString(content)
	require.NoError(t, err)
	require.NoError(t, tmpFile.Close())

	code := cmdValidate([]string{"-q", tmpFile.Name()})
	assert.Equal(t, 1, code, "invalid config should return exit code 1")
}

// TestValidateRunMissingFile verifies missing file returns exit code 2.
//
// VALIDATES: Missing file produces file error exit code.
// PREVENTS: Confusing error for missing vs invalid.
func TestValidateRunMissingFile(t *testing.T) {
	code := cmdValidate([]string{"-q", "/nonexistent/path/config.conf"})
	assert.Equal(t, 2, code, "missing file should return exit code 2")
}

// TestValidateRunNoArgs verifies missing args returns exit code 1.
//
// VALIDATES: Missing arguments shows usage.
// PREVENTS: Panic on empty args.
func TestValidateRunNoArgs(t *testing.T) {
	code := cmdValidate([]string{})
	assert.Equal(t, 1, code, "no args should return exit code 1")
}

// TestValidateRunStdin verifies reading config from stdin works.
//
// VALIDATES: "-" argument reads from stdin.
// PREVENTS: Regression in stdin handling.
func TestValidateRunStdin(t *testing.T) {
	// Save original stdin.
	oldStdin := os.Stdin
	t.Cleanup(func() { os.Stdin = oldStdin })

	// Create pipe for stdin.
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdin = r

	// Write content in goroutine.
	go func() {
		io.Copy(w, bytes.NewReader([]byte(validConfig))) //nolint:errcheck,gosec // test helper
		w.Close()                                        //nolint:errcheck,gosec // test helper
	}()

	code := cmdValidate([]string{"-q", "-"})
	assert.Equal(t, 0, code, "valid stdin should return exit code 0")
}

// TestValidateResultValid verifies validation result for valid config.
//
// VALIDATES: Valid config produces Valid=true result.
// PREVENTS: False negatives in validation.
func TestValidateResultValid(t *testing.T) {
	result := runValidation(validConfig, "test.conf")

	if !result.Valid {
		for _, d := range result.Diagnostics {
			t.Logf("diagnostic: [%s] %s", d.Code, d.Message)
		}
	}
	require.True(t, result.Valid, "expected Valid=true")
	assert.Equal(t, "test.conf", result.Path)
}

// TestValidateResultInvalid verifies validation result for invalid config.
//
// VALIDATES: Invalid config produces Valid=false with errors.
// PREVENTS: Silent failures in validation.
func TestValidateResultInvalid(t *testing.T) {
	content := `invalid syntax here`
	result := runValidation(content, "bad.conf")

	assert.False(t, result.Valid, "expected Valid=false for invalid config")
	assert.NotEmpty(t, result.Diagnostics, "expected at least one error")
}

// TestValidateContentReturnsAggregatedError verifies API callers can reuse the
// static config validation path and receive a clear error.
//
// VALIDATES: ValidateContent exposes runValidation failures as an error.
// PREVENTS: API pre-save validation drifting from ze config validate.
func TestValidateContentReturnsAggregatedError(t *testing.T) {
	err := ValidateContent(`bgp { router-id invalid; }`, "bad.conf")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config validation failed")
	assert.Contains(t, err.Error(), "router-id")
}

// The validation-entry-point coverage for the masked-bcrypt guard lives in the
// functional tests test/parse/bcrypt-placeholder-rejected.ci and
// test/parse/config-dump-masks-bcrypt.ci. A Go test here needs a blank import of
// internal/component/ssh/yang (the only ze:bcrypt config leaf lives in
// ze-ssh-conf.yang), which registers into the package-global YANG module list and
// pollutes the schema for unrelated tests in this package. The guard itself is
// unit-tested in internal/component/config: config.TestRejectMaskedSecretLeaves.

// TestValidateRunsPluginConfigVerifier verifies `ze config validate` rejects
// errors from registered side-effect-free plugin verify hooks.
//
// VALIDATES: static config validation invokes plugin config verification.
// PREVENTS: plugin-only config errors passing offline validation.
func TestValidateRunsPluginConfigVerifier(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	require.NoError(t, registry.Register(registry.Registration{
		Name:        "validate-test",
		Description: "test verifier",
		ConfigRoots: []string{"bgp"},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		InProcessConfigVerifier: func([]rpc.ConfigSection) error {
			return assert.AnError
		},
	}))

	result := runValidation(validConfig, "test.conf")
	assert.False(t, result.Valid, "expected plugin verifier to reject config")
	require.NotEmpty(t, result.Diagnostics)
	assert.Contains(t, result.Diagnostics[0].Message, "validate-test")
}

// TestValidateRejectsInternalPluginMissingUse verifies `ze config validate`
// reports a bus endpoint that specifies neither `internal` nor `external`,
// matching the boot-path loader check (ExtractPluginsFromTree).
//
// VALIDATES: static validation runs the loader bus-endpoint structural checks.
// PREVENTS: `endpoint <name> {}` missing internal/external passing validation
// but failing at boot.
func TestValidateRejectsInternalPluginMissingUse(t *testing.T) {
	conf := `bus {
	endpoint rib {
	}
}`
	result := runValidation(conf, "missing-use.conf")
	assert.False(t, result.Valid, "bus endpoint without internal or external should be invalid")

	var found *diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == "config-plugin-extract" {
			found = &result.Diagnostics[i]
			break
		}
	}
	require.NotNil(t, found, "expected config-plugin-extract diagnostic")
	assert.Contains(t, found.Message, "must specify either internal or external")
}

// TestValidateRejectsDuplicatePluginName verifies `ze config validate` reports
// a bus endpoint that specifies both internal and external, matching the
// boot-path loader check.
//
// VALIDATES: static validation rejects bus endpoints mixing internal and external.
// PREVENTS: conflicting endpoint declarations passing validation but failing at boot.
func TestValidateRejectsDuplicatePluginName(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	// Register the referenced plugin so the YANG internal-plugin-name validator
	// on `internal` passes and the only remaining error is mutual exclusion.
	require.NoError(t, registry.Register(registry.Registration{
		Name:        "dup-test",
		Description: "test plugin",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	conf := `bus {
	endpoint dup {
		internal dup-test
		external {
			run /bin/true
		}
	}
}`
	result := runValidation(conf, "dup.conf")
	assert.False(t, result.Valid, "endpoint with both internal and external should be invalid")

	var found *diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == "config-plugin-extract" {
			found = &result.Diagnostics[i]
			break
		}
	}
	require.NotNil(t, found, "expected config-plugin-extract diagnostic")
	assert.Contains(t, found.Message, "mutually exclusive")
}

// TestValidateAcceptsInternalPluginWithUse verifies a well-formed internal
// bus endpoint (name + registered `internal`) still passes validation after
// the loader checks were wired in, so the new check does not reject valid configs.
//
// VALIDATES: valid internal bus endpoint config passes static validation.
// PREVENTS: the loader extraction check rejecting well-formed bus blocks.
func TestValidateAcceptsInternalPluginWithUse(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	require.NoError(t, registry.Register(registry.Registration{
		Name:        "use-test",
		Description: "test plugin",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	conf := `bus {
	endpoint good {
		internal use-test
	}
}`
	result := runValidation(conf, "valid-internal.conf")
	if !result.Valid {
		for _, d := range result.Diagnostics {
			t.Logf("diagnostic: [%s] %s", d.Code, d.Message)
		}
	}
	assert.True(t, result.Valid, "valid internal plugin config should pass")

	for i := range result.Diagnostics {
		assert.NotEqual(t, "config-plugin-extract", result.Diagnostics[i].Code,
			"valid config should produce no plugin-extract diagnostic")
	}
}

// TestValidateRefusesAMissingRouterID verifies that a config with no bgp
// router-id, globally or on its session, is refused with an error.
//
// VALIDATES: bgp/router-id is mandatory (RFC 7950 Section 7.6.5), so `ze
// config validate` refuses the config with a config-yang-missing error that
// names router-id, the same verdict LoadConfig gives.
// PREVENTS: a missing router-id graded as a warning on a config the daemon
// then refuses to load.
func TestValidateRefusesAMissingRouterID(t *testing.T) {
	conf := strings.Replace(validConfig, "\trouter-id 203.0.113.253;\n", "", 1)
	require.NotEqual(t, validConfig, conf, "the fixture must lose its router-id")

	result := runValidation(conf, "test.conf")
	assert.False(t, result.Valid, "a config with no router-id must be refused")

	refused := false
	for _, d := range result.Diagnostics {
		if d.Code != diagnostic.CodeConfigYANGMissing {
			continue
		}
		if d.Severity == diagnostic.SeverityError && strings.Contains(d.Message, "router-id") {
			refused = true
			break
		}
	}
	assert.True(t, refused, "expected a config-yang-missing error naming router-id")
}

// TestValidateNoFalseASNWarnings verifies AS numbers set under the canonical
// session/asn paths do not trigger spurious "not configured" warnings.
//
// VALIDATES: addSemanticWarnings reads session/asn/{local,remote}.
// PREVENTS: Regression where it read pre-schema paths (bgp/local/as,
// peer/local/as, peer/remote/as) and falsely warned on every correct config.
func TestValidateNoFalseASNWarnings(t *testing.T) {
	const conf = `bgp {
    router-id 10.0.0.1
    session {
        asn {
            local 65000
        }
    }
    peer peer1 {
        connection {
            remote {
                ip 127.0.0.1
            }
            local {
                ip 127.0.0.1
            }
        }
        session {
            asn {
                local 65000
                remote 65001
            }
        }
    }
}
`
	result := runValidation(conf, "asn.conf")
	require.True(t, result.Valid, "expected valid config, diagnostics: %+v", result.Diagnostics)

	for _, d := range result.Diagnostics {
		if strings.Contains(d.Message, "local-as not configured") ||
			strings.Contains(d.Message, "remote as not configured") ||
			strings.Contains(d.Message, "not configured globally") {
			t.Errorf("spurious ASN warning for a config that sets session/asn: %q", d.Message)
		}
	}
}

// envelopeKey returns the JSON key name for the contract envelope field.
func envelopeKey() string { return "schema" + "-" + "version" }

// TestCommandContractSnapshot pins the diagnostic JSON structure: field names,
// types, and required fields. Adding a field is OK; removing or renaming breaks
// the contract.
//
// VALIDATES: AC-7 command contract stability.
// PREVENTS: Accidental contract drift in diagnostic JSON.
func TestCommandContractSnapshot(t *testing.T) {
	content := `invalid syntax here`
	result := runValidation(content, "contract.conf")
	out := diagnostic.NewValidateResult(result.Path, result.Valid, result.Diagnostics, result.Config)

	data, err := json.Marshal(out)
	require.NoError(t, err)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))

	for _, required := range []string{envelopeKey(), "valid", "path", "diagnostics"} {
		assert.Contains(t, raw, required, "missing required top-level field: "+required)
	}

	var diags []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw["diagnostics"], &diags))
	require.NotEmpty(t, diags)

	for _, required := range []string{"code", "severity", "message"} {
		assert.Contains(t, diags[0], required, "missing required diagnostic field: "+required)
	}
}

// TestValidateListenerConflictRelated verifies listener conflict diagnostics
// include related entries pointing to both conflicting listeners.
//
// VALIDATES: AC-16 listener conflict related entries.
// PREVENTS: Losing structured conflict data in diagnostic output.
func TestValidateListenerConflictRelated(t *testing.T) {
	conf := `environment {
	web {
		enabled true
		server web1 {
			ip 0.0.0.0
			port 8080
		}
		server web2 {
			ip 0.0.0.0
			port 8080
		}
	}
}`
	result := runValidation(conf, "conflict.conf")
	assert.False(t, result.Valid)

	var found *diagnostic.Diagnostic
	for i := range result.Diagnostics {
		if result.Diagnostics[i].Code == "config-listener-conflict" {
			found = &result.Diagnostics[i]
			break
		}
	}
	require.NotNil(t, found, "expected config-listener-conflict diagnostic")
	require.Len(t, found.Related, 2, "expected two related entries")
	assert.Contains(t, found.Related[0].Path, "web")
	assert.Contains(t, found.Related[1].Path, "web")
	assert.NotNil(t, found.Repair)
	assert.Equal(t, "resolve-listener-conflict", found.Repair.ID)
}

// TestConfigFixPlanRepairIDs verifies fix-plan output carries stable repair IDs
// for YANG validation errors with known repairs.
//
// VALIDATES: AC-9/AC-10 repair metadata population.
// PREVENTS: Empty repair objects in fix-plan output.
func TestConfigFixPlanRepairIDs(t *testing.T) {
	conf := `bgp {
	router-id 203.0.113.253
	peer peer1 {
		connection {
			remote {
				ip 127.0.0.1
			}
			local {
				ip 127.0.0.1
			}
		}
		session {
			asn {
				remote 65533
				local 65533
			}
		}
	}
}
environment {
	web {
		enabled true
		server web1 {
			ip 0.0.0.0
			port 8080
		}
		server web2 {
			ip 0.0.0.0
			port 8080
		}
	}
}`
	result := runValidation(conf, "repair.conf")

	var hasRepair bool
	for _, d := range result.Diagnostics {
		if d.Repair != nil && d.Repair.ID != "" {
			hasRepair = true
			break
		}
	}
	assert.True(t, hasRepair, "expected at least one diagnostic with a repair ID")
}

// TestValidatePendingMissingDraft verifies --pending with missing draft returns exit code 2.
//
// VALIDATES: AC-19 --pending flag error path.
// PREVENTS: Confusing error when no draft exists.
func TestValidatePendingMissingDraft(t *testing.T) {
	code := cmdValidate([]string{"--pending", "/nonexistent/path/config.conf"})
	assert.Equal(t, 2, code)
}

// TestValidatePendingRejectsStdin verifies --pending with stdin returns exit code 1.
//
// VALIDATES: --pending cannot read from stdin (no draft path for stdin).
// PREVENTS: Confusing "-.draft" file-not-found error.
func TestValidatePendingRejectsStdin(t *testing.T) {
	code := cmdValidate([]string{"--pending", "-"})
	assert.Equal(t, 1, code)
}

// TestValidatePendingReadsDraft verifies --pending reads the .draft file and validates it.
//
// VALIDATES: AC-19 --pending reads draft from zefs.
// PREVENTS: Pending validation ignoring draft content.
func TestValidatePendingReadsDraft(t *testing.T) {
	dir := t.TempDir()
	configPath := dir + "/config.conf"
	draftPath := configPath + ".draft"

	require.NoError(t, os.WriteFile(configPath, []byte(validConfig), 0o644))
	require.NoError(t, os.WriteFile(draftPath, []byte("invalid draft content"), 0o644))

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	code := cmdValidate([]string{"--pending", configPath})

	w.Close() //nolint:errcheck // test pipe
	os.Stdout = old

	var buf bytes.Buffer
	io.Copy(&buf, r) //nolint:errcheck // test

	assert.Equal(t, 1, code, "invalid draft should return exit code 1")
	assert.Contains(t, buf.String(), "configuration invalid",
		"the pending report named no verdict")
}

// TestValidateConfigAnswersDiagnosticsAndFails verifies that the answer
// `show config validation` registers carries the diagnostics of a configuration it
// rejects, and that the command still exits 1.
//
// VALIDATES: the verdict is the exit code and the evidence is the payload, so
// `show config validation bad.conf | json` renders the diagnostics and fails.
// PREVENTS: the local-data path dropping the answer of any command that exits
// non-zero, which would have made a rejected config answer nothing at all.
func TestValidateConfigAnswersDiagnosticsAndFails(t *testing.T) {
	dir := t.TempDir()
	configPath := dir + "/broken.conf"
	require.NoError(t, os.WriteFile(configPath, []byte("invalid config syntax"), 0o600))

	payloadAnswer := command.AnswerLocal(dataValidate, commandtest.Args(configPath))
	payload, code := payloadAnswer.Payload, payloadAnswer.Code
	assert.Equal(t, exitInvalid, code, "a rejected configuration must fail")
	require.NotNil(t, payload, "a rejected configuration must still answer its diagnostics")

	encoded, err := json.Marshal(payload)
	require.NoError(t, err)

	var out map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &out))
	assert.Contains(t, out, envelopeKey())
	assert.Contains(t, out, "diagnostics")

	var result diagnostic.ValidateResult
	require.NoError(t, json.Unmarshal(encoded, &result))
	assert.False(t, result.Valid)
	assert.NotEmpty(t, result.Diagnostics)

	// The verdict also reaches the daemon route, where no exit code is seen:
	// one line naming the file and how many diagnostics say why.
	var want strings.Builder
	want.WriteString("error: " + configPath + " is not a valid configuration: ")
	want.WriteString(strconv.Itoa(len(result.Diagnostics)) + " diagnostic(s) in the answer say why\n")
	assert.Equal(t, want.String(), payloadAnswer.Diagnostic)
}

// TestValidateConfigAnswersAValidConfiguration verifies the same path answers a
// verdict and exits 0 when the configuration is usable.
//
// VALIDATES: the valid case answers a record rather than nothing.
// PREVENTS: an empty answer for a good config, which every pipe operator would
// then render as no data.
func TestValidateConfigAnswersAValidConfiguration(t *testing.T) {
	dir := t.TempDir()
	configPath := dir + "/good.conf"
	require.NoError(t, os.WriteFile(configPath, []byte(validConfig), 0o600))

	payloadAnswer := command.AnswerLocal(dataValidate, commandtest.Args(configPath))
	payload, code := payloadAnswer.Payload, payloadAnswer.Code
	require.Equal(t, exitOK, code, payloadAnswer.Diagnostic)
	require.NotNil(t, payload)
	require.Empty(t, payloadAnswer.Diagnostic, "a usable configuration carries no verdict line")

	encoded, err := json.Marshal(payload)
	require.NoError(t, err)

	var result diagnostic.ValidateResult
	require.NoError(t, json.Unmarshal(encoded, &result))
	assert.True(t, result.Valid)
}

// TestValidateConfigNamesABadArgumentCount verifies the answer path refuses a
// second config file by name instead of validating the first and ignoring it.
//
// VALIDATES: the operator's intent is never silently dropped.
// PREVENTS: `show config validation a.conf b.conf` reporting on a.conf alone.
func TestValidateConfigNamesABadArgumentCount(t *testing.T) {
	dir := t.TempDir()
	configPath := dir + "/good.conf"
	require.NoError(t, os.WriteFile(configPath, []byte(validConfig), 0o600))

	payloadAnswer := command.AnswerLocal(dataValidate, commandtest.Args(configPath, configPath))
	payload, code := payloadAnswer.Payload, payloadAnswer.Code
	assert.Nil(t, payload)
	assert.Equal(t, exitError, code)

	payloadAnswer = command.AnswerLocal(dataValidate, commandtest.Args())
	payload, code = payloadAnswer.Payload, payloadAnswer.Code
	assert.Nil(t, payload)
	assert.Equal(t, exitError, code)
}

// TestValidateNamesParseLineOnce verifies a parse refusal's line is held in
// the diagnostic's field and nowhere in its message, for both file formats.
//
// VALIDATES: the operator reads the line number once, and no "parse config"
// on either format: that segment is the loader's, for daemon start and
// reload (spec-operator-errors-name-the-fix AC-5,
// spec-config-enum-refusal-proposes-valid-values AC-24).
// PREVENTS: "line 18: line 18: ..." (every parse error until 2026-10-11) and
// "line 1: parse config: line 1: ..." (a set-format file until this spec).
func TestValidateNamesParseLineOnce(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		line    int
		message string
	}{
		{"set format", "set zzqqxx 1\n", 1, "config contains fields unknown to this build\n"},
		{"stray brace", "system {\n}\n}\n", 3, "this '}' closes no section\n" +
			"every '}' ends a block that a '{' before it opened, and no block is open at this point\n" +
			"fix: delete this '}'"},
	}

	for _, tt := range tests {
		result := runValidation(tt.input, "-")
		if !assert.Len(t, result.Diagnostics, 1, tt.name) {
			continue
		}
		d := result.Diagnostics[0]
		assert.Equal(t, tt.line, d.Line, "%s: line", tt.name)
		assert.True(t, strings.HasPrefix(d.Message, tt.message), "%s: message %q does not open with %q", tt.name, d.Message, tt.message)
		assert.NotContains(t, d.Message, "line ", "%s: message names a line", tt.name)
		assert.NotContains(t, d.Message, "parse config", "%s: the loader's context is daemon start's, not validate's", tt.name)
	}
}

// TestValidateReadsCommandLinePlugins proves AC-3 (Q-2): with the global
// --plugin list recorded, `ze config validate`, `runValidation`, and
// `ValidateContent` each refuse a file whose only selection of
// flowspec-firewall is that record, and accept the same file when the record
// is empty.
//
// VALIDATES: cmdValidate, runValidation, and ValidateContent honor
// config.CommandLinePlugins via VerifyPluginConfig.
// PREVENTS: offline validation and commit doors dropping global --plugin
// selections and accepting a data-plane mismatch that boot refuses.
func TestValidateReadsCommandLinePlugins(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	require.NoError(t, registry.Register(registry.Registration{
		Name:        "interface",
		Description: "test interface selector",
		ConfigRoots: []string{"interface"},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           "/interface/backend",
			Roots:              []string{"interface"},
			SelectsDataPlane:   true,
			RegisteredBackends: func() []string { return []string{"kernel", "vpp"} },
		},
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:        "firewall",
		Description: "test firewall selector",
		ConfigRoots: []string{"firewall", "system/conntrack"},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           "/firewall/backend",
			Roots:              []string{"firewall", "system/conntrack"},
			RegisteredBackends: func() []string { return []string{"kernel", "vpp"} },
		},
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:        "flowspec-firewall",
		Description: "test flowspec firewall producer",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:      "flowspec-firewall",
			Why:             "flowspec-firewall registers firewall tables",
			FollowsSelector: "firewall",
			InUseKind:       registry.DataPlaneInUseSelectedPlugin,
		}},
	}))

	const content = "interface {\n  backend vpp;\n}\n"
	configPath := t.TempDir() + "/site.conf"
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o600))

	// With --plugin ze.flowspec-firewall recorded: all three entries refuse.
	config.RecordCommandLinePlugins([]string{"ze.flowspec-firewall"})
	assert.Equal(t, 1, cmdValidate([]string{"-q", configPath}), "cmdValidate must refuse mismatch from recorded --plugin")

	res := runValidation(content, configPath)
	assert.False(t, res.Valid, "runValidation must refuse mismatch from recorded --plugin")
	require.NotEmpty(t, res.Diagnostics)
	assert.Contains(t, res.Diagnostics[0].Message, "--plugin ze.flowspec-firewall")
	assert.Contains(t, res.Diagnostics[0].Message, "set firewall backend vpp")

	err := ValidateContent(content, configPath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--plugin ze.flowspec-firewall")
	assert.Contains(t, err.Error(), "set firewall backend vpp")

	// With an empty record: the same file is valid at all three entries.
	config.RecordCommandLinePlugins(nil)
	assert.Equal(t, 0, cmdValidate([]string{"-q", configPath}), "cmdValidate must accept file with empty --plugin record")
	res = runValidation(content, configPath)
	assert.True(t, res.Valid, "runValidation must accept file with empty --plugin record: %+v", res.Diagnostics)
	require.NoError(t, ValidateContent(content, configPath))
}

// VALIDATES: AC-17, AC-21, AC-30 -- looking-glass target capability resolution
// distinguishes local file launch (store creatable), local stdin launch (read-only
// store probe without opening a writer), storage inspection failure, daemon
// capability (including memory-backed daemons where filename is only a label),
// and detached backup/artifact editing (explicit plaintext refused, inherited
// TLS emits SeverityInfo outside warnings); also verifies removed `token` leaf
// and `auth-mode token` are refused on both gNMI and LG with no alias.
// PREVENTS: false-green validation on storeless stdin credential-mode LG,
// false-red validation on local file or memory-backed daemons, or silently
// accepting removed pre-rename `token` syntax.
func TestLGValidationTargetCapability(t *testing.T) {
	const inheritedUserLG = `environment {
	looking-glass {
		enabled true;
		auth-mode user;
		server main {
			ip 0.0.0.0;
			port 8443;
		}
	}
}
`
	const explicitPlaintextUserLG = `environment {
	looking-glass {
		enabled true;
		auth-mode user;
		server main {
			ip 0.0.0.0;
			port 8443;
			tls false;
		}
	}
}
`
	const unsetModeLG = `environment {
	looking-glass {
		enabled true;
		server main {
			ip 127.0.0.1;
			port 8443;
		}
	}
}
`

	isolateConfigDir := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		orig := env.Get("ze.config.dir")
		require.NoError(t, env.Set("ze.config.dir", dir))
		t.Cleanup(func() { _ = env.Set("ze.config.dir", orig) })
		return dir
	}

	t.Run("local named file with absent database is allowed", func(t *testing.T) {
		dir := isolateConfigDir(t)
		cfgPath := filepath.Join(dir, "site.conf")
		res := runValidation(inheritedUserLG, cfgPath)
		assert.True(t, res.Valid, "local named file models openExplicitStore: %+v", res.Diagnostics)
		_, statErr := os.Stat(filepath.Join(dir, "database"))
		assert.True(t, os.IsNotExist(statErr), "validation must never create a store directory")
	})

	t.Run("local stdin with absent database refuses non-loopback credential inherited TLS", func(t *testing.T) {
		dir := isolateConfigDir(t)
		res := runValidation(inheritedUserLG, "-")
		assert.False(t, res.Valid, "stdin without a store must refuse non-loopback inherited credential mode")
		found := false
		for i := range res.Diagnostics {
			if res.Diagnostics[i].Code == diagnostic.CodeConfigLGInvalid && strings.Contains(res.Diagnostics[i].Message, "0.0.0.0:8443") {
				found = true
			}
		}
		assert.True(t, found, "expected config-lg-invalid naming 0.0.0.0:8443, got %+v", res.Diagnostics)
		_, statErr := os.Stat(filepath.Join(dir, "database"))
		assert.True(t, os.IsNotExist(statErr), "stdin validation must never create a store directory")
	})

	t.Run("local stdin storage inspection error is reported as storage unavailable", func(t *testing.T) {
		inspectErr := errors.New("permission denied inspecting store")
		vctx := config.LocalStdinValidationContext(func() config.LGTargetCapability {
			return config.LGTargetCapability{Store: config.LGStoreInspectError, InspectErr: inspectErr}
		})
		res := runValidationWithContext(inheritedUserLG, "-", vctx)
		assert.False(t, res.Valid)
		found := false
		for i := range res.Diagnostics {
			if res.Diagnostics[i].Code == diagnostic.CodeDoctorStorageUnavailable && strings.Contains(res.Diagnostics[i].Message, "0.0.0.0:8443") {
				found = true
			}
		}
		assert.True(t, found, "expected doctor-storage-unavailable naming 0.0.0.0:8443, got %+v", res.Diagnostics)
	})

	t.Run("daemon memory store allows inherited TLS even with stdin label", func(t *testing.T) {
		memStore := storage.CreateMemory()
		defer func() { _ = memStore.Close() }()
		t.Cleanup(SetDaemonValidationContext(memStore != nil))

		// validationBytesAnswerWithContext uses daemonOrDetachedValidationContext(); filename is a label only.
		res := runValidationWithContext(inheritedUserLG, "-", daemonOrDetachedValidationContext())
		assert.True(t, res.Valid, "memory-backed daemon can store self-signed TLS: %+v", res.Diagnostics)
	})

	t.Run("storeless daemon refuses inherited TLS even with file path label", func(t *testing.T) {
		t.Cleanup(SetDaemonValidationContext(false))

		res := runValidationWithContext(inheritedUserLG, "/etc/ze/site.conf", daemonOrDetachedValidationContext())
		assert.False(t, res.Valid, "storeless daemon must refuse even when label looks like a file path")
		found := false
		for i := range res.Diagnostics {
			if res.Diagnostics[i].Code == diagnostic.CodeConfigLGInvalid {
				found = true
			}
		}
		assert.True(t, found, "expected config-lg-invalid, got %+v", res.Diagnostics)
	})

	t.Run("detached backup/artifact context enforces static faults and emits info notice for target-dependent inherited TLS", func(t *testing.T) {
		resBad := runValidationWithContext(explicitPlaintextUserLG, "backup.conf", config.DetachedValidationContext())
		assert.False(t, resBad.Valid, "explicit tls false on non-loopback credential mode must fail even when detached")

		resInherited := runValidationWithContext(inheritedUserLG, "backup.conf", config.DetachedValidationContext())
		assert.True(t, resInherited.Valid, "detached inherited TLS must stay publishable: %+v", resInherited.Diagnostics)
		var infoCount, warnCount int
		for i := range resInherited.Diagnostics {
			switch resInherited.Diagnostics[i].Severity {
			case diagnostic.SeverityInfo:
				if strings.Contains(resInherited.Diagnostics[i].Message, "0.0.0.0:8443") {
					infoCount++
				}
			case diagnostic.SeverityWarning:
				warnCount++
			case diagnostic.SeverityError:
				// ValidateContent below judges the errors.
			}
		}
		assert.Equal(t, 1, infoCount, "detached inherited TLS must emit one SeverityInfo notice naming the address")
		assert.Equal(t, 0, warnCount, "detached notice must not become a force-gated warning")
		require.NoError(t, ValidateContent(inheritedUserLG, "backup.conf"))
	})

	t.Run("unset LG auth-mode preserves config-lg-invalid without duplicating", func(t *testing.T) {
		res := runValidationWithContext(unsetModeLG, "site.conf", config.LocalFileValidationContext())
		assert.False(t, res.Valid)
		var count int
		for i := range res.Diagnostics {
			assert.NotEqual(t, "config-validator-unavailable", res.Diagnostics[i].Code,
				"typed scoped LG validation refusal must not collapse to config-validator-unavailable")
			if res.Diagnostics[i].Code == diagnostic.CodeConfigLGInvalid {
				count++
			}
		}
		assert.Equal(t, 1, count, "unset LG auth-mode must produce one config-lg-invalid diagnostic, got %+v", res.Diagnostics)
	})

	t.Run("removed token leaf and auth-mode token are refused with no alias (AC-30)", func(t *testing.T) {
		cases := []struct {
			name string
			cfg  string
		}{
			{"gnmi token leaf", "environment { gnmi { enabled true; token old-secret; server main { ip 127.0.0.1; port 9339; } } }"},
			{"gnmi auth-mode token", "environment { gnmi { enabled true; auth-mode token; secret s; server main { ip 127.0.0.1; port 9339; } } }"},
			{"lg token leaf", "environment { looking-glass { enabled true; auth-mode secret; token old-secret; server main { ip 127.0.0.1; port 8443; } } }"},
			{"lg auth-mode token", "environment { looking-glass { enabled true; auth-mode token; secret s; server main { ip 127.0.0.1; port 8443; } } }"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res := runValidationWithContext(tc.cfg, "test.conf", config.LocalFileValidationContext())
				assert.False(t, res.Valid, "%s must be refused by YANG validation", tc.name)
			})
		}
	})
}
