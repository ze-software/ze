// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "Rules that no IPsec of this ze uses"
// Related: kernel_rules_linux.go -- the one platform with such rules

//go:build !linux

package dataplane

import (
	"fmt"
	"runtime"
	"time"
)

// RulesSign is the sign that an engine uses the rules. Nobody has one here.
type RulesSign struct{}

// Close gives back nothing.
func (*RulesSign) Close() {}

// AwaitRulesSign answers nil: no backend of this platform has rules that outlive it.
func AwaitRulesSign(_ string, _ time.Duration) *RulesSign { return nil }

// RemoveKernelRules refuses: only the Linux kernel holds rules of Ze's IPsec.
func RemoveKernelRules(_ func()) (RemovedRules, error) {
	return RemovedRules{}, fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}
