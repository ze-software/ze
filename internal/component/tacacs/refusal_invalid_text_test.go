// Design: docs/architecture/aaa-tacacs.md -- refusals and unapplicable grants with invalid display text
// Detail: reply.go -- validateReplyBody, replyTextError, isRefusalStatus
// Detail: client.go -- exchange, sendToChosen, handleInvalidTextReply
// Detail: server_down.go -- noteExchange, checkServer
// Detail: authenticator.go -- evaluateSessionGrant, handlePass
// Detail: authorizer.go -- authorize, applyAuthorizationArgs
//
// VALIDATES: AC-1 through AC-9 of spec-tacacs-refusal-survives-invalid-text.md:
//   - refusals with invalid display text stay refusals and never fall through;
//   - ERROR with invalid display text stays an ERROR and counts as an answer;
//   - applicable grants with invalid display text are not used;
//   - unapplicable grants with invalid display text are refused (RFC 8907
//     Sections 6.1 and 10.5.4) with their own warning and unchanged server state;
//   - invalid-text refusals close and evict pooled single-connect connections;
//   - background server checks accept refusals with invalid text;
//   - dropped invalid bytes never appear in logs or errors.
// PREVENTS: a TACACS+ server refusal carrying non-ASCII or control characters
// turning into a local login or local command permission.

package tacacs

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

const (
	invalidTextFrench = "Accès refusé"
	invalidTextArg    = "acl=é"
)

type invalidTextSample struct {
	name string
	text string
}

var invalidTextSamples = []invalidTextSample{
	{name: "control-lf", text: "bad\nmsg"},
	{name: "del", text: "bad\x7fmsg"},
	{name: "non-ascii", text: invalidTextFrench},
}

func buildAuthenBody(status uint8, serverMsg string) []byte {
	body := make([]byte, 6+len(serverMsg))
	body[0] = status
	binary.BigEndian.PutUint16(body[2:4], uint16(len(serverMsg))) //nolint:gosec // test fixture lengths fit uint16
	copy(body[6:], serverMsg)
	return body
}

func buildAuthorBody(status uint8, serverMsg, data string, args []string) []byte {
	argBytes := 0
	for _, arg := range args {
		argBytes += len(arg)
	}
	body := make([]byte, 6+len(args)+len(serverMsg)+len(data)+argBytes)
	body[0] = status
	body[1] = uint8(len(args))                                    //nolint:gosec // test fixture arg counts fit uint8
	binary.BigEndian.PutUint16(body[2:4], uint16(len(serverMsg))) //nolint:gosec // test fixture lengths fit uint16
	binary.BigEndian.PutUint16(body[4:6], uint16(len(data)))      //nolint:gosec // test fixture lengths fit uint16
	off := 6
	for _, arg := range args {
		body[off] = uint8(len(arg)) //nolint:gosec // test fixture arg lengths fit uint8
		off++
	}
	off += copy(body[off:], serverMsg)
	off += copy(body[off:], data)
	for _, arg := range args {
		off += copy(body[off:], arg)
	}
	return body
}

func buildAcctBody(status uint8, serverMsg, data string) []byte {
	body := make([]byte, 5+len(serverMsg)+len(data))
	binary.BigEndian.PutUint16(body[0:2], uint16(len(serverMsg))) //nolint:gosec // test fixture lengths fit uint16
	binary.BigEndian.PutUint16(body[2:4], uint16(len(data)))      //nolint:gosec // test fixture lengths fit uint16
	body[4] = status
	copy(body[5:], serverMsg)
	copy(body[5+len(serverMsg):], data)
	return body
}

func authorBodyWithInvalidField(status uint8, field, bad string, baseArgs []string) []byte {
	switch field {
	case "server_msg":
		return buildAuthorBody(status, bad, "", baseArgs)
	case "data":
		return buildAuthorBody(status, "", bad, baseArgs)
	case "arg":
		args := append(append([]string(nil), baseArgs...), "note="+bad)
		return buildAuthorBody(status, "", "", args)
	default:
		panic("BUG: unknown test field " + field)
	}
}

