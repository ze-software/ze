// Design: docs/architecture/pki/tls-listeners.md -- the looking-glass certificate finding of a chain a path rule refuses

package lg

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestLGTLSDoctorGivesTheFixOfAPathRule(t *testing.T) {
	// VALIDATES: when a rule for certification paths refuses the chain of the named
	// certificate, the finding carries the fix of that rule.
	// PREVENTS: the finding telling the operator to define a certificate that is defined, or
	// giving two fixes.
	chain := certpathtest.NewChain(t, "lg.example.net", certpathtest.KeyUsageNoBit)
	encode := base64.StdEncoding.EncodeToString
	root, certificate := zeconfig.NewTree(), zeconfig.NewTree()
	root.Set("certificate", encode(chain.Root.Raw))
	certificate.Set("certificate", encode(chain.Leaf.Raw))
	certificate.SetSlice("intermediate", []string{encode(chain.Intermediate.Raw)})
	tree := lgDoctorTree(t, "true", "path-rule", time.Now().Add(365*24*time.Hour))
	store := tree.GetOrCreateContainer("pki")
	store.AddListEntry("ca", "root", root)
	store.AddListEntry("certificate", "path-rule", certificate)

	// The entry has no private key and expires soon, so other findings stand beside this one.
	diags := lgTLSDiagnostic(tree, time.Now())
	for i := range diags {
		if !strings.Contains(diags[i].Message, "does not set keyCertSign") {
			continue
		}
		if !strings.Contains(diags[i].Message, lgReferenceEffect) {
			t.Errorf("the finding does not say what ze does with the name: %q", diags[i].Message)
		}
		if want := "reissue that CA certificate with keyCertSign in its key usage"; diags[i].Fix != want {
			t.Errorf("the fix is %q, want %q", diags[i].Fix, want)
		}
		return
	}
	t.Fatalf("no finding names the key usage of the intermediate CA: %+v", diags)
}
