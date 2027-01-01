// Related: prefix_update.go -- updatePeerPrefixConfig, whose settings the command saves

package peer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// prefixDraftBus and prefixDraftConfig are the configuration of
// test/plugin/api-peer-prefix-update.ci. They stand apart because an editor asks
// the program of an external endpoint for its declaration, and a unit test has no
// such program.
const prefixDraftBus = `bus {
	endpoint prefix-update-test {
		external {
			run "le test fixture plugin/api-peer-prefix-update";
		}
		encoding json;
	}
}
`

const prefixDraftConfig = `system {
	peeringdb {
		url http://127.0.0.1:2028
		source-address auto;
		margin 10
	}
}

bgp {
	filter {
		import {
			final accept
		}
		export {
			final accept
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 127.0.0.1
			}
			local {
				ip 127.0.0.1
				accept false
			}
		}
		session {
			asn {
				local 65000
				remote 65001
			}
			router-id 1.2.3.4
			family {
				ipv4/unicast { prefix { maximum 10000; } }
			}
			capability {
				graceful-restart disable
			}
		}
		behavior {
			group-updates disable
		}
	}
}
`

// VALIDATES: the whole configuration of the functional test, its bus endpoint
// included, can be written as a draft, and is the same when it is read back.
// PREVENTS: a statement that the file parser takes and a draft cannot hold, or
// holds as something else.
func TestPrefixUpdateConfigurationFitsADraft(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(prefixDraftBus + prefixDraftConfig)
	require.NoError(t, err)

	draft, err := config.SerializeDraft(tree, config.NewMetaTree(), &config.DraftRecord{}, schema)
	if err == nil {
		saved, _, _, readErr := config.ParseDraft(draft, config.NewSetParser(schema))
		require.NoError(t, readErr, draft)
		assert.Equal(t, config.Serialize(tree, schema), config.Serialize(saved, schema))
		return
	}
	// The refusal hides the parser's reason, because it can quote a secret. This
	// configuration has none, so the failure shows each line that is refused.
	t.Errorf("write the draft: %v", err)
	for line := range strings.Lines(config.SerializeSet(tree, schema)) {
		if _, _, lineErr := config.NewSetParser(schema).ParseWithMeta(line); lineErr != nil {
			t.Errorf("refused line: %s%v", line, lineErr)
		}
	}
}

// VALIDATES: what `update bgp peer * prefix` sets for a peer, a family the peer does
// not have yet included, is saved to the shared draft and is there for the next
// reader, beside a `graceful-restart disable` that stays as it was.
// PREVENTS: a save that is refused over a setting the command did not touch, for a
// peer with a capability written as a word.
func TestPrefixUpdateSavesTheDraft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ze-prefix-draft.conf")
	require.NoError(t, os.WriteFile(path, []byte(prefixDraftConfig), 0o600))
	registerDaemonStoreContent(t, dir, path, prefixDraftConfig)

	ed, err := cli.NewEditorWithStorage(statestore.Store(), path)
	require.NoError(t, err)
	defer func() { _ = ed.Close() }()
	ed.SetSession(cli.NewEditSession("peeringdb", "api"))

	const (
		margin = 10
		today  = "2027-01-01"
	)
	var result peerResult
	counts := peeringdb.PrefixCounts{IPv4: 65001, IPv6: 13000}
	updated := updatePeerPrefixConfig(ed, "", &plugin.PeerInfo{Name: "peer1"}, counts, margin, today, &result)
	require.True(t, updated, result.Error)
	require.NoError(t, ed.SaveDraft())

	reader, err := cli.NewEditorWithStorage(statestore.Store(), path)
	require.NoError(t, err)
	defer func() { _ = reader.Close() }()
	require.True(t, reader.LoadDraft(), reader.DraftNotice())
	session, _ := filePeerConfig(reader, "")["peer1"]["session"].(map[string]any)
	require.NotEmpty(t, session)
	capability, _ := session["capability"].(map[string]any)
	assert.Equal(t, "disable", capability["graceful-restart"])
	families, _ := session["family"].(map[string]any)
	for name, count := range map[string]uint32{"ipv4/unicast": counts.IPv4, "ipv6/unicast": counts.IPv6} {
		family, _ := families[name].(map[string]any)
		prefix, _ := family["prefix"].(map[string]any)
		assert.Equal(t, textbuf.StringUint32(peeringdb.ApplyMargin(count, margin)), prefix["maximum"], name)
		assert.Equal(t, today, prefix["updated"], name)
	}
}