// TestRefusalWithInvalidTextStaysARefusal validates AC-1 and AC-2 on the wire:
// every refusing authentication and authorization status carrying invalid text
// in any text field and of any invalid byte class stays a terminal refusal,
// never contacts a backup server, and never falls through to local fallback.
//
// VALIDATES: AC-1 and AC-2.
// PREVENTS: a central refusal with non-ASCII or control characters becoming a
// local login or local command permission.
func TestRefusalWithInvalidTextStaysARefusal(t *testing.T) {
	t.Run("authentication refusals", func(t *testing.T) {
		statuses := []struct {
			name   string
			status uint8
		}{
			{"FAIL", AuthenStatusFail},
			{"RESTART", AuthenStatusRestart},
			{"FOLLOW", AuthenStatusFollow},
		}
		for _, st := range statuses {
			for _, sample := range invalidTextSamples {
				t.Run(st.name+"/"+sample.name, func(t *testing.T) {
					primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
						return buildAuthenBody(st.status, sample.text)
					})
					backup := newDownServer(t, downTestKey, profileReplies(15))
					client, _ := downTestClient(t, primary, backup)
					local := &localUsers{}
					chain := &aaa.ChainAuthenticator{
						Backends: []aaa.Authenticator{downTestAuthenticator(client), local},
					}

					result, err := chain.Authenticate(downTestLogin)
					require.ErrorIs(t, err, aaa.ErrAuthRejected)
					assert.False(t, result.Authenticated)
					assert.Equal(t, backendName, result.Source)
					assert.Empty(t, backup.received(), "backup server must not be contacted after refusal")
					assert.Zero(t, local.calls, "local fallback must not be consulted after refusal")
				})
			}
		}
	})

	t.Run("authorization refusals", func(t *testing.T) {
		statuses := []struct {
			name   string
			status uint8
		}{
			{"FAIL", AuthorStatusFail},
			{"FOLLOW", AuthorStatusFollow},
		}
		fields := []string{"server_msg", "data", "arg"}
		for _, st := range statuses {
			for _, field := range fields {
				for _, sample := range invalidTextSamples {
					t.Run("command/"+st.name+"/"+field+"/"+sample.name, func(t *testing.T) {
						primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
							return authorBodyWithInvalidField(st.status, field, sample.text, nil)
						})
						backup := newDownServer(t, downTestKey, statusReply(AuthorStatusPassAdd))
						client, _ := downTestClient(t, primary, backup)
						local := &allowAll{}
						authorizer := newTacacsAuthorizer(client, local)

						assert.False(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
						assert.Empty(t, backup.received(), "backup server must not be contacted after refusal")
						assert.Zero(t, local.calls, "local fallback must not decide after refusal")
					})

					t.Run("session/"+st.name+"/"+field+"/"+sample.name, func(t *testing.T) {
						primary := newDownServer(t, downTestKey, func(hdr PacketHeader, _ []byte) []byte {
							if hdr.Type == typeAuthentication {
								return buildAuthenBody(AuthenStatusPass, "")
							}
							return authorBodyWithInvalidField(st.status, field, sample.text, nil)
						})
						backup := newDownServer(t, downTestKey, profileReplies(15))
						client, _ := downTestClient(t, primary, backup)
						local := &localUsers{}
						chain := &aaa.ChainAuthenticator{
							Backends: []aaa.Authenticator{downTestAuthenticator(client), local},
						}

						result, err := chain.Authenticate(downTestLogin)
						require.ErrorIs(t, err, aaa.ErrAuthRejected)
						assert.False(t, result.Authenticated)
						assert.Equal(t, backendName, result.Source)
						assert.Empty(t, backup.received(), "backup server must not be contacted after session refusal")
						assert.Zero(t, local.calls, "local fallback must not decide after session refusal")
					})
				}
			}
		}
	})
}

