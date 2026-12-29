// Design: docs/architecture/cli/error-surface.md -- a refused commit
// Related: model_commands_commit.go -- CommitRefusal, blockingIssues
// Related: validator.go -- ConfigValidationError.Missing

package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestNoCommitGoesOverAMissingPeerSetting validates a peer with no remote AS as the
// editor does, and asks for a commit with and without force.
//
// VALIDATES: both are refused as an error with the set command, and neither offers
// force. The setting stays a warning while the operator types.
// PREVENTS: an offer of `commit now force` that the daemon then refuses.
func TestNoCommitGoesOverAMissingPeerSetting(t *testing.T) {
	validator, err := NewConfigValidator()
	if err != nil {
		t.Fatal(err)
	}
	result := validator.Validate(`bgp {
  router-id 192.0.2.1
  session { asn { local 65000 } }
  peer paris {
    connection {
      local { ip 192.0.2.1 }
      remote { ip 192.0.2.3 }
    }
  }
}
`)
	if len(result.Errors) != 0 || len(result.Warnings) == 0 {
		t.Fatalf("while typing: errors %+v, warnings %+v, want warnings alone", result.Errors, result.Warnings)
	}
	for _, force := range []bool{false, true} {
		text, refused := CommitRefusal(result, force, "commit now force", nil)
		if !refused {
			t.Fatalf("force %v: the commit is not refused", force)
		}
		if !strings.HasPrefix(text, "commit blocked: 1 error(s)") {
			t.Errorf("force %v: %q does not count the missing setting as an error", force, text)
		}
		if strings.Contains(text, "commits over the warnings") {
			t.Errorf("force %v: %q offers force", force, text)
		}
		if !strings.Contains(text, "set bgp peer paris session asn remote <value>") {
			t.Errorf("force %v: %q has no command", force, text)
		}
	}
}

// TestCommitVerifyDoesNotAskTheDaemonOverAMissingSetting verifies a peer with no
// remote AS with a daemon connected.
//
// VALIDATES: the missing setting is one error, and the daemon is not asked.
// PREVENTS: the same peer refused twice in one answer.
func TestCommitVerifyDoesNotAskTheDaemonOverAMissingSetting(t *testing.T) {
	model, _, _ := newCommitGrammarModel(t, "")
	if _, err := model.dispatchCommand(peerWithoutRemoteASN); err != nil {
		t.Fatal(err)
	}
	asked := false
	model.editor.SetLiveVerifyHook(func(context.Context, sourceaccess.CommitOrigin, string) ([]rpc.VerifyWarning, error) {
		asked = true
		return nil, nil
	})
	result, err := model.dispatchCommand("commit verify")
	if err != nil {
		t.Fatal(err)
	}
	if asked {
		t.Error("the daemon was asked")
	}
	if !strings.Contains(result.statusMessage, "1 error(s), 0 warning(s)") {
		t.Errorf("status %q does not count one error", result.statusMessage)
	}
}

// TestCommitOverAPeerOfANetworkInstance validates peers of instance red as the editor
// does: one that is complete through its group and its bgp level, and one with no remote AS.
//
// VALIDATES: the complete peer raises nothing. The other is refused, forced or not, with
// its command, and force is not offered.
// PREVENTS: a complete configuration that no plain commit takes, because the check read
// the peer without what it inherits.
func TestCommitOverAPeerOfANetworkInstance(t *testing.T) {
	t.Cleanup(config.SetSchemaOSForTest("linux"))
	validator, err := NewConfigValidator()
	if err != nil {
		t.Fatal(err)
	}
	const block = `interface { backend kernel; dummy d0 { } }
network { instance red { table 1001; interface [ d0 ]; bgp {
  router-id 192.0.2.1
  session { asn { local 65000 } }
  group transit { session { asn { remote 65020 } } peer rome { connection { local { ip 192.0.2.1 } remote { ip 192.0.2.4 } } } }
  %s
} } }
`
	missing := func(peer string) ConfigValidationResult {
		result := validator.Validate(strings.Replace(block, "%s", peer, 1))
		kept := ConfigValidationResult{}
		for i := range result.Warnings {
			if result.Warnings[i].Missing || strings.Contains(result.Warnings[i].Message, "missing required field") {
				kept.Warnings = append(kept.Warnings, result.Warnings[i])
			}
		}
		return kept
	}
	if result := missing(""); len(result.Warnings) != 0 {
		t.Fatalf("a complete peer: %+v", result.Warnings)
	}
	result := missing("peer paris { connection { local { ip 192.0.2.1 } remote { ip 192.0.2.3 } } }")
	for _, force := range []bool{false, true} {
		text, refused := CommitRefusal(result, force, "commit now force", nil)
		if !refused || !strings.HasPrefix(text, "commit blocked: 1 error(s), 0 warning(s)") {
			t.Errorf("force %v: refused %v, %q", force, refused, text)
		}
		if strings.Contains(text, "commits over the warnings") {
			t.Errorf("force %v: %q offers force", force, text)
		}
		if !strings.Contains(text, "set network instance red bgp peer paris session asn remote <value>") {
			t.Errorf("force %v: %q has no command", force, text)
		}
	}
}
