// Design: docs/architecture/container/network.md -- schema-parsing guard over network sibling doctor fix lines and CodeMeta.Examples

package network

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/doctor/yang"
	_ "github.com/ze-software/ze/internal/component/firewall/yang"
	_ "github.com/ze-software/ze/internal/component/sysctl/yang"
	_ "github.com/ze-software/ze/internal/plugins/addressgroup/yang"
	_ "github.com/ze-software/ze/internal/plugins/explain/yang"
	_ "github.com/ze-software/ze/internal/plugins/firewall/nft"
)

// firewallChainPrefix declares the parent table and chain so set statements
// returned by acceptingTerm parse against the full firewall schema.
const firewallChainPrefix = "set firewall table wan family inet\n" +
	"set firewall table wan chain forward type filter\n" +
	"set firewall table wan chain forward hook forward\n" +
	"set firewall table wan chain forward priority 0\n" +
	"set firewall table wan chain forward policy drop\n"

// networkFixProseAllowlist lists exact non-command prose fix segments emitted
// by network doctor checks, with the reason each segment is not YANG-parsed.
var networkFixProseAllowlist = map[string]string{
	"re-apply the configuration with commit":                                "prose suffix of fixReapplyBridge (command prefix validated separately)",
	"rename the conflicting container network or remove the foreign device": "manual remediation prose for unnamed foreign bridge conflict",
	"rename container network lan or remove device zcn-lan":                 "manual remediation prose for named foreign bridge conflict",
	"rename the conflicting container network or remove device foreigndev":  "manual remediation prose for non-prefixed foreign device conflict",
	"commit now": "interactive ze config edit commit directive ending acceptingTerm",
}

var networkPlaceholderValues = map[string]string{
	"ADDRESS": "192.0.2.53",
	"PREFIX":  "10.99.0.0/24",
}

func substituteNetworkPlaceholders(line string) string {
	tokens := strings.Fields(line)
	for i, tok := range tokens {
		if replacement, ok := networkPlaceholderValues[tok]; ok {
			tokens[i] = replacement
		}
	}
	return strings.Join(tokens, " ")
}