// TestErrorStatusWithInvalidTextUsesTheNextServer validates AC-3: an ERROR
// reply carrying invalid text is still handled as ERROR, asks the next server,
// and counts the first server as having answered.
//
// VALIDATES: AC-3.
// PREVENTS: an ERROR reply with invalid text stopping failover or leaving a
// responsive server marked down.
func TestErrorStatusWithInvalidTextUsesTheNextServer(t *testing.T) {
	t.Run("authentication", func(t *testing.T) {
		primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAuthenBody(AuthenStatusError, invalidTextFrench)
		})
		backup := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAuthenBody(AuthenStatusPass, "Welcome")
		})
		client, _ := downTestClient(t, primary, backup)

		reply, err := client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		assert.Equal(t, uint8(AuthenStatusPass), reply.Status)
		assert.Len(t, primary.received(), 1)
		assert.Len(t, backup.received(), 1)

		// A down server that answers ERROR with invalid text counts as answered.
		// loginsOnly keeps the background check from bringing it up first.
		downPrimary := newDownServer(t, downTestKey, loginsOnly(func(_ PacketHeader, _ []byte) []byte {
			return buildAuthenBody(AuthenStatusError, invalidTextFrench)
		}))
		alone, _ := downTestClient(t, downPrimary)
		markDown(alone, downPrimary)
		_, err = alone.authenticateWith("alice", "secret", "ssh", "192.0.2.1", aaa.AnyServer)
		require.Error(t, err)
		assert.Equal(t, []string{downPrimary.addr()}, upAddresses(alone))
	})

	t.Run("authorization", func(t *testing.T) {
		primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAuthorBody(AuthorStatusError, invalidTextFrench, invalidTextFrench, nil)
		})
		backup := newDownServer(t, downTestKey, statusReply(AuthorStatusPassAdd))
		client, _ := downTestClient(t, primary, backup)
		authorizer := newTacacsAuthorizer(client, &fakeLocalAuthz{allow: false})

		assert.True(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		assert.Len(t, primary.received(), 1)
		assert.Len(t, backup.received(), 1)

		downPrimary := newDownServer(t, downTestKey, loginsOnly(func(_ PacketHeader, _ []byte) []byte {
			return buildAuthorBody(AuthorStatusError, invalidTextFrench, invalidTextFrench, nil)
		}))
		alone, _ := downTestClient(t, downPrimary)
		markDown(alone, downPrimary)
		_, err := alone.sendAuthorizationWith(&AuthorRequest{
			User: "alice", Port: portSSH, RemAddr: "192.0.2.1",
			Args: []string{"service=shell", "cmd=show"},
		}, aaa.AnyServer, nil)
		require.Error(t, err)
		assert.Equal(t, []string{downPrimary.addr()}, upAddresses(alone))
	})

	t.Run("accounting", func(t *testing.T) {
		primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAcctBody(AcctStatusError, invalidTextFrench, invalidTextFrench)
		})
		backup := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAcctBody(AcctStatusSuccess, "", "")
		})
		client, _ := downTestClient(t, primary, backup)

		reply, err := client.SendAccounting(&AcctRequest{
			Flags: AcctFlagStart, User: "alice", Port: portSSH, RemAddr: "192.0.2.1",
			Args: []string{"task_id=1", "service=shell", "cmd=show"},
		})
		require.NoError(t, err)
		assert.Equal(t, uint8(AcctStatusSuccess), reply.Status)
		assert.Len(t, primary.received(), 1)
		assert.Len(t, backup.received(), 1)

		downPrimary := newDownServer(t, downTestKey, loginsOnly(func(_ PacketHeader, _ []byte) []byte {
			return buildAcctBody(AcctStatusError, invalidTextFrench, invalidTextFrench)
		}))
		alone, _ := downTestClient(t, downPrimary)
		markDown(alone, downPrimary)
		_, err = alone.SendAccounting(&AcctRequest{
			Flags: AcctFlagStart, User: "alice", Port: portSSH, RemAddr: "192.0.2.1",
			Args: []string{"task_id=1", "service=shell", "cmd=show"},
		})
		require.Error(t, err)
		assert.Equal(t, []string{downPrimary.addr()}, upAddresses(alone))
	})
}

