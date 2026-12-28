// Design: docs/architecture/config/change-file-structural-ops.md -- an activation is judged by the text it was typed against
// Related: editor_activation_baseline.go -- activationBaselines
// Related: editor_activation_replay_test.go -- the same refusal with the first text still behind the view

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	activationTerm    = "firewall table flags chain input term allow"
	activationSetting = activationTerm + " then counter"
	// activationWayOut ends both questions. It names no force, because the
	// activation does not fit and a forced commit is refused too.
	activationWayOut = "    + " + activationSetting + " true\n" +
		"    fix: discard " + activationSetting + " drops it\n"
	activationRemoved = "commit refused: " + activationTerm +
		" was removed from the configuration while you were editing\n" + activationWayOut
	activationCannotTell = "commit refused: " + activationTerm +
		" is not in the configuration, and Ze cannot tell whether it was removed, " +
		"because the configuration you typed over is not stored any more\n" + activationWayOut

	// activationUnfit is the refusal of the activation itself, which force does
	// not pass, and activationUnfitUntold the one when the older text is gone.
	activationUnfit = "  STALE " + activationSetting + ": you=deactivate " + activationSetting + ", committed=path removed\n" +
		"    fix: discard " + activationSetting + " drops your changes there\n"
	activationUnfitUntold = "commit refused: deactivate " + activationSetting +
		" cannot be applied: Ze cannot tell whether somebody removed " + activationTerm +
		", because the configuration a pending change was made over is not stored any more\n" +
		"    fix: discard " + activationSetting + " drops your changes there\n"

	// activationProtocol had a committed value in the term, so a commit also asks
	// about that value.
	activationProtocol      = activationTerm + " when protocol"
	activationProtocolUnfit = "  STALE " + activationProtocol + ": you=deactivate " + activationProtocol + ", committed=path removed\n" +
		"    fix: discard " + activationProtocol + " drops your changes there\n"
	activationProtocolContested = "  STALE " + activationProtocol + ": you=udp, committed= (was tcp)\n" +
		"    fix: discard " + activationProtocol + " drops your changes there\n"
)

// activationAsked commits ed directly and staged, without force and with it.
// Without force it asks question, and refuses unfit after it. A forced commit is
// refused with unfit alone. Neither names force, applies anything or writes a file.
func activationAsked(t *testing.T, ed *Editor, question, unfit string) {
	t.Helper()
	for _, staged := range []bool{false, true} {
		text := questionRefused(t, ed, staged)
		assert.Equal(t, staleHeading+question+unfit, text)
		assert.NotContains(t, text, commitNowForce)
		forced := unfittingForced(t, ed, staged)
		assert.Equal(t, staleHeading+unfit, forced)
		assert.NotContains(t, forced, commitNowForce)
	}
}

// activationDropped runs the discard that the question names. Nothing is asked
// after it, and the configuration stays as it is.
func activationDropped(t *testing.T, ed *Editor) {
	t.Helper()
	before, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	require.NoError(t, ed.DiscardSessionPath(strings.Fields(activationSetting)))
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts)
	assert.Zero(t, result.Applied)
	after, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func activationRun(t *testing.T, ed *Editor, lines ...string) {
	t.Helper()
	for _, line := range lines {
		_, err := ed.ExecuteConfigCommand(contract.ConfigCommandRequest{Line: line})
		require.NoError(t, err, line)
	}
}

// activationSession opens an editor of thomas and types lines in it.
func activationSession(t *testing.T, lines ...string) *Editor {
	t.Helper()
	ed, _, _ := newLoadSessionEditor(t, validBGPConfig+"\n"+setFlagFirewall)
	require.True(t, ed.treeValid)
	activationRun(t, ed, lines...)
	return ed
}

// activationColleague commits one line as another account, and then refreshes
// the view of ed. The line MUST NOT conflict with what ed has pending.
func activationColleague(t *testing.T, ed *Editor, line, how string) *Editor {
	t.Helper()
	other := creationReviewOther(t, ed)
	activationRun(t, other, line)
	result, err := other.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	return activationRefreshed(t, ed, how)
}

// activationTermRemoved commits the removal of the term from an API session, and
// then refreshes the view of ed. A colleague's session commit would be refused
// over what ed has pending in the term (AC-34); an API commit does not ask.
func activationTermRemoved(t *testing.T, ed *Editor, how string) *Editor {
	t.Helper()
	before, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	api := openDeltaEditor(t, ed.store, ed.originalPath)
	activationRun(t, api, "delete "+activationTerm)
	_, err = api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
	after, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	require.NotEqual(t, string(before), string(after), "the removal is committed")
	require.NotContains(t, string(after), "term allow")
	return activationRefreshed(t, ed, how)
}

