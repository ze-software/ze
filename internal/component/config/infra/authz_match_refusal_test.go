// Design: docs/architecture/doctor-and-health-checks.md -- the authorization entries that decide nothing
// Related: authz_match_value_test.go -- which entries are reported

package infra

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestUnknownMatchEntrySaysWhatToWrite asks whether the warning about an entry that
// covers no line says what the entry fails to do, why, and what to write.
//
// Method: one entry at a time in a profile named ops, on the commands of the real
// YANG model, as a deny and as an allow.
//
// VALIDATES: a deny refuses nothing and an allow grants nothing; an entry that leaves
// a value out is shown the line with the value in its place, and the expression that
// covers every value; a word that begins no command is sent to a command that answers.
// PREVENTS: `deny request config artifact set` covering no line with a warning that
// does not say the profile denies nothing.
// MUTATION: write the deny text for both actions in refusal; answer the same value
// pattern for both actions in matchFix; drop the further case of
// newUnknownMatchEntry. Each turns one row red.
func TestUnknownMatchEntrySaysWhatToWrite(t *testing.T) {
	for _, test := range []struct {
		name   string
		action authz.Action
		match  string
		want   string
	}{
		{"a deny that leaves the value out", authz.Deny, "request config artifact set",
			`authorization entry 10 of profile ops refuses nothing: no command line begins with "request config artifact set"
the command is written request config artifact <artifact> set, and Ze compares an entry with the value in that place
fix: match "^request config artifact .+ set( |$)" with regex true, or one entry for each value`},
		{"an allow that leaves the value out", authz.Allow, "request config artifact set",
			`authorization entry 10 of profile ops grants nothing: no command line begins with "request config artifact set"
the command is written request config artifact <artifact> set, and Ze compares an entry with the value in that place
fix: match "^request config artifact [^ \"]+ set( |$)" with regex true, or one entry for each value`},
		{"two values left out", authz.Deny, "request config artifact key delete",
			`authorization entry 10 of profile ops refuses nothing: no command line begins with "request config artifact key delete"
the command is written request config artifact <artifact> key <key> delete, and Ze compares an entry with the value in that place
fix: match "^request config artifact .+ key .+ delete( |$)" with regex true, or one entry for each value`},
		{"the value written after the command", authz.Deny, "request config artifact set artifact 00ff",
			`authorization entry 10 of profile ops refuses nothing: no command line begins with "request config artifact set artifact 00ff"
the command is written request config artifact <artifact> set, and Ze compares an entry with the value in that place
fix: ze show command help "request config artifact set"`},
		{"a word no command below the first takes", authz.Deny, "show frobnicate",
			`authorization entry 10 of profile ops refuses nothing: no command line begins with "show frobnicate"
Ze knows no command that begins with these words
fix: ze show command help "show"`},
		{"a first word that begins no command", authz.Allow, "confg set",
			`authorization entry 10 of profile ops grants nothing: no command line begins with "confg set"
Ze knows no command that begins with these words
fix: ze show command catalog`},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := authz.NewStore()
			store.AddProfile(authz.Profile{Name: "ops", Edit: authz.Section{Default: authz.Allow,
				Entries: []authz.Entry{{Number: 10, Action: test.action, Match: test.match}}}})

			unknown, err := unknownMatchEntries(store)

			require.NoError(t, err)
			require.Len(t, unknown, 1)
			assert.Equal(t, test.want, unknown[0].refusal().Error())
		})
	}
}