// TestGrantWithInvalidTextIsNotUsed validates AC-4: an authentication PASS,
// accounting SUCCESS, or authorization grant whose arguments Ze could apply is
// not used when it carries invalid text in its message, data, or a disregarded
// optional argument; the next server is asked and server up/down state stays
// unchanged.
//
// VALIDATES: AC-4.
// PREVENTS: invalid display text in a granting reply being accepted or turning
// an applicable grant into a terminal refusal.
func TestGrantWithInvalidTextIsNotUsed(t *testing.T) {
	t.Run("authentication PASS", func(t *testing.T) {
		for _, sample := range invalidTextSamples {
			t.Run(sample.name, func(t *testing.T) {
				primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
					return buildAuthenBody(AuthenStatusPass, sample.text)
				})
				backup := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
					return buildAuthenBody(AuthenStatusPass, "Welcome")
				})
				client, _ := downTestClient(t, primary, backup)

				reply, err := client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
				require.NoError(t, err)
				assert.Equal(t, "Welcome", reply.ServerMsg)
				assert.Len(t, primary.received(), 1)
				assert.Len(t, backup.received(), 1)
				assert.Equal(t, []string{primary.addr(), backup.addr()}, upAddresses(client))

				// Down server stays down when it sends PASS with invalid text.
				downPrimary := newDownServer(t, downTestKey, loginsOnly(func(_ PacketHeader, _ []byte) []byte {
					return buildAuthenBody(AuthenStatusPass, sample.text)
				}))
				alone, _ := downTestClient(t, downPrimary)
				markDown(alone, downPrimary)
				reply, err = alone.authenticateWith("alice", "secret", "ssh", "192.0.2.1", aaa.AnyServer)
				require.Error(t, err)
				assert.Nil(t, reply)
				assert.Empty(t, upAddresses(alone))
			})
		}
	})

	t.Run("accounting SUCCESS", func(t *testing.T) {
		cases := []struct {
			name string
			msg  string
			data string
		}{
			{"invalid server_msg", invalidTextFrench, ""},
			{"invalid data", "", "bad\nmsg"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
					return buildAcctBody(AcctStatusSuccess, tc.msg, tc.data)
				})
				backup := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
					return buildAcctBody(AcctStatusSuccess, "ok", "")
				})
				client, _ := downTestClient(t, primary, backup)

				reply, err := client.SendAccounting(&AcctRequest{
					Flags: AcctFlagStart, User: "alice", Port: portSSH, RemAddr: "192.0.2.1",
					Args: []string{"task_id=1", "service=shell", "cmd=show"},
				})
				require.NoError(t, err)
				assert.Equal(t, "ok", reply.ServerMsg)
				assert.Len(t, primary.received(), 1)
				assert.Len(t, backup.received(), 1)

				downPrimary := newDownServer(t, downTestKey, loginsOnly(func(_ PacketHeader, _ []byte) []byte {
					return buildAcctBody(AcctStatusSuccess, tc.msg, tc.data)
				}))
				alone, _ := downTestClient(t, downPrimary)
				markDown(alone, downPrimary)
				reply, err = alone.SendAccounting(&AcctRequest{
					Flags: AcctFlagStart, User: "alice", Port: portSSH, RemAddr: "192.0.2.1",
					Args: []string{"task_id=1", "service=shell", "cmd=show"},
				})
				require.Error(t, err)
				assert.Nil(t, reply)
				assert.Empty(t, upAddresses(alone))
			})
		}
	})

	t.Run("applicable command authorization grants", func(t *testing.T) {
		statuses := []struct {
			name     string
			status   uint8
			baseArgs []string
		}{
			{"PASS_ADD", AuthorStatusPassAdd, nil},
			{"PASS_REPL", AuthorStatusPassRepl, []string{"service=shell", "cmd=show", "cmd-arg=version"}},
		}
		variants := []struct {
			name string
			body func(status uint8, baseArgs []string) []byte
		}{
			{"invalid server_msg", func(status uint8, baseArgs []string) []byte {
				return buildAuthorBody(status, invalidTextFrench, "", baseArgs)
			}},
			{"invalid data", func(status uint8, baseArgs []string) []byte {
				return buildAuthorBody(status, "", "bad\x7fdata", baseArgs)
			}},
			{"invalid disregarded optional arg", func(status uint8, baseArgs []string) []byte {
				args := append(append([]string(nil), baseArgs...), "note*é")
				return buildAuthorBody(status, "", "", args)
			}},
		}
		for _, st := range statuses {
			for _, v := range variants {
				t.Run(st.name+"/"+v.name, func(t *testing.T) {
					primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
						return v.body(st.status, st.baseArgs)
					})
					backup := newDownServer(t, downTestKey, statusReply(AuthorStatusFail))
					client, _ := downTestClient(t, primary, backup)
					local := &allowAll{}
					authorizer := newTacacsAuthorizer(client, local)

					// Backup's FAIL decides because primary's invalid-text grant was skipped.
					assert.False(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
					assert.Len(t, primary.received(), 1)
					assert.Len(t, backup.received(), 1)
					assert.Zero(t, local.calls)
					assert.Equal(t, []string{primary.addr(), backup.addr()}, upAddresses(client))

					// Without a backup, local fallback decides and primary's grant is not used.
					alone, _ := downTestClient(t, primary)
					localDeny := &fakeLocalAuthz{allow: false}
					assert.False(t, newTacacsAuthorizer(alone, localDeny).Authorize("alice", "192.0.2.1:22", "show version", true))
					assert.Equal(t, 1, localDeny.calls)
				})
			}
		}
	})

	t.Run("applicable session authorization grants", func(t *testing.T) {
		statuses := []struct {
			name     string
			status   uint8
			baseArgs []string
		}{
			{"PASS_ADD", AuthorStatusPassAdd, []string{"priv-lvl=15"}},
			{"PASS_REPL", AuthorStatusPassRepl, []string{"service=shell", "cmd=", "priv-lvl=15"}},
		}
		for _, st := range statuses {
			for _, variant := range []string{"server_msg", "data", "optional-arg"} {
				t.Run(st.name+"/"+variant, func(t *testing.T) {
					primary := newDownServer(t, downTestKey, func(hdr PacketHeader, _ []byte) []byte {
						if hdr.Type == typeAuthentication {
							return buildAuthenBody(AuthenStatusPass, "")
						}
						switch variant {
						case "server_msg":
							return buildAuthorBody(st.status, invalidTextFrench, "", st.baseArgs)
						case "data":
							return buildAuthorBody(st.status, "", "bad\ndata", st.baseArgs)
						default:
							args := append(append([]string(nil), st.baseArgs...), "note*é")
							return buildAuthorBody(st.status, "", "", args)
						}
					})
					backup := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
						return buildAuthorBody(AuthorStatusPassAdd, "", "", []string{"priv-lvl=15"})
					})
					client, _ := downTestClient(t, primary, backup)
					auth := downTestAuthenticator(client)

					result, err := auth.Authenticate(downTestLogin)
					require.NoError(t, err)
					assert.True(t, result.Authenticated)
					assert.Equal(t, []string{"admin"}, result.Profiles)
					assert.Len(t, backup.received(), 1, "backup must handle session authorization after primary grant with invalid text is skipped")
				})
			}
		}
	})
}

