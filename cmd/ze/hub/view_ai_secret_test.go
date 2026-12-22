//go:build (ze_ssh || ze_web) && ze_radius && ze_l2tp

// Design: docs/architecture/ai-assistant.md -- secrets in AI audit records

package hub

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/redact"

	_ "github.com/ze-software/ze/internal/component/plugin/all" // the shipped schema marks both RADIUS keys ze:sensitive
)

// TestAIAuditMasksRADIUSKeys reads the audit entries the AI tools and turns
// leave for a statement that holds a RADIUS shared secret.
//
// VALIDATES: the secret of both RADIUS paths is absent from the success, error,
// denied and unavailable records of candidate_set and candidate_delete, from a
// refused ze_execute and from the prompt record, and the config path stays.
// PREVENTS: a secret leaf named `key`, which the name-only mask skips, reaching
// the audit log in clear.
func TestAIAuditMasksRADIUSKeys(t *testing.T) {
	const secret = "rad-hidden-4711"
	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	admin := (authz.StoreAuthorizer{Store: store}).BindProfiles([]string{"admin"})

	answer := func(err error) func(context.Context, string) (string, error) {
		return func(context.Context, string) (string, error) { return "", err }
	}
	for _, path := range []string{
		"system authentication radius server 192.0.2.1 key",
		"l2tp auth radius server r1 key",
	} {
		stmt := path + " " + secret
		for _, tc := range []struct {
			name    string
			ops     cli.AICandidateOps
			denied  bool
			outcome string
		}{
			{name: "success", ops: cli.AICandidateOps{Set: answer(nil), Delete: answer(nil)}, outcome: audit.OutcomeSuccess},
			{name: "error", ops: cli.AICandidateOps{Set: answer(errors.New("refused")), Delete: answer(errors.New("refused"))}, outcome: audit.OutcomeError},
			{name: "denied", ops: cli.AICandidateOps{Set: answer(nil), Delete: answer(nil)}, denied: true, outcome: audit.OutcomeDenied},
			{name: "unavailable", outcome: audit.OutcomeError},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				log, err := audit.NewMemory(audit.DefaultMaxEntries)
				require.NoError(t, err)
				sess := &aiSessionContext{Enabled: true, Username: "carol", RemoteAddr: "192.0.2.30:2222", Recorder: log}
				if !tc.denied {
					sess.Authorizer = admin
				}
				bridge := &hubAIToolBridge{aiSess: sess, candidate: tc.ops}
				_, _ = bridge.CandidateSet(t.Context(), stmt)        //nolint:errcheck // the record is under test
				_, _ = bridge.CandidateDelete(t.Context(), stmt)     //nolint:errcheck // the record is under test
				_, _ = bridge.CandidateSet(t.Context(), "set "+stmt) //nolint:errcheck // the record is under test

				entries := log.Query(audit.Filter{})
				require.Len(t, entries, 3)
				for _, entry := range entries {
					assert.Equal(t, tc.outcome, entry.Outcome)
					assert.NotContains(t, entry.Detail, secret)
					assert.Contains(t, entry.Detail, path+" "+redact.Placeholder)
				}
			})
		}

		t.Run(path+"/ze_execute", func(t *testing.T) {
			log, err := audit.NewMemory(audit.DefaultMaxEntries)
			require.NoError(t, err)
			bridge := &hubAIToolBridge{aiSess: &aiSessionContext{Recorder: log}}
			for _, line := range []string{"set " + stmt, "show version\nset " + stmt} {
				_, execErr := bridge.Execute(t.Context(), line)
				require.Error(t, execErr)
			}
			entries := log.Query(audit.Filter{})
			require.Len(t, entries, 2)
			for _, entry := range entries {
				assert.Equal(t, audit.OutcomeDenied, entry.Outcome)
				assert.NotContains(t, entry.Detail, secret)
				assert.Contains(t, entry.Detail, path+" "+redact.Placeholder)
			}
		})

		t.Run(path+"/prompt", func(t *testing.T) {
			t.Cleanup(ai.ResetRunnerForTest)
			ai.ResetRunnerForTest()
			ai.RegisterRunner(&stubHubAIRunner{fn: func(context.Context, ai.Request, func(ai.Event)) error { return nil }})
			log, err := audit.NewMemory(audit.DefaultMaxEntries)
			require.NoError(t, err)
			sess := &aiSessionContext{
				Enabled: true, Username: "carol", Authorizer: admin, Recorder: log,
				DialAI: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("unused") },
			}
			require.NoError(t, aiFactoryForSession(nil, sess)(t.Context(), "please set "+stmt, cli.AICandidateOps{}, nil))
			entries := log.Query(audit.Filter{})
			require.Len(t, entries, 1)
			assert.NotContains(t, entries[0].Detail, secret)
			assert.Contains(t, entries[0].Detail, path+" "+redact.Placeholder)
		})
	}

	// The secret sits past the first leaf, inside a block, or in another
	// notation. Each line reaches the tool record, the prompt record and, for a
	// command, DisplayCommand alone, which is all TACACS+ and SSH records have.
	for _, entry := range []struct{ path, leaf, block string }{
		{"l2tp auth radius server r1", "address 192.0.2.1", "l2tp { auth { radius { server r1 { address 192.0.2.1; key " + secret + "; } } } }"},
		{"system authentication radius server 192.0.2.1", "port 1812", "system { authentication { radius { server 192.0.2.1 { port 1812; key " + secret + "; } } } }"},
	} {
		value := entry.path + " " + entry.leaf
		for _, stmt := range []string{
			value + " key " + secret,
			value + "; key " + secret,
			value + "\nkey " + secret,
			value + " | key " + secret,
			value + " -key " + secret,
			value + " { key " + secret + " }",
			entry.path + " { key " + secret + " }",
			entry.path + " key=" + secret,
			strings.ReplaceAll(entry.path, " ", "/") + "/key " + secret,
			strings.ReplaceAll(entry.path, " ", ".") + ".key " + secret,
			`{"` + strings.ReplaceAll(entry.path, " ", `":{"`) + `":{"key":"` + secret + `"}}`,
			entry.block,
		} {
			t.Run(stmt, func(t *testing.T) {
				for _, verb := range []string{"set ", "delete ", "config set ", "config delete "} {
					assert.NotContains(t, config.DisplayCommand(verb+stmt), secret, verb)
				}
				log, err := audit.NewMemory(audit.DefaultMaxEntries)
				require.NoError(t, err)
				sess := &aiSessionContext{Enabled: true, Username: "carol", Authorizer: admin, Recorder: log}
				bridge := &hubAIToolBridge{aiSess: sess, candidate: cli.AICandidateOps{Set: answer(nil), Delete: answer(nil)}}
				_, _ = bridge.CandidateSet(t.Context(), stmt)             //nolint:errcheck // the record is under test
				_, _ = bridge.CandidateDelete(t.Context(), stmt)          //nolint:errcheck // the record is under test
				_, _ = bridge.Execute(t.Context(), "show version\n"+stmt) //nolint:errcheck // the record is under test
				recordAITurn(sess, "prompt", audit.OutcomeSuccess, config.DisplayText("please apply "+stmt))
				entries := log.Query(audit.Filter{})
				require.Len(t, entries, 4)
				for _, recorded := range entries {
					assert.NotContains(t, recorded.Detail, secret)
					assert.Contains(t, recorded.Detail, redact.Placeholder)
				}
			})
		}
		for _, stmt := range []string{value, entry.path, "system name-server 192.0.2.53"} {
			t.Run("kept: "+stmt, func(t *testing.T) {
				for _, verb := range []string{"set ", "delete ", "config set ", "config delete "} {
					assert.Equal(t, verb+stmt, config.DisplayCommand(verb+stmt))
				}
				assert.Equal(t, "explain "+stmt, config.DisplayText("explain "+stmt))
			})
		}
		for _, before := range []string{"show version; ", "show version\n", `"`} {
			assert.NotContains(t, config.DisplayCommand(before+"set "+entry.path+" key "+secret), secret,
				"a statement after another command")
		}
		oneLine := entry.path + " 192.0.2.1 1812 1813 " + secret
		assert.NotContains(t, config.DisplayCommand("config set "+oneLine), secret)
		assert.NotContains(t, config.DisplayCommand("delete "+oneLine), secret)
		assert.NotContains(t, config.DisplayText(oneLine), secret)
	}

	for _, line := range []string{
		"delete bgp peer 192.0.2.1", "delete interface name eth0", "delete data key meta/history/admin",
		"delete container image digest sha256:0123456789ab", "delete agent skill",
	} {
		assert.Equal(t, line, config.DisplayCommand(line), "an operational command stays readable")
	}

	t.Run("unresolved statement", func(t *testing.T) {
		log, err := audit.NewMemory(audit.DefaultMaxEntries)
		require.NoError(t, err)
		bridge := &hubAIToolBridge{aiSess: &aiSessionContext{Username: "carol", Authorizer: admin, Recorder: log}, candidate: cli.AICandidateOps{Set: answer(nil)}}
		_, setErr := bridge.CandidateSet(t.Context(), "key "+secret)
		require.NoError(t, setErr)
		entries := log.Query(audit.Filter{})
		require.Len(t, entries, 1)
		assert.NotContains(t, entries[0].Detail, secret, "a path relative to the edit context resolves to nothing and is masked closed")
	})
}
