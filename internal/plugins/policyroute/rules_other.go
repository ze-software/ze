// Design: docs/architecture/policyroute/policy-routing.md -- platform stub for non-Linux

//go:build !linux

package policyroute

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/firewall"
)

type linuxRuleManager struct{}

func (rm *linuxRuleManager) instanceAddresses(_ string) ([]netip.Addr, error) {
	return nil, errNeedsLinux
}

func (rm *linuxRuleManager) syncGuardSet(_ firewall.Set) error { return errNeedsLinux }

func (rm *linuxRuleManager) places() (map[string]linkPlace, error) { return nil, errNeedsLinux }

func newRuleManager() (*linuxRuleManager, error) { return nil, errNeedsLinux }

func (rm *linuxRuleManager) close() {}

func (rm *linuxRuleManager) held() (*translationResult, usedNumbers, error) {
	return nil, usedNumbers{}, errNeedsLinux
}

func (rm *linuxRuleManager) addressesUp(_ string) (map[netip.Addr]bool, error) {
	return nil, errNeedsLinux
}

func (rm *linuxRuleManager) policyTableHeld() (bool, error) { return false, errNeedsLinux }

func (rm *linuxRuleManager) deletePolicyTable() error { return errNeedsLinux }

func (rm *linuxRuleManager) applyAutoRoutes(_ []autoRouteSpec) error { return errNeedsLinux }

func (rm *linuxRuleManager) applyIPRules(_ []ipRuleSpec) error { return errNeedsLinux }

func (rm *linuxRuleManager) removeIPRules(_ []ipRuleSpec) error { return errNeedsLinux }

func (rm *linuxRuleManager) removeAutoRoutes(_ []autoRouteSpec) error { return errNeedsLinux }
