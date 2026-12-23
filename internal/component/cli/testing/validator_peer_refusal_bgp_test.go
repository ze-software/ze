// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: all_import_bgp_test.go -- links the BGP engine that fills infra.ValidateBGPPeers

//go:build ze_bgp

package testing

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
)

// twinPeerNoLocalIP holds peer edge deactivated and then active, the active
// one with no `connection local ip`, so the candidate stores the active peer
// under the generated key "edge#1" and the BGP engine, handed the active
// configuration, refuses the peer it reads as edge.
const twinPeerNoLocalIP = `bgp {
  router-id 203.0.113.253
  session {
    asn {
      local 65000
    }
  }
  inactive: peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
  }
  peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
  }
}`

// lonePeerNoLocalIP is the active peer of twinPeerNoLocalIP alone, stored
// under its own name.
const lonePeerNoLocalIP = `bgp {
  router-id 203.0.113.253
  session {
    asn {
      local 65000
    }
  }
  peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
  }
}`

// groupedTwinPeerNoLocalIP is twinPeerNoLocalIP with both peers inside group
// transit.
const groupedTwinPeerNoLocalIP = `bgp {
  router-id 203.0.113.253
  session {
    asn {
      local 65000
    }
  }
  group transit {
    inactive: peer edge {
      connection {
        remote {
          ip 192.0.2.1
        }
      }
      session {
        asn {
          remote 65001
        }
      }
    }
    peer edge {
      connection {
        remote {
          ip 192.0.2.1
        }
      }
      session {
        asn {
          remote 65001
        }
      }
    }
  }
}`

// commitCheckErrors answers the errors the editor's commit check reports for
// content, with the real BGP engine behind infra.ValidateBGPPeers.
func commitCheckErrors(t *testing.T, content string) []cli.ConfigValidationError {
	t.Helper()
	v, err := cli.NewConfigValidator()
	require.NoError(t, err)
	return v.ValidateTransition("", content).Errors
}

// localIPRefusalOf answers the error among issues that opens with the engine's
// refusal of peer for its missing local address, and whether one does.
func localIPRefusalOf(issues []cli.ConfigValidationError, peer string) (cli.ConfigValidationError, bool) {
	opening := "peer " + peer + ": local ip is required"
	for _, issue := range issues {
		if strings.HasPrefix(issue.Message, opening) {
			return issue, true
		}
	}
	return cli.ConfigValidationError{}, false
}

// messagesOf answers the message of each issue, for a failure to print.
func messagesOf(issues []cli.ConfigValidationError) []string {
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		messages = append(messages, issue.Message)
	}
	return messages
}

// TestEditorEngineRefusalNamesTheActiveTwin proves the BGP engine's refusal of
// a peer written after a deactivated twin of the same name reaches the editor
// naming the peer by the key a typed path reaches it by. Method:
// ValidateTransition, the editor's commit check, with the real engine linked,
// over a deactivated peer edge beside an active one that lacks its local
// address, standalone and inside a group, and, as the control that a peer
// stored under its own name keeps it, over the active peer alone.
//
// VALIDATES: bgpPeerErrors reads the peer off the engine's refusal
// (infra.BGPPeerRefusal) and names it by the storage key the candidate holds
// it under (candidateKeys), "edge#1", and no error of the check names it
// "edge" for that refusal.
// PREVENTS: `peer edge: local ip is required`, which at the editor prompt
// names the deactivated twin, so the operator sets the local address of a
// peer the daemon never loads.
// Break: in engineRefusalIssue build the addressed refusal with
// `Peer: refusal.Peer` in place of `Peer: at.key`; the two twin cases go red
// and the lone peer stays green.
func TestEditorEngineRefusalNamesTheActiveTwin(t *testing.T) {
	twins := []struct {
		name    string
		content string
	}{
		{"active twin of a deactivated peer", twinPeerNoLocalIP},
		{"active twin inside a group", groupedTwinPeerNoLocalIP},
	}
	for _, tt := range twins {
		t.Run(tt.name, func(t *testing.T) {
			issues := commitCheckErrors(t, tt.content)
			_, named := localIPRefusalOf(issues, "edge#1")
			assert.True(t, named, "the refusal must name the active peer by its storage key edge#1, got %q", messagesOf(issues))
			for _, issue := range issues {
				assert.NotContains(t, issue.Message, "peer edge: local ip is required",
					"the refusal names the deactivated twin")
			}
		})
	}

	t.Run("lone peer", func(t *testing.T) {
		issues := commitCheckErrors(t, lonePeerNoLocalIP)
		_, named := localIPRefusalOf(issues, "edge")
		assert.True(t, named, "a peer stored under its own name keeps it, got %q", messagesOf(issues))
	})
}

