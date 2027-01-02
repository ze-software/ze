package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConfigVerifyInputMarshal verifies JSON round-trip for ConfigVerifyInput.
//
// VALIDATES: ConfigVerifyInput marshals/unmarshals correctly with kebab-case keys.
// PREVENTS: Malformed config-verify RPC payloads on the wire.
func TestConfigVerifyInputMarshal(t *testing.T) {
	t.Parallel()

	input := ConfigVerifyInput{
		Sections: []ConfigSection{
			{Root: "bgp", Data: `{"router-id":"1.2.3.4"}`},
			{Root: "hub", Data: `{"bind":"0.0.0.0:179"}`},
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var decoded ConfigVerifyInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Sections, 2)
	assert.Equal(t, "bgp", decoded.Sections[0].Root)
	assert.Equal(t, `{"router-id":"1.2.3.4"}`, decoded.Sections[0].Data)
	assert.Equal(t, "hub", decoded.Sections[1].Root)
}

// TestDoctorCheckDeclJSON verifies JSON round-trip for DoctorCheckDecl with kebab-case keys.
func TestDoctorCheckDeclJSON(t *testing.T) {
	t.Parallel()

	decl := DoctorCheckDecl{
		Name:         "rpki-cache-reachable",
		Phase:        DoctorPhasePostConfig,
		Order:        100,
		Dependencies: []string{"config-loaded"},
		Platforms:    []string{"any"},
		Codes:        []string{"doctor-rpki-cache-unreachable"},
	}

	data, err := json.Marshal(decl)
	require.NoError(t, err)

	// Verify kebab-case wire keys
	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Contains(t, raw, "name")
	assert.Contains(t, raw, "phase")
	assert.Contains(t, raw, "order")
	assert.Contains(t, raw, "dependencies")
	assert.Contains(t, raw, "platforms")
	assert.Contains(t, raw, "codes")
	assert.NotContains(t, raw, "Name")

	// Round-trip
	var decoded DoctorCheckDecl
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, "rpki-cache-reachable", decoded.Name)
	assert.Equal(t, DoctorPhasePostConfig, decoded.Phase)
	assert.Equal(t, 100, decoded.Order)
	assert.Equal(t, []string{"config-loaded"}, decoded.Dependencies)
	assert.Equal(t, []string{"any"}, decoded.Platforms)
	assert.Equal(t, []string{"doctor-rpki-cache-unreachable"}, decoded.Codes)
}

// TestDoctorCheckDeclOmitempty verifies omitempty fields are omitted when zero.
func TestDoctorCheckDeclOmitempty(t *testing.T) {
	t.Parallel()

	decl := DoctorCheckDecl{
		Name:  "simple-check",
		Phase: DoctorPhasePreConfig,
		Codes: []string{"doctor-simple-fail"},
	}

	data, err := json.Marshal(decl)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.NotContains(t, raw, "order")
	assert.NotContains(t, raw, "dependencies")
	assert.NotContains(t, raw, "platforms")
}