// TestGrantWithUnusableMandatoryArgumentAndInvalidTextIsRefused validates AC-7:
// a PASS_ADD or PASS_REPL carrying invalid text in any field that Ze would
// refuse if its text were valid stays a refusal for both commands and sessions,
// never asks a backup server or local fallback, and leaves server up/down state
// unchanged.
//
// VALIDATES: AC-7 (RFC 8907 Sections 6.1 and 10.5.4).
// PREVENTS: an unapplicable authorization grant falling through to local
// profiles or another server merely because the reply also has invalid text.
func TestGrantWithUnusableMandatoryArgumentAndInvalidTextIsRefused(t *testing.T) {
	t.Run("command authorization", func(t *testing.T) {
		cases := []struct {
			name   string
			status uint8
			msg    string
			args   []string
		}{
			{"PASS_ADD/mandatory-invalid-bytes", AuthorStatusPassAdd, "", []string{invalidTextArg}},
			{"PASS_REPL/mandatory-invalid-bytes", AuthorStatusPassRepl, "", []string{"service=shell", "cmd=show", "cmd-arg=version", invalidTextArg}},
			{"PASS_ADD/unrecognized-mandatory-invalid-msg", AuthorStatusPassAdd, invalidTextFrench, []string{"acl=x"}},
			{"PASS_REPL/unrecognized-mandatory-invalid-msg", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd=show", "cmd-arg=version", "acl=x"}},
			{"PASS_ADD/conflicting-cmd-invalid-msg", AuthorStatusPassAdd, invalidTextFrench, []string{"cmd=other"}},
			{"PASS_REPL/missing-cmd-arg-invalid-msg", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd=show"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				primary := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
					return buildAuthorBody(tc.status, tc.msg, "", tc.args)
				})
				backup := newDownServer(t, downTestKey, statusReply(AuthorStatusPassAdd))
				client, _ := downTestClient(t, primary, backup)
				local := &allowAll{}
				authorizer := newTacacsAuthorizer(client, local)

				assert.False(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
				assert.Empty(t, backup.received(), "backup must not be contacted after AC-7 refusal")
				assert.Zero(t, local.calls, "local profiles must not decide after AC-7 refusal")
				assert.Equal(t, []string{primary.addr(), backup.addr()}, upAddresses(client), "up server stays up")

				// A down server stays down after an AC-7 refusal.
				downPrimary := newDownServer(t, downTestKey, loginsOnly(func(_ PacketHeader, _ []byte) []byte {
					return buildAuthorBody(tc.status, tc.msg, "", tc.args)
				}))
				alone, _ := downTestClient(t, downPrimary)
				markDown(alone, downPrimary)
				strictAuth := newTacacsAuthorizerWithFallback(alone, local, nil, true)
				assert.False(t, strictAuth.Authorize("alice", "192.0.2.1:22", "show version", true))
				assert.Empty(t, upAddresses(alone), "down server stays down on AC-7 refusal")
			})
		}
	})

	t.Run("session authorization", func(t *testing.T) {
		cases := []struct {
			name     string
			status   uint8
			msg      string
			args     []string
			loginSet map[int]string
		}{
			{"PASS_ADD/mandatory-invalid-bytes", AuthorStatusPassAdd, "", []string{"priv-lvl=15", invalidTextArg}, nil},
			{"PASS_REPL/mandatory-invalid-bytes", AuthorStatusPassRepl, "", []string{"service=shell", "cmd=", "priv-lvl=15", invalidTextArg}, nil},
			{"PASS_ADD/unrecognized-mandatory-invalid-msg", AuthorStatusPassAdd, invalidTextFrench, []string{"priv-lvl=15", "acl=x"}, nil},
			{"PASS_REPL/unrecognized-mandatory-invalid-msg", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd=", "priv-lvl=15", "acl=x"}, nil},
			{"PASS_REPL/missing-service-cmd-invalid-msg", AuthorStatusPassRepl, invalidTextFrench, []string{"priv-lvl=15"}, nil},
			{"PASS_ADD/unmapped-mandatory-priv-lvl", AuthorStatusPassAdd, invalidTextFrench, []string{"priv-lvl=7"}, nil},
			{"PASS_REPL/unmapped-mandatory-priv-lvl", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd=", "priv-lvl=7"}, nil},
			{"PASS_ADD/unmapped-optional-priv-lvl", AuthorStatusPassAdd, invalidTextFrench, []string{"priv-lvl*7"}, nil},
			{"PASS_REPL/unmapped-optional-priv-lvl", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd=", "priv-lvl*7"}, nil},
			{"PASS_ADD/absent-priv-lvl-level-1-unmapped", AuthorStatusPassAdd, invalidTextFrench, nil, nil},
			{"PASS_REPL/absent-priv-lvl-level-1-unmapped", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd="}, nil},
			{"PASS_ADD/reserved-login-set", AuthorStatusPassAdd, invalidTextFrench, []string{"priv-lvl=15"}, map[int]string{15: aaa.ReservedInternalPrefix + "bad"}},
			{"PASS_REPL/reserved-login-set", AuthorStatusPassRepl, invalidTextFrench, []string{"service=shell", "cmd=", "priv-lvl=15"}, map[int]string{15: aaa.ReservedInternalPrefix + "bad"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				primary := newDownServer(t, downTestKey, func(hdr PacketHeader, _ []byte) []byte {
					if hdr.Type == typeAuthentication {
						return buildAuthenBody(AuthenStatusPass, "")
					}
					return buildAuthorBody(tc.status, tc.msg, "", tc.args)
				})
				backup := newDownServer(t, downTestKey, profileReplies(15))
				client, _ := downTestClient(t, primary, backup)
				auth := newTacacsAuthenticator(client, map[int][]string{15: {"admin"}}, tc.loginSet, nil)
				local := &localUsers{}
				chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{auth, local}}

				result, err := chain.Authenticate(downTestLogin)
				require.ErrorIs(t, err, aaa.ErrAuthRejected)
				assert.False(t, result.Authenticated)
				assert.Equal(t, backendName, result.Source)
				assert.Empty(t, backup.received(), "backup must not be contacted after AC-7 session refusal")
				assert.Zero(t, local.calls, "local fallback must not decide after AC-7 session refusal")
				assert.Equal(t, []string{primary.addr(), backup.addr()}, upAddresses(client), "up server stays up")
			})
		}
	})
}

// TestInvalidTextRefusalLeavesThePool validates AC-8: when an AC-1, AC-2, or
// AC-7 refusal arrives on an already-pooled single-connect connection, the
// refusal is delivered, the pooled connection is closed and evicted, and the
// next request dials a fresh connection — while a clean refusal keeps the
// pooled connection open.
//
// VALIDATES: AC-8.
// PREVENTS: a connection that delivered invalid display text staying in the
// single-connect pool.
func TestInvalidTextRefusalLeavesThePool(t *testing.T) {
	t.Run("AC-1 authen refusal evicts pooled conn", func(t *testing.T) {
		srv := newSessionServer(t, downTestKey, true)
		var call atomic.Int32
		srv.replyBodyFn = func(_ int, _ []byte) []byte {
			if call.Add(1) == 2 {
				return buildAuthenBody(AuthenStatusFail, invalidTextFrench)
			}
			return buildAuthenBody(AuthenStatusPass, "")
		}
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: srv.addr(), Key: downTestKey, SourceAddress: "auto"}},
			Timeout: time.Second,
		})
		t.Cleanup(client.Close)

		reply, err := client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		require.Equal(t, uint8(AuthenStatusPass), reply.Status)
		require.Len(t, srv.connections(), 1)

		reply, err = client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		require.Equal(t, uint8(AuthenStatusFail), reply.Status)
		waitClosed(t, srv.connections()[0])

		reply, err = client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		require.Equal(t, uint8(AuthenStatusPass), reply.Status)
		assert.Len(t, srv.connections(), 2, "next request must dial a fresh connection")
	})

	t.Run("AC-2 author refusal evicts pooled conn", func(t *testing.T) {
		srv := newSessionServer(t, downTestKey, true)
		var call atomic.Int32
		srv.replyBodyFn = func(_ int, _ []byte) []byte {
			if call.Add(1) == 2 {
				return buildAuthorBody(AuthorStatusFail, invalidTextFrench, "", nil)
			}
			return buildAuthorBody(AuthorStatusPassAdd, "", "", nil)
		}
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: srv.addr(), Key: downTestKey, SourceAddress: "auto"}},
			Timeout: time.Second,
		})
		t.Cleanup(client.Close)
		authorizer := newTacacsAuthorizer(client, &allowAll{})

		require.True(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		require.Len(t, srv.connections(), 1)

		require.False(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		waitClosed(t, srv.connections()[0])

		require.True(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		assert.Len(t, srv.connections(), 2, "next request must dial a fresh connection")
	})

	t.Run("AC-7 unapplicable grant refusal evicts pooled conn", func(t *testing.T) {
		srv := newSessionServer(t, downTestKey, true)
		var call atomic.Int32
		srv.replyBodyFn = func(_ int, _ []byte) []byte {
			if call.Add(1) == 2 {
				return buildAuthorBody(AuthorStatusPassAdd, "", "", []string{invalidTextArg})
			}
			return buildAuthorBody(AuthorStatusPassAdd, "", "", nil)
		}
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: srv.addr(), Key: downTestKey, SourceAddress: "auto"}},
			Timeout: time.Second,
		})
		t.Cleanup(client.Close)
		authorizer := newTacacsAuthorizer(client, &allowAll{})

		require.True(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		require.Len(t, srv.connections(), 1)

		require.False(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		waitClosed(t, srv.connections()[0])

		require.True(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))
		assert.Len(t, srv.connections(), 2, "next request must dial a fresh connection")
	})

	t.Run("clean refusal keeps pooled conn", func(t *testing.T) {
		srv := newSessionServer(t, downTestKey, true)
		var call atomic.Int32
		srv.replyBodyFn = func(_ int, _ []byte) []byte {
			if call.Add(1) == 2 {
				return buildAuthenBody(AuthenStatusFail, "Access denied")
			}
			return buildAuthenBody(AuthenStatusPass, "")
		}
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: srv.addr(), Key: downTestKey, SourceAddress: "auto"}},
			Timeout: time.Second,
		})
		t.Cleanup(client.Close)

		reply, err := client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		require.Equal(t, uint8(AuthenStatusPass), reply.Status)

		reply, err = client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		require.Equal(t, uint8(AuthenStatusFail), reply.Status)

		reply, err = client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		require.Equal(t, uint8(AuthenStatusPass), reply.Status)
		assert.Len(t, srv.connections(), 1, "clean refusal must keep the pooled connection")
		assert.Len(t, srv.requestsOn(0), 3)
	})
}