// TestStartDoesNotCallABrokenDenyHarmless asks what a start logs about a deny entry
// that nothing can be compared with, and that therefore denies every command.
//
// Method: the configuration goes through the loader a start uses and the extraction
// that warns, with the warning captured.
//
// VALIDATES: no line says that an entry with no match, or one with two spaces in a
// row, refuses nothing; an entry written as a line that begins no command still gets
// the warning, with its code.
// PREVENTS: a log that calls an entry harmless while it denies every command that
// reaches it.
// MUTATION: drop the writtenAsLine check of validateMatchEntries; the first two rows
// log the warning.
func TestStartDoesNotCallABrokenDenyHarmless(t *testing.T) {
	for _, test := range []struct {
		name  string
		entry string
		warns bool
	}{
		{"no match", `action deny;`, false},
		{"two spaces in a row", `action deny; match "request peer  pause";`, false},
		{"a value left out", `action deny; match "request config artifact set";`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var log bytes.Buffer
			daemonLogger := infraLogger
			t.Cleanup(func() { infraLogger = daemonLogger })
			infraLogger = func() *slog.Logger { return slog.New(slog.NewTextHandler(&log, nil)) }

			result, err := config.ReadConfigForStart(
				`system { authorization { profile noc { edit { default-action allow; entry 10 { `+test.entry+` } } } } }`, "test.conf", nil)
			require.NoError(t, err)
			store, err := ExtractAuthzStore(result.Tree)
			require.NoError(t, err)

			const line = "request reload"
			if !test.warns {
				assert.Equal(t, authz.Deny, store.AuthorizeWithProfiles("op", []string{"noc"}, line, false), "the entry denies every command")
				assert.NotContains(t, log.String(), "refuses nothing")
				assert.NotContains(t, log.String(), codeDoctorAuthzMatchUnknownCommand)
				return
			}
			assert.Equal(t, authz.Allow, store.AuthorizeWithProfiles("op", []string{"noc"}, line, false))
			assert.Contains(t, log.String(), "authorization entry 10 of profile noc refuses nothing")
			assert.Contains(t, log.String(), "code="+codeDoctorAuthzMatchUnknownCommand)
		})
	}
}

// TestAuthzMatchDoctorCheck asks whether doctor reports an entry that covers no line,
// under the code the log line carries.
//
// VALIDATES: the registered check answers one warning for the entry, with its path and
// its fix, and nothing for a profile whose entries all cover a command or for a
// configuration with no profile.
// PREVENTS: a deny entry that denies nothing found only in the log of the last start.
// MUTATION: return nil from checkAuthzMatch.
func TestAuthzMatchDoctorCheck(t *testing.T) {
	registered := false
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		if check.Name != authzMatchDoctorCheck.Name {
			continue
		}
		registered = true
		assert.Equal(t, []string{codeDoctorAuthzMatchUnknownCommand}, check.Codes)
	}
	assert.True(t, registered, "the check is not registered")
	assert.NotNil(t, diagnostic.Lookup(codeDoctorAuthzMatchUnknownCommand))

	for _, test := range []struct {
		name  string
		input string
		want  []diagnostic.Diagnostic
	}{
		{"an entry that covers no line", `
system { authorization { profile ops { edit {
    default-action allow;
    entry 10 { action deny; match "create interface"; }
    entry 20 { action deny; match "create interface name address"; }
} } } }`, []diagnostic.Diagnostic{{
			Code:     codeDoctorAuthzMatchUnknownCommand,
			Severity: diagnostic.SeverityWarning,
			Message: `authorization entry 20 of profile ops refuses nothing: no command line begins with "create interface name address"; ` +
				"the command is written create interface name <name> address, and Ze compares an entry with the value in that place",
			Path: "system/authorization/profile[ops]/edit/entry[20]",
			Fix:  `match "^create interface name .+ address( |$)" with regex true, or one entry for each value`,
		}}},
		{"entries that cover a command", `
system { authorization { profile ops { run { entry 10 { action allow; match "show"; } } } } }`, nil},
		{"no profile", `system { }`, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, err := config.ParseTreeWithYANG(test.input, nil)
			require.NoError(t, err)

			findings := checkAuthzMatch(diagnostic.DoctorCheckContext{Tree: tree})

			assert.ElementsMatch(t, test.want, findings)
		})
	}
}