func splitNetworkFixSegments(raw string) []string {
	var out []string
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "; ") {
			for part := range strings.SplitSeq(trimmed, "; ") {
				p := strings.TrimSpace(part)
				if p != "" {
					out = append(out, p)
				}
			}
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func isNetworkConfigStatement(segment string) bool {
	if strings.HasPrefix(segment, "set ") {
		return true
	}
	return strings.HasPrefix(segment, "delete ")
}

func isNetworkOperationalCommand(segment string) bool {
	if strings.HasPrefix(segment, "ze ") {
		return true
	}
	for _, verb := range []string{"show ", "request ", "create ", "update ", "clear ", "monitor "} {
		if strings.HasPrefix(segment, verb) {
			return true
		}
	}
	return false
}

func validateNetworkConfigLine(schema *config.Schema, segment string) error {
	normalized := substituteNetworkPlaceholders(segment)
	input := normalized
	if strings.HasPrefix(normalized, "set firewall table wan chain forward term ") {
		input = firewallChainPrefix + normalized
	}
	_, err := config.ParseSetFormat(schema, input, config.FormatSet)
	return err
}

func validateNetworkOperationalLine(cmdMeta configyang.CommandMetadata, segment string) error {
	trimmed := strings.TrimPrefix(segment, "ze ")
	normalized := substituteNetworkPlaceholders(trimmed)
	cmdText, _ := command.ParsePipe(normalized)
	_, pipeAt, quoteOpen, err := command.ScanInvocation(normalized)
	if err != nil {
		return fmt.Errorf("scan invocation %q: %w", segment, err)
	}
	if quoteOpen {
		return fmt.Errorf("unclosed quote in %q", segment)
	}
	words, _, _, err := command.ScanInvocation(cmdText)
	if err != nil {
		return fmt.Errorf("scan command %q: %w", cmdText, err)
	}
	if len(words) == 0 {
		return fmt.Errorf("empty command %q", segment)
	}
	bestPath := ""
	bestLen := 0
	for n := len(words); n >= 1; n-- {
		candidate := strings.Join(words[:n], " ")
		if cmdMeta.Declared[candidate] {
			bestPath = candidate
			bestLen = n
			break
		}
	}
	if bestPath == "" {
		return fmt.Errorf("command %q does not match any declared YANG command path", cmdText)
	}
	rest := words[bestLen:]
	defs := cmdMeta.ArgDefs[bestPath]
	if len(rest) > 0 {
		if len(defs) == 0 {
			return fmt.Errorf("command %q takes no arguments, got unexpected positional arg(s) %v", bestPath, rest)
		}
		validated, err := command.ValidateCommandArgs(bestPath, rest, defs, nil)
		if err != nil {
			return fmt.Errorf("command %q args %v refused: %w", bestPath, rest, err)
		}
		boundPositional := 0
		for i := range defs {
			if _, found := validated.Positional(defs[i].Name()); found {
				boundPositional++
			}
		}
		if len(validated.PositionalTokens()) > boundPositional {
			return fmt.Errorf("command %q received extra unbound positional arg(s): %v", bestPath, validated.PositionalTokens())
		}
	}
	if pipeAt >= 0 {
		var globalParts []string
		pipeTail := strings.TrimSpace(normalized[pipeAt+1:])
		for part := range strings.SplitSeq(pipeTail, "|") {
			trimmedPart := strings.TrimSpace(part)
			pipeWords := strings.Fields(trimmedPart)
			if len(pipeWords) == 0 {
				continue
			}
			if pipeWords[0] != "limit" {
				globalParts = append(globalParts, trimmedPart)
				continue
			}
			if len(pipeWords) < 3 {
				return fmt.Errorf("pipe | limit on %q requires key and value, got %v", bestPath, pipeWords[1:])
			}
			key := pipeWords[1]
			allowed := false
			for _, filter := range command.PipeFiltersForCommand(bestPath) {
				if filter.Name != "limit" {
					continue
				}
				if slices.Contains(filter.Keys, key) {
					allowed = true
					break
				}
			}
			if !allowed {
				return fmt.Errorf("pipe | limit %s is not registered on command %q", key, bestPath)
			}
		}
		if len(globalParts) > 0 {
			_, globalOps := command.ParsePipe(bestPath + " | " + strings.Join(globalParts, " | "))
			if msg := command.ValidatePipes(globalOps); msg != "" {
				return fmt.Errorf("invalid pipe in %q: %s", segment, msg)
			}
		}
	}
	return nil
}

// TestNetworkDoctorFixLinesParseAgainstSchema validates every Fix string
// emitted by the 8 network sibling doctor checks (plus acceptingTerm,
// indeterminateFix, and refuseAttach) and every CodeMeta.Examples entry in
// diagnosticCodes against the merged config and command YANG schemas.
//
// VALIDATES: spec-container-7-followup F-5 (AC-4) for internal/plugins/container/network.
// PREVENTS: stale command/config syntax or dropped "ze " prefixes in network
// doctor findings.
func TestNetworkDoctorFixLinesParseAgainstSchema(t *testing.T) {
	cfgSchema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load merged config YANG schema: %v", err)
	}
	resolved, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("load merged YANG modules: %v", err)
	}
	cmdMeta := configyang.BuildCommandMetadata(resolved)

	// Negative controls prove stale paths and retired positional narrowing fail.
	if err := validateNetworkConfigLine(cfgSchema, "set system sysctl net.ipv4.conf.all.forwarding 1"); err == nil {
		t.Fatal("negative control: parser accepted stale 'set system sysctl' path")
	}
	if err := validateNetworkOperationalLine(cmdMeta, "show firewall group dyn_targets"); err == nil {
		t.Fatal("negative control: command checker accepted retired positional 'show firewall group <g>'")
	}
	if err := validateNetworkOperationalLine(cmdMeta, "ze show diagnostic doctor-container-port-blocked extra"); err == nil {
		t.Fatal("negative control: command checker accepted extra unbound positional argument")
	}

	entries, err := collectNetworkDoctorFixLines()
	if err != nil {
		t.Fatalf("collect network doctor fix lines: %v", err)
	}
	if checks := newManager().doctorChecks(); len(checks) != 8 {
		t.Fatalf("expected 8 network sibling doctor checks, got %d", len(checks))
	}
	for _, meta := range diagnosticCodes {
		for _, ex := range meta.Examples {
			entries = append(entries, doctorFixEntry{source: "networkCode:" + meta.Code, line: ex})
		}
	}

	usedAllowlist := make(map[string]bool, len(networkFixProseAllowlist))
	for _, entry := range entries {
		for _, segment := range splitNetworkFixSegments(entry.line) {
			if _, ok := networkFixProseAllowlist[segment]; ok {
				usedAllowlist[segment] = true
				continue
			}
			// Runtime check fixes carry the leading "ze " prefix; indeterminateFix
			// matches internal/component/firewall/sourced_doctor.go.
			if !strings.HasPrefix(entry.source, "network:indeterminateFix:") && isNetworkOperationalCommand(segment) {
				if !strings.HasPrefix(segment, "ze ") {
					t.Errorf("%s: operational command missing leading 'ze ': %q", entry.source, segment)
				}
			}
			switch {
			case isNetworkConfigStatement(segment):
				if err := validateNetworkConfigLine(cfgSchema, segment); err != nil {
					t.Errorf("%s: config line %q failed schema parse: %v", entry.source, segment, err)
				}
			case isNetworkOperationalCommand(segment):
				if err := validateNetworkOperationalLine(cmdMeta, segment); err != nil {
					t.Errorf("%s: command line %q failed schema check: %v", entry.source, segment, err)
				}
			default:
				t.Errorf("%s: unrecognized non-allowlisted fix/example line: %q", entry.source, segment)
			}
		}
	}

	for line, reason := range networkFixProseAllowlist {
		if !usedAllowlist[line] {
			t.Errorf("stale allowlist entry (never matched): %q (%s)", line, reason)
		}
	}
}
