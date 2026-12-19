package fixture

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// migratedTestConfig has the layout SerializeTree gives a migrated config.
const migratedTestConfig = `bus {
	endpoint one-shot {
		external {
			run "ze exabgp plugin ./one-shot"
			respawn false
			on-exit withdraw
		}
		rib {
			to disable
		}
	}
	endpoint marker {
		external {
			run "ze exabgp plugin ./marker"
		}
	}
}
bgp {
	group default {
	}
}
system {
	host late
}
`

// TestJudgeMigrated pins every check word, held and not held.
//
// VALIDATES: a scoped check reads its own block alone, and a scope that is not in
// the file fails a lacks as it fails a has.
// PREVENTS: a leaf of one endpoint satisfying the check of another, and an
// endpoint the migration dropped proving that it omits a leaf.
func TestJudgeMigrated(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check string
		cause string
	}{
		{"has", "has endpoint one-shot {", ""},
		{"has not", "has endpoint two-shot {", "is absent"},
		{"lacks", "lacks --on-exit", ""},
		{"lacks not", "lacks on-exit", "is present"},
		{"matches", `matches (?m)^\trouter|^\tgroup default`, ""},
		{"matches not", "matches router-id [0-9]", "nothing matches"},
		{"endpoint has", "endpoint one-shot has on-exit withdraw", ""},
		{"endpoint reads its whole block", "endpoint one-shot has to disable", ""},
		{"endpoint has not", "endpoint marker has respawn false", "is absent"},
		{"endpoint lacks", "endpoint marker lacks on-exit", ""},
		{"endpoint lacks not", "endpoint one-shot lacks on-exit", "is present"},
		{"absent endpoint lacks nothing", "endpoint other lacks on-exit", "no endpoint other"},
		{"endpoint name is whole", "endpoint one lacks on-exit", "no endpoint one"},
		{"section lacks", "section bgp lacks to disable", ""},
		{"section lacks not", "section bus lacks to disable", "is present"},
		{"section reads to the end", "section bgp lacks host late", "is present"},
		{"absent section", "section firewall lacks to disable", "no top-level block firewall"},
		{"nested block is no section", "section group lacks to disable", "no top-level block group"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks, err := parseMigratedChecks("# comment\n\n" + tc.check + "\n")
			require.NoError(t, err)
			err = judgeMigrated(migratedTestConfig, checks)
			if tc.cause == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.cause)
			require.ErrorContains(t, err, "check on line 3")
		})
	}
	t.Run("a block that never closes", func(t *testing.T) {
		checks, err := parseMigratedChecks("endpoint a lacks x")
		require.NoError(t, err)
		require.ErrorContains(t, judgeMigrated("\tendpoint a {\n\t\trun y\n", checks), "never closed")
	})
	t.Run("every line is judged", func(t *testing.T) {
		checks, err := parseMigratedChecks("has endpoint marker {\nhas absent\n")
		require.NoError(t, err)
		assert.Len(t, checks, 2)
		require.ErrorContains(t, judgeMigrated(migratedTestConfig, checks), "check on line 2")
	})
}

// TestParseMigratedChecksRefuses pins what a checks file may not hold.
//
// VALIDATES: each refusal names the line and its cause.
// PREVENTS: a file that checks nothing, and a misspelled word read as a check.
func TestParseMigratedChecksRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, rules, cause string
	}{
		{"nothing", "# only a comment\n", "holds no check"},
		{"unknown word", "has a\ncontains b\n", `line 2 "contains b": unknown check`},
		{"has nothing", "has\n", "has needs a text"},
		{"lacks nothing", "lacks\n", "lacks needs a text"},
		{"broken expression", "matches (\n", "the regular expression"},
		{"no expression", "matches\n", "needs a regular expression"},
		{"scope alone", "endpoint a\n", "want a name, then has or lacks"},
		{"scope with another word", "endpoint a holds b\n", `got "holds"`},
		{"scope with no text", "section bgp lacks\n", "lacks needs a text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseMigratedChecks(tc.rules)
			require.ErrorContains(t, err, tc.cause)
		})
	}
}