// TestDeclareRegistrationInputDoctorChecks verifies doctor-checks field in DeclareRegistrationInput.
func TestDeclareRegistrationInputDoctorChecks(t *testing.T) {
	t.Parallel()

	input := DeclareRegistrationInput{
		DoctorChecks: []DoctorCheckDecl{
			{
				Name:  "my-check",
				Phase: DoctorPhasePostConfig,
				Codes: []string{"doctor-my-fail"},
			},
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Contains(t, raw, "doctor-checks")

	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.DoctorChecks, 1)
	assert.Equal(t, "my-check", decoded.DoctorChecks[0].Name)
}

// TestDeclareRegistrationInputNoDoctorChecks verifies backward compat: no doctor-checks field.
func TestDeclareRegistrationInputNoDoctorChecks(t *testing.T) {
	t.Parallel()

	data := []byte(`{"commands":[{"name":"test-cmd"}]}`)
	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Empty(t, decoded.DoctorChecks)
	assert.Len(t, decoded.Commands, 1)
}

// TestEnrichShowInputJSON verifies JSON round-trip for EnrichShowInput preserves base map.
func TestEnrichShowInputJSON(t *testing.T) {
	t.Parallel()

	input := EnrichShowInput{
		Command: "show subscriber detail",
		Key:     "cos",
		Mode:    "detail",
		Base: map[string]any{
			"id":    "s1",
			"state": "active",
			"vlan":  float64(100),
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var decoded EnrichShowInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, "show subscriber detail", decoded.Command)
	assert.Equal(t, "cos", decoded.Key)
	assert.Equal(t, "detail", decoded.Mode)
	assert.Equal(t, "s1", decoded.Base["id"])
	assert.Equal(t, "active", decoded.Base["state"])
	assert.Equal(t, float64(100), decoded.Base["vlan"])
}

// TestEnrichShowOutputJSON verifies JSON round-trip for EnrichShowOutput.
func TestEnrichShowOutputJSON(t *testing.T) {
	t.Parallel()

	output := EnrichShowOutput{
		Data: map[string]any{
			"cos-profile": "residential",
			"speed":       float64(1000),
		},
	}

	data, err := json.Marshal(output)
	require.NoError(t, err)

	var decoded EnrichShowOutput
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, "residential", decoded.Data["cos-profile"])
	assert.Equal(t, float64(1000), decoded.Data["speed"])
}

// TestDeclareRegistrationInputEnrichers verifies enrichers field in DeclareRegistrationInput.
func TestDeclareRegistrationInputEnrichers(t *testing.T) {
	t.Parallel()

	input := DeclareRegistrationInput{
		Enrichers: []EnricherDecl{
			{Command: "show subscriber detail", Key: "cos"},
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Contains(t, raw, "enrichers")

	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Enrichers, 1)
	assert.Equal(t, "show subscriber detail", decoded.Enrichers[0].Command)
	assert.Equal(t, "cos", decoded.Enrichers[0].Key)
}

// TestDeclareRegistrationInputNoEnrichers verifies backward compat: no enrichers field.
func TestDeclareRegistrationInputNoEnrichers(t *testing.T) {
	t.Parallel()

	data := []byte(`{"commands":[{"name":"test-cmd"}]}`)
	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Empty(t, decoded.Enrichers)
	assert.Len(t, decoded.Commands, 1)
}

// TestDeclareRegistrationInputCommandShapes verifies the three answer-shape
// fields survive the Stage 1 message with their values intact, under
// kebab-case wire keys.
//
// VALIDATES: shape, columns and address-fields round-trip through DeclareRegistrationInput.
// PREVENTS: A plugin's declaration reaching the engine with a field dropped or renamed.
func TestDeclareRegistrationInputCommandShapes(t *testing.T) {
	t.Parallel()

	input := DeclareRegistrationInput{
		Commands: []CommandDecl{{
			Name:          "show bgp rpki cache",
			Shape:         "tab",
			Columns:       []string{"address", "port", "state"},
			AddressFields: []string{"address"},
		}},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	commands, ok := raw["commands"].([]any)
	require.True(t, ok)
	require.Len(t, commands, 1)
	command, ok := commands[0].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, command, "shape")
	assert.Contains(t, command, "columns")
	assert.Contains(t, command, "address-fields")

	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Commands, 1)
	assert.Equal(t, "tab", decoded.Commands[0].Shape)
	assert.Equal(t, []string{"address", "port", "state"}, decoded.Commands[0].Columns)
	assert.Equal(t, []string{"address"}, decoded.Commands[0].AddressFields)
}

// TestDeclareRegistrationInputDefaultSelectorChoices verifies the ordered
// choices of a default selector survive the Stage 1 message, each key with its
// own kind, under the kebab-case wire key, and that a choice with no own kind
// sends no kind member.
//
// VALIDATES: default-selector-choices round-trips through DeclareRegistrationInput in order.
// PREVENTS: An external plugin's choices reaching the engine reordered, with a
// kind dropped, or under another key, so the word would go to another key.
func TestDeclareRegistrationInputDefaultSelectorChoices(t *testing.T) {
	t.Parallel()

	choices := []SelectorChoiceDecl{
		{Key: "covering"},
		{Key: "exact"},
		{Key: "prefix", Kind: "ip-prefix-fragment"},
	}
	input := DeclareRegistrationInput{
		Commands: []CommandDecl{{Name: "show widget", DefaultSelectorChoices: choices}},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)
	assert.Contains(t, string(data),
		`"default-selector-choices":[{"key":"covering"},{"key":"exact"},{"key":"prefix","kind":"ip-prefix-fragment"}]`)
	assert.NotContains(t, string(data), `"default-selector":`)

	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Commands, 1)
	assert.Equal(t, choices, decoded.Commands[0].DefaultSelectorChoices)
	assert.Empty(t, decoded.Commands[0].DefaultSelector)
}

