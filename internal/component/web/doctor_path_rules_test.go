// Design: docs/architecture/pki/tls-listeners.md -- the web certificate finding of a chain a path rule refuses

package web

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestWebTLSDoctorGivesTheFixOfAPathRule(t *testing.T) {
	// VALIDATES: when a rule for certification paths refuses the chain of the named
	// certificate, the finding carries the fix of that rule.
	// PREVENTS: the finding telling the operator to define a certificate that is defined, or
	// giving two fixes.
	chain := certpathtest.NewChain(t, "web.example.net", certpathtest.KeyUsageNoBit)
	encode := base64.StdEncoding.EncodeToString
	root, certificate := zeconfig.NewTree(), zeconfig.NewTree()
	root.Set("certificate", encode(chain.Root.Raw))
	certificate.Set("certificate", encode(chain.Leaf.Raw))
	certificate.SetSlice("intermediate", []string{encode(chain.Intermediate.Raw)})
	tree := zeconfig.NewTree()
	store := tree.GetOrCreateContainer("pki")
	store.AddListEntry("ca", "root", root)
	store.AddListEntry("certificate", "lan", certificate)
	tree.GetOrCreateContainer("environment").GetOrCreateContainer("web").Set("certificate", "lan")

	// The entry has no private key and expires soon, so other findings stand beside this one.
	diags := webTLSDiagnostic(tree, time.Now())
	for i := range diags {
		if !strings.Contains(diags[i].Message, "does not set keyCertSign") {
			continue
		}
		if !strings.Contains(diags[i].Message, webReferenceEffect) {
			t.Errorf("the finding does not say what ze does with the name: %q", diags[i].Message)
		}
		if want := "reissue that CA certificate with keyCertSign in its key usage"; diags[i].Fix != want {
			t.Errorf("the fix is %q, want %q", diags[i].Fix, want)
		}
		return
	}
	t.Fatalf("no finding names the key usage of the intermediate CA: %+v", diags)
}