// TestServerCheckAcceptsRefusalWithInvalidText validates AC-5: a server marked
// down returns to use when it answers the background check with FAIL and
// invalid text, while a server replying under the wrong secret stays down.
//
// VALIDATES: AC-5.
// PREVENTS: a server that refuses the check user with a localized message
// staying permanently marked down.
func TestServerCheckAcceptsRefusalWithInvalidText(t *testing.T) {
	t.Run("refusal with invalid text returns server to up", func(t *testing.T) {
		server := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAuthenBody(AuthenStatusFail, invalidTextFrench)
		})
		client, _ := downTestClient(t, server)
		markDown(client, server)

		require.Eventually(t, func() bool { return len(upAddresses(client)) == 1 }, downTestWait, time.Millisecond)
		assert.Equal(t, []string{server.addr()}, upAddresses(client))
		assert.Len(t, server.checked(), 1)
	})

	t.Run("wrong secret keeps server down", func(t *testing.T) {
		server := newDownServer(t, []byte("wrong-secret"), func(_ PacketHeader, _ []byte) []byte {
			return buildAuthenBody(AuthenStatusFail, invalidTextFrench)
		})
		client, clock := downTestClient(t, server)
		markDown(client, server)

		require.True(t, clock.AwaitTimers(1, downTestWait), "failed check must re-arm the timer")
		assert.Empty(t, upAddresses(client))
	})
}