// TestDeclareRegistrationInputNoCommandShapes verifies backward compat: a
// command that declares none of the three unmarshals to the zero values, and
// marshals back to the message a plugin built before the fields existed sends.
func TestDeclareRegistrationInputNoCommandShapes(t *testing.T) {
	t.Parallel()

	data := []byte(`{"commands":[{"name":"test-cmd"}]}`)
	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Commands, 1)
	assert.Empty(t, decoded.Commands[0].Shape)
	assert.Empty(t, decoded.Commands[0].Columns)
	assert.Empty(t, decoded.Commands[0].AddressFields)

	out, err := json.Marshal(decoded)
	require.NoError(t, err)
	assert.JSONEq(t, string(data), string(out))
}

// TestConfigApplyInputMarshal verifies JSON round-trip for ConfigApplyInput.
//
// VALIDATES: ConfigApplyInput with ConfigDiffSection marshals/unmarshals correctly.
// PREVENTS: Malformed config-apply RPC payloads on the wire.
func TestConfigApplyInputMarshal(t *testing.T) {
	t.Parallel()

	input := ConfigApplyInput{
		Sections: []ConfigDiffSection{
			{
				Root:    "bgp",
				Added:   `{"peer":{"new-peer":{"address":"10.0.0.1"}}}`,
				Removed: `{"peer":{"old-peer":{}}}`,
				Changed: `{"router-id":"5.6.7.8"}`,
			},
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var decoded ConfigApplyInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Sections, 1)
	assert.Equal(t, "bgp", decoded.Sections[0].Root)
	assert.Equal(t, `{"peer":{"new-peer":{"address":"10.0.0.1"}}}`, decoded.Sections[0].Added)
	assert.Equal(t, `{"peer":{"old-peer":{}}}`, decoded.Sections[0].Removed)
	assert.Equal(t, `{"router-id":"5.6.7.8"}`, decoded.Sections[0].Changed)
}

// TestConfigDiffSectionMarshal verifies JSON round-trip for ConfigDiffSection.
//
// VALIDATES: ConfigDiffSection omits empty fields correctly.
// PREVENTS: Unnecessary empty fields bloating the JSON payload.
func TestConfigDiffSectionMarshal(t *testing.T) {
	t.Parallel()

	// Only added, no removed/changed
	section := ConfigDiffSection{
		Root:  "bgp",
		Added: `{"peer":{"p1":{}}}`,
	}

	data, err := json.Marshal(section)
	require.NoError(t, err)

	// Verify omitempty works — removed and changed should not appear
	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Contains(t, raw, "root")
	assert.Contains(t, raw, "added")
	assert.NotContains(t, raw, "removed")
	assert.NotContains(t, raw, "changed")

	// Round-trip
	var decoded ConfigDiffSection
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, "bgp", decoded.Root)
	assert.Equal(t, `{"peer":{"p1":{}}}`, decoded.Added)
	assert.Empty(t, decoded.Removed)
	assert.Empty(t, decoded.Changed)
}

