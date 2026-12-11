// Design: docs/architecture/config/syntax.md — config diff command
// Related: cmd_diff.go — drawConfigDiff, the one declaration of the diff lines
// Related: config_data.go — diffAnswer and its registered text drawing

package cli

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
)

// The two peer descriptions are longer than 40 columns, past the width at which
// the generic table summarized the changed pair as its field count.
const (
	diffLongDescriptionOld = "upstream-transit-provider-alpha-primary-circuit-in-london"
	diffLongDescriptionNew = "upstream-transit-provider-beta-backup-circuit-in-amsterdam"
)

// diffDescribedPeer is a minimal config whose one peer carries description.
func diffDescribedPeer(description string) string {
	return `
bgp {
    router-id 1.1.1.1;
    session {
        asn {
            local 65000;
        }
    }
    peer peer1 {
        description ` + description + `;
        connection {
            remote {
                ip 10.0.0.1;
            }
        }
        session {
            asn {
                remote 65001;
            }
        }
    }
}
`
}

// fixedConfigDiff holds every set and value kind outputDiffText printed: a
// string, a number and a list, added, removed and changed.
func fixedConfigDiff() *config.ConfigDiff {
	return &config.ConfigDiff{
		Added: map[string]any{
			"system/host":           "r2",
			"peer/edge/description": "new peer",
		},
		Removed: map[string]any{
			"peer/old/hold-time": 90,
			"peer/old/family":    []any{"ipv4/unicast", "ipv6/unicast"},
		},
		Changed: map[string]config.DiffPair{
			"router-id":           {Old: "1.1.1.1", New: "2.2.2.2"},
			"peer/edge/remote-as": {Old: "65001", New: "65002"},
		},
	}
}

// fixedConfigDiffLines is what outputDiffText printed for fixedConfigDiff
// before drawConfigDiff existed: `+ %s: %v`, `- %s: %v` and
// `~ %s: %v -> %v`, one line each, every set in path order.
const fixedConfigDiffLines = `+ peer/edge/description: new peer
+ system/host: r2
- peer/old/family: [ipv4/unicast ipv6/unicast]
- peer/old/hold-time: 90
~ peer/edge/remote-as: 65001 -> 65002
~ router-id: 1.1.1.1 -> 2.2.2.2
`

// TestZeConfigDiffLinesUnchanged verifies `ze config diff` prints the lines it
// printed before its format moved into drawConfigDiff, byte for byte.
//
// VALIDATES: outputDiffText prints drawConfigDiff, which keeps the order, the
// prefixes and the value spelling of every set, and "No differences".
// PREVENTS: moving the format into one declaration changing what an operator
// or a script reading `ze config diff` sees.
func TestZeConfigDiffLinesUnchanged(t *testing.T) {
	code, out := captureDiffStdout(t, func() int { return outputDiffText(fixedConfigDiff()) })
	assert.Equal(t, exitOK, code)
	assert.Equal(t, fixedConfigDiffLines, out)

	empty := &config.ConfigDiff{Added: map[string]any{}, Removed: map[string]any{}, Changed: map[string]config.DiffPair{}}
	code, out = captureDiffStdout(t, func() int { return outputDiffText(empty) })
	assert.Equal(t, exitOK, code)
	assert.Equal(t, "No differences\n", out)
}

// TestConfigDiffDocumentDrawsTheZeConfigDiffLines verifies the text drawing
// of the comparison document is the `ze config diff` lines.
//
// VALIDATES: renderConfigDiffText, given the document diffAnswer answers as
// the pipe layer hands it over (JSON), draws what outputDiffText prints; a
// document it cannot read is refused, never drawn empty.
// PREVENTS: the `show config diff` text and the `ze config diff` text drifting
// apart, and a malformed pair rendering as a blank screen.
func TestConfigDiffDocumentDrawsTheZeConfigDiffLines(t *testing.T) {
	encoded, err := json.Marshal(diffAnswer(fixedConfigDiff()).Payload)
	require.NoError(t, err)
	drawn, err := renderConfigDiffText(encoded)
	require.NoError(t, err)
	assert.Equal(t, fixedConfigDiffLines, drawn)

	drawn, err = renderConfigDiffText(json.RawMessage(`{"added":{},"removed":{},"changed":{"router-id":"not-a-pair"}}`))
	require.Error(t, err)
	assert.Empty(t, drawn)
}

// TestShowConfigDiffTextShowsEachValue verifies the bare `show config diff`
// prints a changed leaf with both its values, however long they are.
//
// VALIDATES: the comparison document's registered text drawing reaches the
// real local entry (command.ServeLocal, the `text` format): a description
// changed between two values longer than 40 columns prints as one
// `~ path: old -> new` line holding both. `| json` still answers the document.
// PREVENTS: the generic table's depth limit printing the changed pair as
// "2 fields", hiding what changed (docs/guide/command-reference.md promises
// the values).
func TestShowConfigDiffTextShowsEachValue(t *testing.T) {
	before := writeTestConfig(t, diffDescribedPeer(diffLongDescriptionOld))
	after := writeTestConfig(t, diffDescribedPeer(diffLongDescriptionNew))

	// The session format is named so a ze.cli.format in the environment cannot
	// turn the bare command into a table.
	out, code, served := command.ServeLocal("show config diff "+before+" "+after, "text")
	require.True(t, served, "show config diff is a local-data command")
	require.Equal(t, exitOK, code, out)
	assert.Contains(t, out, ": "+diffLongDescriptionOld+" -> "+diffLongDescriptionNew)
	assert.Contains(t, out, "~ ")
	assert.NotContains(t, out, "2 fields")

	out, code, served = command.ServeLocal("show config diff "+before+" "+after+" | json", "text")
	require.True(t, served)
	require.Equal(t, exitOK, code, out)
	var document map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &document), out)
	assert.Contains(t, document, diffKeyAdded)
	assert.Contains(t, document, diffKeyRemoved)
	assert.Contains(t, document, diffKeyChanged)
	assert.Contains(t, string(document[diffKeyChanged]), diffLongDescriptionNew)
}

// TestShowConfigDiffTextMasksASecret verifies the drawn text of
// `show config diff` names a rotated credential and prints neither value.
//
// VALIDATES: the registered drawing prints the placeholder diffAnswer was
// given (infra.DiffConfigs masks before the document is built).
// PREVENTS: the text drawing becoming a route that publishes a secret the
// `ze config diff` lines and the JSON document mask.
func TestShowConfigDiffTextMasksASecret(t *testing.T) {
	before := writeTestConfig(t, testConfigSecretBase)
	after := writeTestConfig(t, testConfigSecretRotated)

	out, code, served := command.ServeLocal("show config diff "+before+" "+after, "text")
	require.True(t, served)
	require.Equal(t, exitOK, code, out)
	assert.Contains(t, out, "password", "the diff named no password leaf, so this case would prove nothing")
	assert.Contains(t, out, config.SecretDataPlaceholder+" -> "+config.SecretDataPlaceholder)
	assert.NotContains(t, out, diffStoredPassword, "the drawing published the stored password")
	assert.NotContains(t, out, diffRotatedPassword, "the drawing published the new password")
}
