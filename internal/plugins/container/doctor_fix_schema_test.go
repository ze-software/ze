// Design: docs/architecture/container/operator-surface.md -- schema-parsing guard over all container, image-store, and network diagnostic code examples and container doctor fix lines

package container_test

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	cmdregistry "github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/doctor"
	_ "github.com/ze-software/ze/internal/component/doctor/yang"
	_ "github.com/ze-software/ze/internal/component/firewall/yang"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/sysctl/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	_ "github.com/ze-software/ze/internal/plugins/addressgroup/yang"
	"github.com/ze-software/ze/internal/plugins/container"
	_ "github.com/ze-software/ze/internal/plugins/explain/yang"
	_ "github.com/ze-software/ze/internal/plugins/firewall/nft"
	_ "github.com/ze-software/ze/internal/plugins/host-cmd/yang"
	_ "github.com/ze-software/ze/internal/plugins/iface/netlink" // The default interface backend, which the config loader requires.
	"github.com/ze-software/ze/internal/plugins/signal"
)

const (
	sampleInstance = "web"
	sampleRef      = "docker.io/library/redis:latest"
	sampleVolume   = "data"
	sampleHost     = "registry.example"
)

// fixProseAllowlist lists exact non-command prose and shell fix lines with the
// reason each line is not parsed directly against the config or command YANG
// schema. Every entry MUST be matched at least once on Linux so stale entries
// fail the test.
var fixProseAllowlist = map[string]string{
	"run the daemon as root, or remove the container block":                                                              "host privilege prose (privilegeFix), not a CLI or config statement",
	"enable overlayfs and fsopen support on this host so container init sealing does not copy the ze binary into memory": "host kernel capability prose (checkContainerSeal), not a CLI or config statement",
	"mount -t cgroup2 none /sys/fs/cgroup":                                                                               "Linux shell command (checkContainerCgroup), not a Ze CLI or config command",
	`echo "+memory +pids +cpu" > /sys/fs/cgroup/cgroup.subtree_control`:                                                  "Linux shell command (checkContainerCgroup), not a Ze CLI or config command",
	"export ZE_DATA_DIR=<ext4-with-prjquota>":                                                                            "Linux shell command (checkContainerStorageQuota), not a Ze CLI or config command",
}

// placeholderValues replaces documented uppercase placeholder tokens before
// config or command parsing so leaf type/pattern checks judge real syntax.
var placeholderValues = map[string]string{
	"ADDRESS":   "192.0.2.53",
	"COUNT":     "256",
	"DIGEST":    "sha256:0123456789abcdef",
	"HOST":      sampleHost,
	"MEBIBYTES": "512",
	"NAME":      sampleInstance,
	"PASSWORD":  "example-secret",
	"PREFIX":    "10.99.0.0/24",
	"REFERENCE": sampleRef,
	"SECONDS":   "15",
	"SIZE":      "1024",
	"VOLUME":    sampleVolume,
}

func substitutePlaceholders(line string) string {
	tokens := strings.Fields(line)
	for i, tok := range tokens {
		if replacement, ok := placeholderValues[tok]; ok {
			tokens[i] = replacement
		}
	}
	return strings.Join(tokens, " ")
}

func isConfigStatement(segment string) bool {
	if strings.HasPrefix(segment, "set ") {
		return true
	}
	return strings.HasPrefix(segment, "delete ")
}

func isOperationalCommand(segment string) bool {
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

func validateConfigLine(schema *config.Schema, segment string) error {
	normalized := substitutePlaceholders(segment)
	_, err := config.ParseSetFormat(schema, normalized, config.FormatSet)
	return err
}

func checkLimitPipe(cmdPath string, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("pipe | limit on %q requires key and value, got %v", cmdPath, args)
	}
	key := args[0]
	for _, filter := range command.PipeFiltersForCommand(cmdPath) {
		if filter.Name != "limit" {
			continue
		}
		if slices.Contains(filter.Keys, key) {
			return nil
		}
	}
	reg := pluginregistry.Lookup(container.PluginName)
	if reg != nil {
		for _, decl := range reg.Pipes {
			if decl.Command != cmdPath {
				continue
			}
			if decl.Name != "limit" {
				continue
			}
			if slices.Contains(decl.Keys, key) {
				return nil
			}
		}
	}
	return fmt.Errorf("pipe | limit %s is not registered on command %q", key, cmdPath)
}