// VALIDATES: AC-97 carries a command's two independent help texts only in
// its module, including when the author declares no explanation.
// PREVENTS: an SDK reintroducing a second text, flag or usage on the wire.
func TestCommandDeclCarriesHelpOnlyInItsModule(t *testing.T) {
	t.Parallel()

	for _, explanation := range []string{"", `description "Each row is one widget.";`} {
		module := `module widget-cmd {
 namespace "urn:widget"; prefix w;
 import ze-extensions { prefix ze; }
 container show { config false;
  container widget { ze:command "w:list"; ze:help "Show the widget table."; ` + explanation + ` }
 }
}`
		decl := DeclareRegistrationInput{
			ProtocolVersion: ProtocolVersion,
			Commands:        []CommandDecl{{Name: "show widget", Completable: true}},
			Schemas:         []SchemaDecl{{Module: "widget-cmd", Namespace: "urn:widget", YANGText: module}},
		}
		encoded, err := json.Marshal(&decl)
		require.NoError(t, err)
		var wire struct {
			Commands []map[string]json.RawMessage `json:"commands"`
			Schemas  []map[string]json.RawMessage `json:"schemas"`
		}
		require.NoError(t, json.Unmarshal(encoded, &wire))
		require.Len(t, wire.Commands, 1)
		require.Len(t, wire.Schemas, 1)
		assert.JSONEq(t, `"show widget"`, string(wire.Commands[0]["name"]))
		for _, key := range []string{"short-help", "description", "help", "hidden", "args"} {
			assert.NotContains(t, wire.Commands[0], key)
		}
		var text string
		require.NoError(t, json.Unmarshal(wire.Schemas[0]["yang-text"], &text))
		assert.Equal(t, module, text)
		decoded, err := DecodeDeclaration("widget", encoded)
		require.NoError(t, err)
		assert.Equal(t, decl, decoded)
	}
}

// TestDoctorPhaseRuntimeValid verifies the runtime phase is part of the one
// phase declaration, and an unknown phase still answers invalid.
//
// VALIDATES: DoctorPhaseRuntime is "runtime" and Valid accepts it.
// PREVENTS: a plugin declaring a runtime check refused at Stage 1.
func TestDoctorPhaseRuntimeValid(t *testing.T) {
	t.Parallel()

	assert.Equal(t, DoctorCheckPhase("runtime"), DoctorPhaseRuntime)
	assert.True(t, DoctorPhaseRuntime.Valid())
	assert.False(t, DoctorCheckPhase("live").Valid())
}

// TestDoctorCheckDiagnosticFix verifies the fix key on a doctor-check answer:
// present when the check names a fix, absent when it names none.
//
// VALIDATES: DoctorCheckDiagnostic.Fix round-trips under the "fix" key, omitempty.
// PREVENTS: a plugin's fix command dropped on the wire.
func TestDoctorCheckDiagnosticFix(t *testing.T) {
	t.Parallel()

	withFix := DoctorCheckDiagnostic{
		Code:     "doctor-rpki-cache-unreachable",
		Severity: "warning",
		Message:  "RPKI cache 192.0.2.1 does not answer",
		Fix:      "show rpki cache",
	}
	data, err := json.Marshal(withFix)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Equal(t, "show rpki cache", raw["fix"])

	var decoded DoctorCheckDiagnostic
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, withFix, decoded)

	data, err = json.Marshal(DoctorCheckDiagnostic{Code: "doctor-x", Severity: "error", Message: "m"})
	require.NoError(t, err)
	raw = map[string]any{}
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.NotContains(t, raw, "fix")
}