// TestDroppedRefusalTextIsLoggedWithoutItsBytes validates AC-6 and AC-9:
// explicit refusals with invalid text and AC-7 grant refusals each emit their
// own warning naming the server, reason, byte offset, and fix, without ever
// writing the invalid bytes to logs or errors, and AC-9 never says the server
// refused.
//
// VALIDATES: AC-6 and AC-9.
// PREVENTS: invalid wire bytes leaking into logs/errors or AC-7 misreporting
// that the server refused when the server actually permitted with unapplicable
// arguments.
func TestDroppedRefusalTextIsLoggedWithoutItsBytes(t *testing.T) {
	t.Run("AC-6 explicit refusal warning", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		srv := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAuthenBody(AuthenStatusFail, invalidTextFrench)
		})
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: srv.addr(), Key: downTestKey, SourceAddress: "auto"}},
			Timeout: time.Second,
			Logger:  logger,
		})
		t.Cleanup(client.Close)

		reply, err := client.Authenticate("alice", "secret", "ssh", "192.0.2.1")
		require.NoError(t, err)
		assert.Equal(t, uint8(AuthenStatusFail), reply.Status)
		assert.Empty(t, reply.ServerMsg)

		out := logs.String()
		assert.Contains(t, out, srv.addr())
		assert.Contains(t, out, "TACACS+ server refused the request; its message was dropped because it is not printable ASCII")
		assert.Contains(t, out, "byte 3")
		assert.Contains(t, out, "fix=")
		assert.Contains(t, out, "code="+codeTACACSReplyInvalidText)
		assert.NotContains(t, out, invalidTextFrench)
		assert.NotContains(t, out, "\xc3\xa8")
		assert.NotContains(t, out, "\xc3\xa9")
	})

	t.Run("AC-9 unapplicable grant warning", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		srv := newDownServer(t, downTestKey, func(_ PacketHeader, _ []byte) []byte {
			return buildAuthorBody(AuthorStatusPassAdd, invalidTextFrench, "", []string{invalidTextArg})
		})
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: srv.addr(), Key: downTestKey, SourceAddress: "auto"}},
			Timeout: time.Second,
			Logger:  logger,
		})
		t.Cleanup(client.Close)
		authorizer := newTacacsAuthorizerWithFallback(client, &allowAll{}, logger, false)

		assert.False(t, authorizer.Authorize("alice", "192.0.2.1:22", "show version", true))

		out := logs.String()
		assert.Contains(t, out, srv.addr())
		assert.Contains(t, out, "TACACS+ server permitted the request with arguments Ze cannot apply, so Ze refused it")
		assert.Contains(t, out, "byte ")
		assert.Contains(t, out, "fix=")
		assert.Contains(t, out, "code="+codeTACACSReplyInvalidText)
		assert.NotContains(t, out, invalidTextFrench)
		assert.NotContains(t, out, invalidTextArg)
		assert.NotContains(t, out, "\xc3\xa8")
		assert.NotContains(t, out, "\xc3\xa9")
		assert.NotContains(t, out, "server refused", "AC-9 must never say the server refused")
	})
}