// TestEditorEngineRefusalFixSetsTheLocalAddress proves the engine's refusal of
// a peer with no local address carries the editor command that gives it one,
// addressed to that peer. Method: ValidateTransition with the real engine
// linked over the three configs of TestEditorEngineRefusalNamesTheActiveTwin,
// reading the typed fix of the issue that opens with the refusal.
//
// VALIDATES: the refusal names its setting (infra.BGPPeerRefusal.Setting) and
// engineRefusalIssue writes the `set` of that setting under the peer's place
// in the candidate: its storage key, inside its group when it has one.
// PREVENTS: a refusal that says what is missing and not the command that adds
// it, and a fix that sets the deactivated twin or misses the peer's group.
// Break: drop Setting from the refusal applyLocalAddress answers; every case
// goes red on the missing fix.
func TestEditorEngineRefusalFixSetsTheLocalAddress(t *testing.T) {
	tests := []struct {
		name    string
		content string
		peer    string
		args    []string
	}{
		{
			"active twin of a deactivated peer", twinPeerNoLocalIP, "edge#1",
			[]string{"bgp", "peer", "edge#1", "connection", "local", "ip", "<value>"},
		},
		{
			"active twin inside a group", groupedTwinPeerNoLocalIP, "edge#1",
			[]string{"bgp", "group", "transit", "peer", "edge#1", "connection", "local", "ip", "<value>"},
		},
		{
			"lone peer", lonePeerNoLocalIP, "edge",
			[]string{"bgp", "peer", "edge", "connection", "local", "ip", "<value>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			issues := commitCheckErrors(t, tt.content)
			issue, named := localIPRefusalOf(issues, tt.peer)
			require.True(t, named, "the engine's refusal must name peer %s, got %q", tt.peer, messagesOf(issues))
			require.NotNil(t, issue.Fix, "the refusal must carry its fix: %q", issue.Message)
			assert.Equal(t, "set", issue.Fix.Verb)
			assert.Equal(t, tt.args, issue.Fix.Args)
		})
	}
}

// peerInsideGroupRange holds peer customer inside the range of dynamic group
// ix, on the line peerInsideGroupRangeLine.
const (
	peerInsideGroupRangeLine = 8
	peerInsideGroupRange     = `bgp {
  router-id 203.0.113.253
  session {
    asn {
      local 65000
    }
  }
  peer customer {
    connection {
      remote {
        ip 192.0.2.10
      }
      local {
        ip 192.0.2.254
      }
    }
    session {
      asn {
        remote 65001
      }
      family {
        ipv4/unicast {
          prefix {
            maximum 1000
          }
        }
      }
    }
  }
  group ix {
    connection {
      remote {
        ip dynamic
        connect false
        range 192.0.2.0/24
      }
      local {
        ip 192.0.2.254
      }
    }
    session {
      family {
        ipv4/unicast {
          prefix {
            maximum 1000
          }
        }
      }
    }
  }
}`
)

// TestEditorRefusesAPeerInsideAGroupRange runs the editor's commit check over a
// single peer inside a dynamic group's range, then over the same peer outside.
//
// VALIDATES: the editor reports the overlap once, on the line of the peer, with
// the command that takes the peer out; the configuration without the overlap
// has no such error.
// PREVENTS: an overlap the operator meets at the commit with no line to look
// at, or reported twice, by the editor and by the engine.
// Break: drop the checkPeersInRanges call from validateWithYANG; the engine
// then answers alone, with no typed fix, and the Fix assertion goes red.
func TestEditorRefusesAPeerInsideAGroupRange(t *testing.T) {
	const problem = "bgp peer customer has the address 192.0.2.10, which is inside the range 192.0.2.0/24 of bgp group ix"
	overlaps := func(content string) []cli.ConfigValidationError {
		var found []cli.ConfigValidationError
		for _, issue := range commitCheckErrors(t, content) {
			if strings.HasPrefix(issue.Message, problem) {
				found = append(found, issue)
			}
		}
		return found
	}

	found := overlaps(peerInsideGroupRange)
	require.Len(t, found, 1)
	assert.Equal(t, peerInsideGroupRangeLine, found[0].Line)
	require.NotNil(t, found[0].Fix)
	assert.Equal(t, "delete", found[0].Fix.Verb)
	assert.Equal(t, []string{"bgp", "peer", "customer"}, found[0].Fix.Args)
	assert.True(t, strings.HasSuffix(found[0].Message, "\nfix: delete bgp peer customer"), "got %q", found[0].Message)

	outside := strings.Replace(peerInsideGroupRange, "ip 192.0.2.10", "ip 198.51.100.10", 1)
	assert.Empty(t, overlaps(outside))
}