// TestDeclareRegistrationInputDriftSubsystems verifies Stage 1 drift-subsystems
// serialization under its kebab-case wire key and omitempty behavior when unset.
//
// VALIDATES: DeclareRegistrationInput.DriftSubsystems round-trips under "drift-subsystems".
// PREVENTS: Stage 1 drift subsystem declarations being dropped or misnamed on the wire.
func TestDeclareRegistrationInputDriftSubsystems(t *testing.T) {
	t.Parallel()

	input := DeclareRegistrationInput{
		DriftSubsystems: []string{"firewall", "interface"},
		ManualDriftSubsystems: map[string]string{
			"firewall": "pauses forwarding while dumping firewall state",
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Contains(t, raw, "drift-subsystems")
	assert.NotContains(t, raw, "DriftSubsystems")
	assert.Contains(t, raw, "manual-drift-subsystems")
	assert.NotContains(t, raw, "ManualDriftSubsystems")

	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, []string{"firewall", "interface"}, decoded.DriftSubsystems)
	assert.Equal(t, map[string]string{
		"firewall": "pauses forwarding while dumping firewall state",
	}, decoded.ManualDriftSubsystems)

	emptyData, err := json.Marshal(DeclareRegistrationInput{Commands: []CommandDecl{{Name: "show test"}}})
	require.NoError(t, err)
	var emptyRaw map[string]any
	require.NoError(t, json.Unmarshal(emptyData, &emptyRaw))
	assert.NotContains(t, emptyRaw, "drift-subsystems")
	assert.NotContains(t, emptyRaw, "manual-drift-subsystems")
}

// TestDriftCheckInputOutputJSON verifies JSON round-trip and omitempty keys for
// DriftCheckInput, DriftCheckOutput, and DriftFinding.
//
// VALIDATES: drift-check RPC wire types round-trip with exact kebab/lowercase keys.
// PREVENTS: Malformed or mismatched drift-check RPC payloads across process boundaries.
func TestDriftCheckInputOutputJSON(t *testing.T) {
	t.Parallel()

	in := DriftCheckInput{Subsystem: "fib-kernel"}
	inBytes, err := json.Marshal(in)
	require.NoError(t, err)
	var inRaw map[string]any
	require.NoError(t, json.Unmarshal(inBytes, &inRaw))
	assert.Equal(t, "fib-kernel", inRaw["subsystem"])
	var inDecoded DriftCheckInput
	require.NoError(t, json.Unmarshal(inBytes, &inDecoded))
	assert.Equal(t, in, inDecoded)

	out := DriftCheckOutput{
		Subsystem: "firewall",
		Status:    "drifted",
		Checked:   5,
		Drifted:   2,
		Truncated: true,
		Findings: []DriftFinding{
			{
				Subject:  "table ze_filter",
				Kind:     "missing",
				Expected: "present",
				Actual:   "absent",
				Detail:   "table missing from nftables",
			},
			{
				Subject: "table ze_stale",
				Kind:    "extra",
			},
		},
		Error: "partial",
	}

	outBytes, err := json.Marshal(out)
	require.NoError(t, err)

	var outRaw map[string]any
	require.NoError(t, json.Unmarshal(outBytes, &outRaw))
	assert.Equal(t, "firewall", outRaw["subsystem"])
	assert.Equal(t, "drifted", outRaw["status"])
	assert.Equal(t, float64(5), outRaw["checked"])
	assert.Equal(t, float64(2), outRaw["drifted"])
	assert.Equal(t, true, outRaw["truncated"])
	assert.Equal(t, "partial", outRaw["error"])

	findingsRaw, ok := outRaw["findings"].([]any)
	require.True(t, ok)
	require.Len(t, findingsRaw, 2)
	secondFinding, ok := findingsRaw[1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "table ze_stale", secondFinding["subject"])
	assert.Equal(t, "extra", secondFinding["kind"])
	assert.NotContains(t, secondFinding, "expected")
	assert.NotContains(t, secondFinding, "actual")
	assert.NotContains(t, secondFinding, "detail")

	var outDecoded DriftCheckOutput
	require.NoError(t, json.Unmarshal(outBytes, &outDecoded))
	assert.Equal(t, out, outDecoded)

	cleanOut := DriftCheckOutput{
		Subsystem: "interface",
		Status:    "clean",
		Checked:   4,
		Findings:  []DriftFinding{},
	}
	cleanBytes, err := json.Marshal(cleanOut)
	require.NoError(t, err)
	var cleanRaw map[string]any
	require.NoError(t, json.Unmarshal(cleanBytes, &cleanRaw))
	assert.NotContains(t, cleanRaw, "truncated")
	assert.NotContains(t, cleanRaw, "error")
	cleanFindings, ok := cleanRaw["findings"].([]any)
	require.True(t, ok)
	assert.Empty(t, cleanFindings)
}

// TestCommandDeclFailuresRoundTripAndOmitEmpty verifies that CommandDecl.Failures
// and CommandFailureDecl round-trip with exact lowercase JSON keys and omit empty
// optional fields.
//
// VALIDATES: AC-1 wire contract keys (failures, message, why, fix) and omitempty
// on absent Failures and Why.
// PREVENTS: Wire key drift or empty optional keys leaking onto Stage 1 payloads.
func TestCommandDeclFailuresRoundTripAndOmitEmpty(t *testing.T) {
	t.Parallel()

	input := DeclareRegistrationInput{
		Commands: []CommandDecl{
			{
				Name: "clear bgp rib out-excluding-owner",
				Failures: []CommandFailureDecl{
					{
						Message: "selected output dispatcher failed fatally",
						Why:     "The dispatcher stopped deciding output for every destination, so no refresh can settle.",
						Fix:     "ze request plugin restart bgp-rib",
					},
					{
						Message: "an ordinary destination has no deciding refresh worker",
						Fix:     "ze show rib bgp status",
					},
				},
			},
			{
				Name: "show rib bgp status",
			},
			{
				Name:     "show rib bgp summary",
				Failures: []CommandFailureDecl{},
			},
		},
	}

	data, err := json.Marshal(input)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	commands, ok := raw["commands"].([]any)
	require.True(t, ok)
	require.Len(t, commands, 3)

	firstCmd, ok := commands[0].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, firstCmd, "failures")
	assert.NotContains(t, firstCmd, "Failures")

	rawFailures, ok := firstCmd["failures"].([]any)
	require.True(t, ok)
	require.Len(t, rawFailures, 2)

	firstFailure, ok := rawFailures[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "selected output dispatcher failed fatally", firstFailure["message"])
	assert.Equal(t, "The dispatcher stopped deciding output for every destination, so no refresh can settle.", firstFailure["why"])
	assert.Equal(t, "ze request plugin restart bgp-rib", firstFailure["fix"])
	assert.NotContains(t, firstFailure, "Message")
	assert.NotContains(t, firstFailure, "Why")
	assert.NotContains(t, firstFailure, "Fix")

	secondFailure, ok := rawFailures[1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "an ordinary destination has no deciding refresh worker", secondFailure["message"])
	assert.Equal(t, "ze show rib bgp status", secondFailure["fix"])
	assert.NotContains(t, secondFailure, "why", "empty Why must be omitted from wire JSON")

	secondCmd, ok := commands[1].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, secondCmd, "failures", "nil Failures must be omitted from wire JSON")

	thirdCmd, ok := commands[2].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, thirdCmd, "failures", "empty Failures slice must be omitted from wire JSON")

	var decoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Len(t, decoded.Commands, 3)
	assert.Equal(t, input.Commands[0].Failures, decoded.Commands[0].Failures)
	assert.Empty(t, decoded.Commands[1].Failures)
	assert.Empty(t, decoded.Commands[2].Failures)

	legacy := []byte(`{"commands":[{"name":"show version"}]}`)
	var legacyDecoded DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(legacy, &legacyDecoded))
	require.Len(t, legacyDecoded.Commands, 1)
	assert.Empty(t, legacyDecoded.Commands[0].Failures)
	reencoded, err := json.Marshal(legacyDecoded)
	require.NoError(t, err)
	assert.JSONEq(t, string(legacy), string(reencoded))
}