func isCommandPipeFilter(cmdPath string, args []string) bool {
	if len(args) != 1 {
		return false
	}
	name := args[0]
	for _, filter := range command.PipeFiltersForCommand(cmdPath) {
		if filter.Name != name {
			continue
		}
		if filter.Argument == command.ArgNone {
			return true
		}
	}
	reg := pluginregistry.Lookup(container.PluginName)
	if reg != nil {
		for _, decl := range reg.Pipes {
			if decl.Command != cmdPath {
				continue
			}
			if decl.Name != name {
				continue
			}
			if decl.Argument == "none" {
				return true
			}
		}
	}
	return false
}

func validateOperationalLine(cmdMeta configyang.CommandMetadata, segment string) error {
	trimmed := strings.TrimPrefix(segment, "ze ")
	normalized := substitutePlaceholders(trimmed)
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
	// Root CLI commands such as `ze signal reboot` and `ze doctor` are registered outside YANG.
	if cmdregistry.LookupRoot(words[0]) != nil {
		if words[0] == "signal" {
			if len(words) != 2 {
				return fmt.Errorf("ze signal expects one subcommand, got %v", words[1:])
			}
			for _, sub := range signal.Commands() {
				if sub.Name == words[1] {
					return nil
				}
			}
			return fmt.Errorf("unknown ze signal subcommand %q", words[1])
		}
		return nil
	}
	if words[0] == "doctor" {
		for _, root := range cmdregistry.ListRoot() {
			if root.Name == "doctor" {
				if len(words) == 1 {
					return nil
				}
				return fmt.Errorf("ze doctor expects no subcommand here, got %v", words[1:])
			}
		}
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
			if pipeWords[0] == "limit" {
				if err := checkLimitPipe(bestPath, pipeWords[1:]); err != nil {
					return err
				}
				continue
			}
			if isCommandPipeFilter(bestPath, pipeWords) {
				continue
			}
			globalParts = append(globalParts, trimmedPart)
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

func appendCodeExamples(out []container.DoctorFixEntry, prefix string, metas []diagnostic.CodeMeta) []container.DoctorFixEntry {
	for _, meta := range metas {
		for _, ex := range meta.Examples {
			out = append(out, container.DoctorFixEntry{
				Source: prefix + ":" + meta.Code,
				Line:   ex,
			})
		}
	}
	return out
}

// TestContainerDoctorFixLinesParseAgainstSchema validates every fix line and
// CodeMeta.Examples entry across runtimeDoctorChecks, storeDoctorChecks,
// spanningDoctorChecks, Linux host doctor checks, containerDiagnosticCodes,
// storeDiagnosticCodes, and any other doctor-container-* code registered in
// this package's test binary against the merged config and command YANG schemas.
//
// Network sibling doctor checks and network diagnosticCodes are tested in
// internal/plugins/container/network/doctor_fix_schema_test.go so this package
// does not blank-import network (which registers sibling checks and iface YANG
// in init()).
//
// VALIDATES: spec-container-7-followup F-5 (AC-4).
// PREVENTS: stale or misspelled config/command fix lines escaping notice after
// YANG or CLI changes.
func TestContainerDoctorFixLinesParseAgainstSchema(t *testing.T) {
	cfgSchema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load merged config YANG schema: %v", err)
	}
	resolved, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("load merged YANG modules: %v", err)
	}
	cmdMeta := configyang.BuildCommandMetadata(resolved)

	// Negative controls prove the schema checks actually reject stale/invalid lines.
	if err := validateConfigLine(cfgSchema, "set system sysctl net.ipv4.conf.all.forwarding 1"); err == nil {
		t.Fatal("negative control: parser accepted stale 'set system sysctl' path")
	}
	if err := validateConfigLine(cfgSchema, "set container store largest-egg 1"); err == nil {
		t.Fatal("negative control: parser accepted unknown leaf 'largest-egg'")
	}
	if err := validateOperationalLine(cmdMeta, "show firewall group dyn_targets"); err == nil {
		t.Fatal("negative control: command checker accepted retired positional 'show firewall group <g>'")
	}
	if err := validateOperationalLine(cmdMeta, "ze show diagnostic doctor-container-failed extra"); err == nil {
		t.Fatal("negative control: command checker accepted extra unbound positional argument")
	}
	if err := validateOperationalLine(cmdMeta, "ze show container nonexistent"); err == nil {
		t.Fatal("negative control: command checker accepted unknown command")
	}
	if err := validateOperationalLine(cmdMeta, "ze show container log | bogus"); err == nil {
		t.Fatal("negative control: command checker accepted unknown pipe operator")
	}

	// Build a minimal config tree holding one enabled container for Linux host checks.
	hostTree, err := config.ParseSetFormat(cfgSchema, "set container instance "+sampleInstance+" image "+sampleRef, config.FormatSet)
	if err != nil {
		t.Fatalf("build sample container tree: %v", err)
	}

	var entries []container.DoctorFixEntry
	entries = append(entries, container.RuntimeDoctorFixesForTest(sampleInstance)...)
	entries = append(entries, container.StoreDoctorFixesForTest(sampleRef, sampleHost)...)
	entries = append(entries, container.SpanningDoctorFixesForTest(sampleInstance, sampleRef, sampleVolume)...)
	entries = append(entries, container.HostDoctorFixesForTest(hostTree)...)

	containerCodes := container.ContainerDiagnosticCodesForTest()
	storeCodes := container.StoreDiagnosticCodesForTest()
	if len(containerCodes) == 0 || len(storeCodes) == 0 {
		t.Fatalf("expected non-empty diagnostic code tables, got container=%d store=%d",
			len(containerCodes), len(storeCodes))
	}
	if storeChecks := container.StoreDoctorChecksForTest(); len(storeChecks) == 0 {
		t.Fatal("expected non-empty storeDoctorChecks")
	}

	entries = appendCodeExamples(entries, "containerCode", containerCodes)
	entries = appendCodeExamples(entries, "storeCode", storeCodes)

	// Include any other doctor-container-* code registered in this test binary
	// (such as kernelcap codes registered by init()).
	seenCodes := make(map[string]bool, len(containerCodes)+len(storeCodes))
	for _, m := range containerCodes {
		seenCodes[m.Code] = true
	}
	for _, m := range storeCodes {
		seenCodes[m.Code] = true
	}
	for _, code := range diagnostic.AllCodes() {
		if !strings.HasPrefix(code, "doctor-container-") {
			continue
		}
		if seenCodes[code] {
			continue
		}
		meta := diagnostic.Lookup(code)
		if meta == nil {
			continue
		}
		entries = appendCodeExamples(entries, "registeredCode", []diagnostic.CodeMeta{*meta})
	}

	usedAllowlist := make(map[string]bool, len(fixProseAllowlist))
	for _, entry := range entries {
		for line := range strings.SplitSeq(entry.Line, "\n") {
			segment := strings.TrimSpace(line)
			if segment == "" {
				continue
			}
			if _, ok := fixProseAllowlist[segment]; ok {
				usedAllowlist[segment] = true
				continue
			}
			switch {
			case isConfigStatement(segment):
				if err := validateConfigLine(cfgSchema, segment); err != nil {
					t.Errorf("%s: config line %q failed schema parse: %v", entry.Source, segment, err)
				}
			case isOperationalCommand(segment):
				if err := validateOperationalLine(cmdMeta, segment); err != nil {
					t.Errorf("%s: command line %q failed schema check: %v", entry.Source, segment, err)
				}
			default:
				t.Errorf("%s: unrecognized non-allowlisted fix/example line: %q", entry.Source, segment)
			}
		}
	}

	for line, reason := range fixProseAllowlist {
		if !usedAllowlist[line] {
			// On non-Linux hosts, Linux-only host doctor fixes are not emitted.
			if runtime.GOOS != "linux" {
				if strings.Contains(reason, "checkContainerSeal") || strings.Contains(reason, "checkContainerCgroup") || strings.Contains(reason, "checkContainerStorageQuota") || strings.Contains(reason, "privilegeFix") {
					continue
				}
			}
			t.Errorf("stale allowlist entry (never matched): %q (%s)", line, reason)
		}
	}
}
