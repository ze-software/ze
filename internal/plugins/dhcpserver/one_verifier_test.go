// Design: docs/architecture/config/transaction-protocol.md -- one verifier per plugin

package dhcpserver

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestOneVerifierPerPlugin proves that a validate and the reload's config
// verify give one verdict, so they cannot disagree. A validate runs the
// registry's InProcessConfigVerifier and the plugin's tree validator, and
// each refusal belongs to one of the two. Method: run both, and the plugin's
// sdk.ConfigTx Verify, over the same candidates; all accept, or exactly one
// of the two refuses and the reload refuses with the same text.
func TestOneVerifierPerPlugin(t *testing.T) {
	reg := registry.Lookup("dhcpserver")
	if reg == nil {
		t.Fatal("dhcpserver is not registered")
	}
	if reg.InProcessConfigVerifier == nil {
		t.Fatal("dhcpserver registers no InProcessConfigVerifier")
	}
	tx, _, _ := newTestDHCPConfigTx(t)

	for _, tc := range refusalCases() {
		t.Run(tc.name, func(t *testing.T) {
			tree, sections := deliveredSections(t, dhcpServerFile(tc.file))
			var answers []error
			if err := reg.InProcessConfigVerifier(sections); err != nil {
				answers = append(answers, err)
			}
			if err := validateDHCPServerTree(tree); err != nil {
				answers = append(answers, err)
			}
			checkOneVerdict(t, answers, tx.Verify(sections), len(tc.want) != 0)
		})
	}

	// A section that does not decode has no tree, so the static verifier
	// alone answers it.
	t.Run("malformed", func(t *testing.T) {
		sections := []sdk.ConfigSection{{Root: configRootService, Data: `{`}}
		var answers []error
		if err := reg.InProcessConfigVerifier(sections); err != nil {
			answers = append(answers, err)
		}
		checkOneVerdict(t, answers, tx.Verify(sections), true)
	})
}

// checkOneVerdict fails unless a validate, whose refusals are answers, and the
// reload agree: none refuses, or one answer refuses with the reload's text.
func checkOneVerdict(t *testing.T, answers []error, reload error, refused bool) {
	t.Helper()
	if (reload != nil) != refused {
		t.Fatalf("reload verify answered %v, want refused=%v", reload, refused)
	}
	if !refused {
		if len(answers) != 0 {
			t.Fatalf("validate refused %v, reload accepted", answers)
		}
		return
	}
	if len(answers) != 1 {
		t.Fatalf("validate answered %v, want exactly one refusal", answers)
	}
	if answers[0].Error() != reload.Error() {
		t.Fatalf("verdicts differ: validate %q, reload %q", answers[0], reload)
	}
}
