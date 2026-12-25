// Design: docs/architecture/core-design.md -- ExaBGP env file migration
// Overview: migrate.go -- ExaBGP migration orchestration
//
// Implements parsing of ExaBGP INI-format environment files and mapping
// to Ze configuration output. ExaBGP uses Python configparser format
// with [exabgp.<section>] headers and key = value lines.
// Reference: https://github.com/Exa-Networks/exabgp/blob/main/lib/exabgp/environment/setup.py

package migration

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

// sectionLog is the section name for ExaBGP logging config.
const sectionLog = "lo" + "g"

// ExaEnvEntry represents a parsed key-value pair from an ExaBGP env file.
type ExaEnvEntry struct {
	Section string // Section name without "exabgp." prefix (e.g., "daemon", sectionLog)
	Key     string // Key within section (e.g., "user", "packets")
	Value   string // Raw value string
}

// ParseExaBGPEnv parses an ExaBGP INI-format environment file into entries.
// Lines starting with # or ; are comments. Sections are [exabgp.<name>].
// Non-exabgp sections are silently ignored.
func ParseExaBGPEnv(input string) ([]ExaEnvEntry, error) {
	var entries []ExaEnvEntry
	var currentSection string
	seenSection := false

	lineNum := 0
	for line := range strings.SplitSeq(input, "\n") {
		lineNum++
		line = strings.TrimSpace(line)

		// Skip empty lines and comments.
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}

		// Section header (allowing trailing inline # or ; comments).
		if line[0] == '[' {
			if closeIdx := strings.IndexByte(line, ']'); closeIdx > 0 {
				trailing := strings.TrimSpace(line[closeIdx+1:])
				if isSectionTrailingComment(trailing) {
					seenSection = true
					section := strings.TrimSpace(line[1:closeIdx])
					if strings.HasPrefix(section, "exabgp.") {
						currentSection = section[len("exabgp."):]
					} else {
						currentSection = "" // Non-exabgp section, ignore keys.
					}
					continue
				}
			}
		}

		// Key = value.
		keyPart, valuePart, hasEquals := strings.Cut(line, "=")
		if !hasEquals {
			if !seenSection {
				return nil, fmt.Errorf("line %d: key without section: %s", lineNum, line)
			}
			continue
		}

		if !seenSection {
			return nil, fmt.Errorf("line %d: key without section: %s", lineNum, line)
		}

		// Skip keys in non-exabgp sections.
		if currentSection == "" {
			continue
		}

		key := strings.TrimSpace(keyPart)
		value := strings.TrimSpace(valuePart)

		entries = append(entries, ExaEnvEntry{
			Section: currentSection,
			Key:     key,
			Value:   value,
		})
	}

	return entries, nil
}

// MapEnvToZe converts parsed ExaBGP env entries to Ze configuration output.
// Returns a string with Ze config lines and comments for unsupported keys.
// ExaBGP logging compatibility is dropped: every `[exabgp.log]` key emits a
// `# log.<key> = <value> -- no longer supported` comment while surviving keys
// such as `api.ack`, `api.version`, `daemon.*`, and `bgp.openwait` still
// migrate to Ze configuration blocks.
func MapEnvToZe(entries []ExaEnvEntry) string {
	var b textbuf.Buffer
	var tb textbuf.Buffer
	var configLines []string

	for _, e := range entries {
		fullKey := tb.Reset().Str(e.Section).Byte('.').Str(e.Key).String()

		if e.Section == sectionLog {
			b.Str("# ").Str(fullKey).Str(" = ").Str(e.Value).Str(" -- no longer supported\n")
			continue
		}

		if !mapEnvKnownKey(fullKey, e.Value, &b, &configLines) {
			b.Str("# ").Str(fullKey).Str(" = ").Str(e.Value).Str(" -- unknown ExaBGP setting\n")
		}
	}

	for _, line := range configLines {
		b.Str(line).Byte('\n')
	}

	return b.String()
}

// mapEnvKnownKey handles a single env key, writing output to b or appending to configLines.
// Returns true if the key was recognized, false otherwise.
//
// Post spec-env-cleanup: surviving ExaBGP keys emit a Ze YANG block; dropped
// keys emit `# <key> = <value> -- no longer supported` so the operator can
// audit the file.
func mapEnvKnownKey(fullKey, value string, b *textbuf.Buffer, configLines *[]string) bool {
	// Surviving keys -- emit YANG under `environment { ... }`.
	switch fullKey {
	case "daemon.user":
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    daemon {\n        user %s;\n    }\n}", value))
		return true
	case "daemon.pid":
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    daemon {\n        pid %s;\n    }\n}", value))
		return true
	case "bgp.openwait":
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    bgp {\n        openwait %s;\n    }\n}", value))
		return true
	case "tcp.delay":
		// ExaBGP tcp.delay was minutes; Ze announce-delay is a duration.
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    bgp {\n        announce-delay %sm;  # converted from tcp.delay (minutes)\n    }\n}", value))
		return true
	case "debug.pprof":
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    pprof %s;\n}", value))
		return true
	case "api.version":
		// ExaBGP reads 0 as auto (environment/parsing.py, api_version); ze's
		// leaf spells it auto. A value ExaBGP refuses is carried unchanged, so
		// the version leaf refuses it by name when the config loads.
		if version, err := bridge.ParseAPIVersion(value); err == nil {
			value = version.String()
		}
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    exabgp {\n        api {\n            version %s;\n        }\n    }\n}", value))
		return true
	case "api.ack":
		*configLines = append(*configLines, fmt.Sprintf("environment {\n    exabgp {\n        api {\n            ack %s;\n        }\n    }\n}", value))
		return true
	}

	// Dropped keys -- explain to the operator.
	dropped := map[string]bool{
		"tcp.bind": true, "tcp.port": true, "tcp.attempts": true, "tcp.acl": true, "tcp.once": true, "tcp.connections": true,
		"bgp.connect": true, "bgp.accept": true,
		"debug.pdb": true, "debug.memory": true, "debug.configuration": true, "debug.selfcheck": true, "debug.route": true, "debug.defensive": true, "debug.rotate": true, "debug.timing": true,
		"daemon.drop": true, "daemon.daemonize": true, "daemon.umask": true,
		"cache.attributes": true, "cache.nexthops": true,
		"api.chunk": true, "api.encoder": true, "api.compact": true, "api.respawn": true, "api.terminate": true, "api.cli": true,
	}
	if dropped[fullKey] {
		b.Str("# ").Str(fullKey).Str(" = ").Str(value).Str(" -- no longer supported\n")
		return true
	}

	return false
}

// ValidateEnvEntries validates parsed env entries for correctness.
// Returns an error if any entry has an invalid value.
func ValidateEnvEntries(entries []ExaEnvEntry) error {
	for _, e := range entries {
		if e.Section == "tcp" && e.Key == "port" {
			port, err := strconv.Atoi(e.Value)
			if err != nil {
				return fmt.Errorf("tcp.port: invalid port %q: %w", e.Value, err)
			}
			if port < 1 || port > 65535 {
				return fmt.Errorf("tcp.port: port %d out of range 1-65535", port)
			}
		}
	}
	return nil
}

// isSectionTrailingComment reports whether the text following a closing ']' on
// an INI section header line is empty or an inline comment.
func isSectionTrailingComment(trailing string) bool {
	if trailing == "" {
		return true
	}
	if trailing[0] == '#' {
		return true
	}
	return trailing[0] == ';'
}
