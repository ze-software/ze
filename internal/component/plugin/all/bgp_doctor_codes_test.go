//go:build ze_bgp && ze_bmp

// Design: docs/architecture/doctor-and-health-checks.md -- BGP plugin doctor diagnostic code registration check.

package all

import (
	"slices"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestBGPPluginCodesRegistered verifies that every doctor code named across
// AC-4..AC-67 of spec-doctor-coverage-7-bgp-plugins is registered in the
// diagnostic registry with non-empty Title, Description, and Examples, and that
// every transient code is registered with diagnostic.RegisterEventCode.
//
// VALIDATES: AC-2. `ze show diagnostic <code>` explains every BGP plugin doctor
// code, and `doctor-recent-events` recognizes every transient code.
// PREVENTS: a doctor check or log line emitting a code the operator cannot look
// up or that report-issue refuses as an unregistered event code.
func TestBGPPluginCodesRegistered(t *testing.T) {
	diagnostic.RegisterBuiltinCodes()

	expectedCodes := []string{
		// RIB and Adj-RIB-In (AC-4..AC-13, AC-17, AC-18, AC-19).
		"doctor-bgp-family-unstorable",
		"doctor-bgp-nlri-unsplittable",
		"doctor-bgp-adj-rib-in-nlri-key-failed",
		"doctor-bgp-received-update-dropped",
		"doctor-bgp-adj-rib-in-stopped",
		"doctor-bgp-validation-timeout",
		"doctor-bgp-rib-gate-unannounced",
		"doctor-bgp-best-change-untracked",
		"doctor-bgp-rib-event-not-emitted",
		"doctor-bgp-selected-output",
		"doctor-bgp-next-hop-self-excluded",
		"doctor-bgp-inject-no-session",
		"doctor-bgp-next-hop-metrics",
		"doctor-bgp-peer-up-replay-incomplete",
		"doctor-bgp-session-ready-failed",
		"doctor-bgp-forward-refused",
		"doctor-bgp-aggregate-suppressed",

		// Route server and route reflector (AC-14..AC-17, AC-20..AC-24).
		"doctor-bgp-replay-unclaimed",
		"doctor-bgp-rs-replay-store-absent",
		"doctor-bgp-route-server-not-attached",
		"doctor-bgp-rr-grant-missing",
		"doctor-bgp-rr-replay",
		"doctor-bgp-rs-lifecycle",
		"doctor-bgp-validation-relay-failed",
		"doctor-bgp-rs-flowspec-out-of-order",
		"doctor-bgp-rs-forward-discarded",
		"doctor-bgp-rs-source-paused",
		"doctor-bgp-withdrawal-untracked",

		// BMP (AC-25..AC-33 and pre-existing BMP codes).
		"doctor-bmp-receiver-not-listening",
		"doctor-bmp-receiver-full",
		"doctor-bmp-malformed-message",
		"doctor-bmp-collector-down",
		"doctor-bmp-unreachable",
		"doctor-bmp-collector-slow",
		"doctor-bmp-snapshot-aborted",
		"doctor-bmp-loc-rib-no-identity",
		"doctor-bmp-loc-rib-inert",
		"doctor-bmp-peer-not-reported",
		"doctor-bmp-rib-sync-failed",
		"doctor-bmp-receiver-session-error",
		"doctor-bmp-sender-delivery-failed",

		// Announce, commit, EPE, BGP-LS export, filter-family, IRR, modify, community (AC-34..AC-45).
		"doctor-bgp-irr-as-set-invalid",
		"doctor-bgp-timed-withdraw-refused",
		"doctor-bgp-irr-no-refresh",
		"doctor-bgp-commit-open",
		"doctor-plugin-external-unsupported",
		"doctor-bgp-epe-replay-failed",
		"doctor-bgp-ls-export-stale",
		"doctor-bgp-filter-family-no-instance",
		"doctor-bgp-irr-list-missing",
		"doctor-bgp-irr-readmit-full",
		"doctor-bgp-irr-members-full",
		"doctor-bgp-irr-stored-copy-unreadable",
		"doctor-bgp-irr-stored-copy-behind",
		"doctor-bgp-irr-interest-unsaved",
		"doctor-bgp-irr-invalid-peer",
		"doctor-bgp-irr-readmit-confirm-failed",
		"doctor-bgp-modify-med-ignored",
		"doctor-bgp-blackhole-withheld",

		// Graceful Restart (AC-46..AC-50).
		"doctor-bgp-gr-retention-not-sent",
		"doctor-bgp-gr-rib-command-failed",
		"doctor-bgp-gr-capability",
		"doctor-bgp-llgr-egress-unloaded",
		"doctor-bgp-gr-capability-decode",
		"doctor-bgp-gr-forwarding-state-always",

		// Healthcheck and watchdog (AC-51..AC-57).
		"doctor-bgp-healthcheck-down",
		"doctor-bgp-healthcheck-hook-failed",
		"doctor-bgp-healthcheck-watchdog-failed",
		"doctor-bgp-healthcheck-group-unused",
		"doctor-bgp-healthcheck-ip-unapplied",
		"doctor-bgp-watchdog-refused",
		"doctor-bgp-watchdog-route-dropped",

		// Role (AC-58..AC-60, AC-66, and B25).
		"doctor-bgp-peer-no-role",
		"doctor-bgp-role-routes-dropped",
		"doctor-bgp-role-mismatch",
		"doctor-bgp-role-config-unapplied",

		// RPKI (AC-61..AC-65, AC-67).
		"doctor-rpki-table-full",
		"doctor-rpki-peer-config-unapplied",
		"doctor-rpki-aspa-as-trans",
		"doctor-rpki-cache-down",
		"doctor-rpki-unreachable",
		"doctor-rpki-cache-error-report",
		"doctor-rpki-verdict-undelivered",
	}

	for _, code := range expectedCodes {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Errorf("%s: ze show diagnostic has no entry", code)
			continue
		}
		if meta.Title == "" {
			t.Errorf("%s: missing Title", code)
		}
		if meta.Description == "" {
			t.Errorf("%s: missing Description", code)
		}
		if len(meta.Examples) == 0 {
			t.Errorf("%s: missing Examples", code)
		}
		for _, related := range meta.RelatedCodes {
			if diagnostic.Lookup(related) == nil {
				t.Errorf("%s: related code %s has no entry", code, related)
			}
		}
	}

	expectedEventCodes := []string{
		// RIB and Adj-RIB-In transient codes.
		"doctor-bgp-nlri-unsplittable",
		"doctor-bgp-adj-rib-in-nlri-key-failed",
		"doctor-bgp-rib-event-not-emitted",
		"doctor-bgp-selected-output",
		"doctor-bgp-inject-no-session",
		"doctor-bgp-next-hop-metrics",
		"doctor-bgp-peer-up-replay-incomplete",
		"doctor-bgp-session-ready-failed",
		"doctor-bgp-forward-refused",
		"doctor-bgp-aggregate-suppressed",

		// Route server and route reflector transient codes.
		"doctor-bgp-rr-replay",
		"doctor-bgp-rs-lifecycle",
		"doctor-bgp-validation-relay-failed",
		"doctor-bgp-rs-flowspec-out-of-order",
		"doctor-bgp-rs-forward-discarded",
		"doctor-bgp-withdrawal-untracked",

		// BMP transient codes.
		"doctor-bmp-malformed-message",
		"doctor-bmp-collector-slow",
		"doctor-bmp-loc-rib-inert",
		"doctor-bmp-peer-not-reported",
		"doctor-bmp-rib-sync-failed",
		"doctor-bmp-receiver-session-error",
		"doctor-bmp-sender-delivery-failed",

		// Announce, EPE, filter-family, IRR transient codes.
		"doctor-bgp-timed-withdraw-refused",
		"doctor-bgp-epe-replay-failed",
		"doctor-bgp-filter-family-no-instance",
		"doctor-bgp-irr-invalid-peer",
		"doctor-bgp-irr-readmit-confirm-failed",

		// Graceful Restart transient codes.
		"doctor-bgp-gr-retention-not-sent",
		"doctor-bgp-gr-rib-command-failed",
		"doctor-bgp-gr-capability-decode",

		// Healthcheck and watchdog transient codes.
		"doctor-bgp-healthcheck-hook-failed",
		"doctor-bgp-healthcheck-watchdog-failed",
		"doctor-bgp-watchdog-refused",

		// RPKI transient codes.
		"doctor-rpki-cache-error-report",
		"doctor-rpki-verdict-undelivered",
	}

	registeredEvents := diagnostic.EventCodes()
	for _, code := range expectedEventCodes {
		if !slices.Contains(registeredEvents, code) {
			t.Errorf("%s: not registered via diagnostic.RegisterEventCode", code)
		}
	}
}