// TestExaBGPCheckMigratedDriver proves the verdict reaches the caller.
func TestExaBGPCheckMigratedDriver(t *testing.T) {
	dir := t.TempDir()
	migrated, held, broken := filepath.Join(dir, "migrated"), filepath.Join(dir, "held"), filepath.Join(dir, "broken")
	require.NoError(t, os.WriteFile(migrated, []byte(migratedTestConfig), 0o600))
	require.NoError(t, os.WriteFile(held, []byte("has endpoint marker {\n"), 0o600))
	require.NoError(t, os.WriteFile(broken, []byte("lacks endpoint marker {\n"), 0o600))

	require.NoError(t, exabgpCheckMigratedDriver(t.Context(), []string{migrated, held}))
	require.ErrorContains(t, exabgpCheckMigratedDriver(t.Context(), []string{migrated, broken}), "is present")
	require.ErrorContains(t, exabgpCheckMigratedDriver(t.Context(), []string{filepath.Join(dir, "absent"), held}), "read the migrated file")
	require.ErrorContains(t, exabgpCheckMigratedDriver(t.Context(), []string{migrated}), "usage")
}

// createdPeerTestParticipants answers three endpoints: the creator and the writer
// hold the creation's grant beside a written rule, and other holds only the
// written one.
func createdPeerTestParticipants() []config.ImpliedParticipant {
	written := config.ImpliedDirectionRule{Message: busMsgBGPUpdate, Source: "written", Targets: []string{"/bgp/group/default/peer/static-peer"}}
	created := config.ImpliedDirectionRule{Message: busMsgBGPUpdate, Source: "peer creation of /bgp/peer/127.0.0.3", Targets: []string{"/bgp/peer/127.0.0.3"}}
	return []config.ImpliedParticipant{
		{Path: "/bus/endpoint/creator", Send: []config.ImpliedDirectionRule{written, created}},
		{Path: "/bus/endpoint/writer", Send: []config.ImpliedDirectionRule{written, created}},
		{Path: "/bus/endpoint/other", Send: []config.ImpliedDirectionRule{written}},
	}
}

// TestJudgeCreatedPeerGrants pins who may announce to a created peer.
//
// VALIDATES: a grant must be an UPDATE rule to the peer whose source is the
// creation, wherever it stands among the endpoint's rules, and an ungranted
// endpoint must be reported and hold no such rule.
// PREVENTS: a grant read from a rule of another message or another source, and a
// missing endpoint read as one with no grant.
func TestJudgeCreatedPeerGrants(t *testing.T) {
	call := createdPeerGrants{address: "127.0.0.3", granted: []string{"creator", "writer"}, refused: []string{"other"}}
	for _, tc := range []struct {
		name   string
		change func(participants []config.ImpliedParticipant) []config.ImpliedParticipant
		cause  string
	}{
		{"granted", func(p []config.ImpliedParticipant) []config.ImpliedParticipant { return p }, ""},
		{"grant missing", func(p []config.ImpliedParticipant) []config.ImpliedParticipant {
			p[1].Send = p[1].Send[:1]
			return p
		}, "endpoint writer has no bgp:update send rule"},
		{"grant of another message", func(p []config.ImpliedParticipant) []config.ImpliedParticipant {
			p[0].Send[1].Message = busMsgBGPState
			return p
		}, "endpoint creator has no bgp:update send rule"},
		{"grant from another source", func(p []config.ImpliedParticipant) []config.ImpliedParticipant {
			p[0].Send[1].Source = "written"
			return p
		}, "no send rule of endpoint creator"},
		{"grant to the third endpoint", func(p []config.ImpliedParticipant) []config.ImpliedParticipant {
			p[2].Send = append(p[2].Send, p[0].Send[1])
			return p
		}, "endpoint other was not granted"},
		{"third endpoint not reported", func(p []config.ImpliedParticipant) []config.ImpliedParticipant {
			return p[:2]
		}, `participant "/bus/endpoint/other" not found`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := judgeCreatedPeerGrants(tc.change(createdPeerTestParticipants()), call)
			if tc.cause == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.cause)
		})
	}
}

// TestParseCreatedPeerGrants pins the command line of the check.
//
// VALIDATES: both lists are required.
// PREVENTS: a check with no refused endpoint, which passes when every endpoint
// was granted.
func TestParseCreatedPeerGrants(t *testing.T) {
	call, err := parseCreatedPeerGrants([]string{"127.0.0.3", "granted", "a", "b", "refused", "c"})
	require.NoError(t, err)
	assert.Equal(t, createdPeerGrants{address: "127.0.0.3", granted: []string{"a", "b"}, refused: []string{"c"}}, call)
	for _, tc := range []struct {
		name  string
		args  []string
		cause string
	}{
		{"nothing", nil, "usage"},
		{"no keyword", []string{"127.0.0.3", "a"}, `unexpected word "a"`},
		{"nothing granted", []string{"127.0.0.3", "refused", "c"}, "no granted endpoint"},
		{"nothing refused", []string{"127.0.0.3", "granted", "a"}, "no refused endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseCreatedPeerGrants(tc.args)
			require.ErrorContains(t, err, tc.cause)
		})
	}
}
