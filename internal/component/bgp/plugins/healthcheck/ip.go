// Design: docs/architecture/bgp/healthcheck-plugin.md -- IP management via iface
// Overview: healthcheck.go -- plugin lifecycle and probe management
package healthcheck

import (
	"maps"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	ipActionAdd    = "add"
	ipActionRemove = "remove"
)

// ipManager defines the interface for IP address management on network interfaces.
// Production uses iface.AddAddress/RemoveAddress; tests inject a mock.
type ipManager interface {
	AddAddress(ifaceName, cidr string) error
	RemoveAddress(ifaceName, cidr string) error
}

// realIPManager wraps the iface package standalone functions.
type realIPManager struct{}

func (realIPManager) AddAddress(ifaceName, cidr string) error {
	return iface.AddAddress(ifaceName, cidr)
}

func (realIPManager) RemoveAddress(ifaceName, cidr string) error {
	return iface.RemoveAddress(ifaceName, cidr)
}

// ipFailure records the last add or remove error for one service CIDR.
type ipFailure struct {
	action string
	reason string
}

// ipTracker manages VIPs for a single probe.
// Safe for concurrent use by the probe goroutine and the doctor check callback.
type ipTracker struct {
	mu          sync.Mutex
	mgr         ipManager
	ifaceName   string
	ips         []string             // CIDRs configured for this probe
	added       map[string]bool      // CIDRs this tracker has added
	wantPresent bool                 // true when configured IPs should be on ifaceName
	failures    map[string]ipFailure // CIDR -> last failed add/remove error
}

func newIPTracker(mgr ipManager, ifaceName string, ips []string) *ipTracker {
	return &ipTracker{
		mgr:       mgr,
		ifaceName: ifaceName,
		ips:       slices.Clone(ips),
		added:     make(map[string]bool),
		failures:  make(map[string]ipFailure),
	}
}

// addAll adds all configured IPs to the interface.
func (t *ipTracker) addAll() {
	t.mu.Lock()
	t.wantPresent = true
	ips := slices.Clone(t.ips)
	t.mu.Unlock()

	for _, cidr := range ips {
		t.mu.Lock()
		alreadyAdded := t.added[cidr]
		if alreadyAdded {
			delete(t.failures, cidr)
		}
		t.mu.Unlock()
		if alreadyAdded {
			continue
		}
		if err := t.mgr.AddAddress(t.ifaceName, cidr); err != nil {
			t.mu.Lock()
			t.failures[cidr] = ipFailure{action: ipActionAdd, reason: err.Error()}
			t.mu.Unlock()
			logger().Warn("ip add failed",
				"code", codeDoctorBGPHealthcheckIPUnapplied,
				"iface", t.ifaceName,
				"cidr", cidr,
				"error", err)
			continue
		}
		t.mu.Lock()
		t.added[cidr] = true
		delete(t.failures, cidr)
		t.mu.Unlock()
	}
}

// removeAll removes all IPs that this tracker added.
func (t *ipTracker) removeAll() {
	t.mu.Lock()
	t.wantPresent = false
	for cidr, f := range t.failures {
		if f.action == ipActionAdd {
			delete(t.failures, cidr)
		}
	}
	toRemove := slices.Sorted(maps.Keys(t.added))
	t.mu.Unlock()

	for _, cidr := range toRemove {
		if err := t.mgr.RemoveAddress(t.ifaceName, cidr); err != nil {
			t.mu.Lock()
			t.failures[cidr] = ipFailure{action: ipActionRemove, reason: err.Error()}
			t.mu.Unlock()
			logger().Warn("ip remove failed",
				"code", codeDoctorBGPHealthcheckIPUnapplied,
				"iface", t.ifaceName,
				"cidr", cidr,
				"error", err)
			continue
		}
		t.mu.Lock()
		delete(t.added, cidr)
		delete(t.failures, cidr)
		t.mu.Unlock()
	}
}

// unappliedFindings compares ipTracker.added against configured IPs and returns
// doctor warnings for any service IP that should be present but was not added,
// or should have been removed but remains added. The message carries the refusal,
// so the fix shows the addresses and state of the interface itself.
func (t *ipTracker) unappliedFindings(probeName string) []rpc.DoctorCheckDiagnostic {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	var fixBuf textbuf.Buffer
	fix := fixBuf.Str("ze show interface | limit name ").Str(t.ifaceName).Str(" | extensive").String()
	var findings []rpc.DoctorCheckDiagnostic
	if t.wantPresent {
		configured := slices.Clone(t.ips)
		slices.Sort(configured)
		for _, cidr := range configured {
			if t.added[cidr] {
				continue
			}
			var tb textbuf.Buffer
			tb.Str(probeMsgPrefix).Str(probeName).
				Str(" service IP ").Str(cidr).
				Str(" was not added to interface ").Str(t.ifaceName)
			if f, ok := t.failures[cidr]; ok && f.reason != "" {
				tb.Str(" (").Str(f.reason).Byte(')')
			}
			tb.Str("; interface addressing is out of sync with probe state.")
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeDoctorBGPHealthcheckIPUnapplied,
				Severity: string(diagnostic.SeverityWarning),
				Message:  tb.String(),
				Fix:      fix,
			})
		}
		return findings
	}

	remaining := slices.Sorted(maps.Keys(t.added))
	for _, cidr := range remaining {
		if !t.added[cidr] {
			continue
		}
		var tb textbuf.Buffer
		tb.Str(probeMsgPrefix).Str(probeName).
			Str(" service IP ").Str(cidr).
			Str(" was not removed from interface ").Str(t.ifaceName)
		if f, ok := t.failures[cidr]; ok && f.reason != "" {
			tb.Str(" (").Str(f.reason).Byte(')')
		}
		tb.Str("; interface addressing is out of sync with probe state.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPHealthcheckIPUnapplied,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fix,
		})
	}
	return findings
}
