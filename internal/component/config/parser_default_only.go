// Design: docs/architecture/config/syntax.md -- default-only key diagnostics inside network instance bgp
// Related: parser.go -- hierarchical container parse unknown-field path
// Related: parser_list.go -- hierarchical list-entry parse unknown-field path
// Related: setparser.go -- set-format unknown-field path

package config

import (
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// defaultOnlyInstanceKeyRefusal checks whether an unknown key written inside
// `network instance <name> bgp ...` exists at the corresponding path under
// top-level `bgp` in schema. When it does, the key is a router-global or
// default-instance-only BGP feature rather than a typo, so the parser emits an
// operator refusal naming the full path, preserving "unknown field in <block>:
// <key>", stating that the key runs in the default instance only, and offering
// the exact `delete` fix. Returns nil when the path is not inside a named
// instance's bgp block or when the key does not exist at top-level bgp.
func defaultOnlyInstanceKeyRefusal(schema *Schema, line int, containerName string, fullPath []string, fieldName string) error {
	// refuse-by-default: guards parseContainer -- nil returns fall through to the normal unknown-field refusal.
	if schema == nil {
		return nil
	}
	if len(fullPath) < 4 {
		return nil
	}
	if fullPath[0] != networkinstance.ConfigRoot {
		return nil
	}
	if fullPath[1] != networkinstance.InstanceListKey {
		return nil
	}
	if fullPath[3] != bgpBlockRoot {
		return nil
	}
	topTokens := make([]string, 0, len(fullPath)-3+1)
	topTokens = append(topTokens, fullPath[3:]...)
	topTokens = append(topTokens, fieldName)
	// refuse-by-default: guards parseContainer -- a key absent at top-level bgp too is a genuine unknown key, not default-only.
	if schema.LookupTokenPath(topTokens) == nil {
		return nil
	}

	opSegments := append(slices.Clone(fullPath), fieldName)
	operatorPath := FormatEditPath(opSegments)

	block := containerName
	if block == "" {
		block = fullPath[len(fullPath)-1]
	}

	var problem, why, fix textbuf.Buffer
	problem.Str("unknown field in ").Str(block).Str(": ").Str(fieldName).
		Str(" (").Str(operatorPath).Str(": ").Str(fieldName).Str(" runs in the default instance only)")
	why.Str(fieldName).Str(" is router-global and runs in the default instance only")
	fix.Str("delete ").Str(operatorPath)

	return &LineError{
		line: line,
		cause: &unknownNodeError{
			cause: opererr.New(problem.String(), why.String(), fix.String()),
		},
	}
}
