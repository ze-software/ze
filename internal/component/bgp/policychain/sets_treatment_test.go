// Design: docs/architecture/bgp/README.md -- Policy Filter Chain, "The BGP route view"
// Related: sets_treatment.go -- treatmentsSettable, applyExternalTreatment

package policychain

import (
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// An owned treatment and two attachments: one that lets a filter set it, as bgp
// export does, and one that lets a filter set no treatment, as bgp import does.
const (
	testTreatmentOwner        = "treatment-owner"
	testAttachmentOwnedExport = "test owned treatment export"
	testAttachmentOwnedImport = "test owned treatment import"
)

var testTreatmentOwned = policyview.MustRegisterTreatment(
	policy.MustRegisterField("chain-test-owned-treatment", policy.RouteView{}), testTreatmentOwner)

func init() {
	reads := []policy.Field{policyview.FieldRSClient}
	policy.MustRegisterAttachment("bgp", testAttachmentOwnedExport, reads,
		[]policy.Field{testTreatmentOwned.Field(), policyview.FieldPreserveOpaqueAttributes})
	policy.MustRegisterAttachment("bgp", testAttachmentOwnedImport, reads, nil)
}

// TestTreatmentSetRefusedFromNonOwner proves that the chain accepts an owned
// treatment only from a filter of its owner, and still accepts an open one from
// any plugin. Method: two plugins answer the same sets at an attachment that lets
// a filter set both treatments, and the test reads the run's outcome and mask.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-10.
// PREVENTS: a third-party export filter forcing NO_EXPORT past a neighbor's
// send-community setting.
func TestTreatmentSetRefusedFromNonOwner(t *testing.T) {
	owned := testTreatmentOwned.Field().String()
	open := policyview.FieldPreserveOpaqueAttributes.String()
	reads := []string{policyview.FieldRSClient.String()}
	setting := func(field string) fakeFilter {
		return fakeFilter{
			decl:   ExternalDeclaration{Reads: reads, Sets: []string{field}, OnError: rpc.OnErrorReject},
			answer: modify(set(field, rpc.FilterSetActionSet, "true")),
		}
	}
	caller := &fakeCaller{filters: map[string]fakeFilter{
		testTreatmentOwner + ":owned": setting(owned),
		"probe:owned":                 setting(owned),
		"probe:open":                  setting(open),
	}}

	for _, tc := range []struct {
		name, attachment, plugin, filter string
		want                             uint8 // 0 is a failed reject
	}{
		{"owner", testAttachmentOwnedExport, testTreatmentOwner, "owned", testTreatmentOwned.Bit()},
		{"not the owner", testAttachmentOwnedExport, "probe", "owned", 0},
		{"open treatment", testAttachmentOwnedExport, "probe", "open", policyview.TreatmentPreserveOpaqueAttributes.Bit()},
		{"owner where no filter may set one", testAttachmentOwnedImport, testTreatmentOwner, "owned", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := compileMembers(t, tc.attachment, []Member{{Name: tc.filter, Plugin: tc.plugin}})
			outcome, treatments := runTreatmentRoute(t, chain, caller)
			if treatments != tc.want {
				t.Fatalf("treatments = %08b, want %08b", treatments, tc.want)
			}
			if tc.want != 0 {
				if outcome.Action != OutcomeAccept {
					t.Fatalf("outcome = %+v, want accept", outcome)
				}
				return
			}
			if outcome.Action != OutcomeReject || !outcome.Failed {
				t.Fatalf("outcome = %+v, want a failed reject", outcome)
			}
		})
	}
}

// TestTreatmentRefusalNamesOwnerAndFix proves what the operator reads when a
// plugin sets a treatment another plugin owns, and that the owner's own filter,
// refused by the attachment, is not told to be the owner.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-10, the refusal.
func TestTreatmentRefusalNamesOwnerAndFix(t *testing.T) {
	field := testTreatmentOwned.Field().String()
	decl := &ExternalDeclaration{Sets: []string{field}}
	reply := set(field, rpc.FilterSetActionSet, "true")
	for _, tc := range []struct{ plugin, want string }{
		{"probe", "sets " + field + ", which only a filter of " + testTreatmentOwner +
			" may set at this attachment; remove " + field + " from the filter's declared sets"},
		{testTreatmentOwner, "sets " + field + ", which a filter at this attachment may not set"},
	} {
		sets := new(Sets)
		err := applyExternalTreatment(sets, decl, &externalMember{plugin: tc.plugin}, testTreatmentOwned, &reply)
		if err == nil {
			t.Fatalf("%s: the set was accepted", tc.plugin)
		}
		if err.Error() != tc.want {
			t.Errorf("%s: refusal = %q, want %q", tc.plugin, err, tc.want)
		}
		if sets.Treatments() != 0 {
			t.Errorf("%s: a refused set left treatments %08b", tc.plugin, sets.Treatments())
		}
	}
}