// TestDeclareRegistrationInputRoutingDistance verifies Stage 1 routing-distance
// fields round-trip under kebab-case JSON keys and omit cleanly when unset.
//
// VALIDATES: RoutingDistanceKey ("routing-distance-key") and
// DeferRoutingActivate ("defer-routing-activate") round-trip through
// DeclareRegistrationInput and DecodeDeclaration, while older declarations
// omitting both decode cleanly with zero values.
// PREVENTS: Stage 1 wire drift or strict-decoder rejection of routing apply
// ordering declarations.
func TestDeclareRegistrationInputRoutingDistance(t *testing.T) {
	input := DeclareRegistrationInput{
		ProtocolVersion:      ProtocolVersion,
		RoutingDistanceKey:   "ospf",
		DeferRoutingActivate: true,
	}
	data, err := json.Marshal(input)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Equal(t, "ospf", raw["routing-distance-key"])
	assert.Equal(t, true, raw["defer-routing-activate"])

	decoded, err := DecodeDeclaration("ospf", data)
	require.NoError(t, err)
	assert.Equal(t, "ospf", decoded.RoutingDistanceKey)
	assert.True(t, decoded.DeferRoutingActivate)

	emptyData, err := json.Marshal(DeclareRegistrationInput{ProtocolVersion: ProtocolVersion})
	require.NoError(t, err)
	var emptyRaw map[string]any
	require.NoError(t, json.Unmarshal(emptyData, &emptyRaw))
	assert.NotContains(t, emptyRaw, "routing-distance-key")
	assert.NotContains(t, emptyRaw, "defer-routing-activate")
}