// activationRefreshed refreshes the view of ed, or opens the session of ed
// again, or resumes it from a later one.
func activationRefreshed(t *testing.T, ed *Editor, how string) *Editor {
	t.Helper()
	switch how {
	case "same editor":
	case "opened again":
		opened, err := NewEditorWithStorage(ed.store, ed.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { opened.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		opened.SetSession(ed.session)
		ed = opened
	case "resumed":
		ed = sessionViewLater(t, ed)
		require.NoError(t, ed.ResumeSession())
	default:
		t.Fatalf("no such way to refresh: %s", how)
	}
	require.NoError(t, ed.RefreshCommittedView())
	now, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	require.Equal(t, string(now), ed.originalContent, "the refresh takes the new text")
	return ed
}

// TestActivationRefusedAfterViewRefresh sets and deactivates a setting inside a
// committed firewall term. An API session commits the removal of the term, and
// the view is refreshed before the commit.
//
// VALIDATES: AC-52: the commit asks, names the term and lists the setting, saved
// or not, in the same editor, in one opened again and after a resume, whether the
// setting ends deactivated or active. AC-33: it also refuses the activation, with
// its cause, and a forced commit is refused with that same text. No text names
// force, and no commit changes the configuration. The discard that the question
// names ends it.
// PREVENTS: a term that was removed and that comes back with one setting
// in it, because the refreshed text no longer showed that it was there.
func TestActivationRefusedAfterViewRefresh(t *testing.T) {
	deactivated := []string{"set " + activationSetting, "deactivate " + activationSetting}
	activated := append(append([]string{}, deactivated...), "activate "+activationSetting)
	for name, lines := range map[string][]string{"deactivate": deactivated, "activate": activated} {
		for _, how := range []string{"same editor", "opened again", "resumed"} {
			for _, saved := range []bool{false, true} {
				t.Run(name+"/"+how, func(t *testing.T) {
					ed := activationSession(t, lines...)
					if saved {
						require.NoError(t, ed.SaveDraft())
					}
					ed = activationTermRemoved(t, ed, how)
					before := ed.originalContent
					require.NotContains(t, before, "term allow")

					activationAsked(t, ed, activationRemoved, activationUnfit)
					after, err := ed.store.ReadFile(ed.originalPath)
					require.NoError(t, err)
					assert.Equal(t, before, string(after))
					activationDropped(t, ed)
				})
			}
		}
	}
}

// TestActivationForcedAfterViewRefresh does the same with a setting that had a
// committed value. The commit reports a conflict, and the operator forces it.
//
// VALIDATES: AC-33: a previous value says that the term was there, so the commit
// refuses the activation beside the value that moved, and the forced commit
// refuses it too, with the same text. Neither changes the configuration.
// PREVENTS: `commit now force` bringing back a part of a removed term.
func TestActivationForcedAfterViewRefresh(t *testing.T) {
	ed := activationSession(t, "set "+activationProtocol+" udp", "deactivate "+activationProtocol)
	ed = activationTermRemoved(t, ed, "opened again")
	before := ed.originalContent
	for _, staged := range []bool{false, true} {
		assert.Equal(t, staleHeading+activationProtocolUnfit+activationProtocolContested, questionRefused(t, ed, staged))
		assert.Equal(t, staleHeading+activationProtocolUnfit, unfittingForced(t, ed, staged))
	}
	after, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	assert.Equal(t, before, string(after))
}

// TestActivationCommitsAfterViewRefresh deactivates a setting in a term that is
// still there, in a new term, and in a term that the session deleted and made
// again, while a colleague commits something else.
//
// VALIDATES: each commit goes through and publishes the deactivated setting.
// PREVENTS: a refusal of a new entry because the chain around it is committed.
func TestActivationCommitsAfterViewRefresh(t *testing.T) {
	for name, lines := range map[string][]string{
		"committed term": {"set " + activationTerm + " then counter", "deactivate " + activationTerm + " then counter"},
		"new term": {
			"set firewall table flags chain input term fresh when protocol udp",
			"set firewall table flags chain input term fresh then counter",
			"deactivate firewall table flags chain input term fresh then counter",
		},
		"term made again": {
			"delete " + activationTerm,
			"set " + activationTerm + " when protocol udp",
			"set " + activationTerm + " then counter",
			"deactivate " + activationTerm + " then counter",
		},
	} {
		for _, how := range []string{"same editor", "opened again", "resumed"} {
			for _, saved := range []bool{false, true} {
				t.Run(name+"/"+how, func(t *testing.T) {
					ed := activationSession(t, lines...)
					if saved {
						require.NoError(t, ed.SaveDraft())
					}
					ed = activationColleague(t, ed, "set bgp router-id 9.9.9.9", how)
					result, err := ed.CommitSession()
					require.NoError(t, err)
					require.Empty(t, result.Conflicts)

					words := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(lines[len(lines)-1], "deactivate "), " counter"))
					then := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, words)
					require.NotNil(t, then)
					_, set := then.Get("counter")
					assert.True(t, set)
					assert.True(t, then.IsLeafInactive("counter"))
				})
			}
		}
	}
}

// TestActivationWithoutItsTextIsRefused replaces the configuration outside Ze,
// so the text that the change was typed against is stored nowhere.
//
// VALIDATES: AC-52: a commit that cannot tell whether the term was removed asks,
// says so, names the term and the command that drops the change, and names no
// force. AC-33: a forced commit is refused for the same reason, with that command.
// Neither changes the configuration.
// PREVENTS: a text that is not there taken for one without the term.
func TestActivationWithoutItsTextIsRefused(t *testing.T) {
	ed := activationSession(t, "set "+activationSetting, "deactivate "+activationSetting)
	foreign := validBGPConfig + "\n" + strings.Replace(setFlagFirewall, "term allow { when { protocol tcp; destination-port 179; } }", "", 1)
	require.NotContains(t, foreign, "term allow")
	require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(foreign), 0o600))
	require.NoError(t, ed.RefreshCommittedView())

	activationAsked(t, ed, activationCannotTell, activationUnfitUntold)
	after, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	assert.Equal(t, foreign, string(after))
	activationDropped(t, ed)
}
