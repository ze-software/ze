// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: listener.go -- checking each new connection

// Package sourceaccess applies a service's source address lists.
package sourceaccess

import (
	"net/netip"
	"sync/atomic"

	"github.com/gaissmai/bart"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Policy is an immutable intersection of independently compiled checks.
// Safe for concurrent use. A zero or nil policy refuses every source.
type Policy struct {
	checks []*checkLists
}

type checkLists struct {
	matches      bart.Table[decision]
	always       bart.Lite
	allowWritten bool
	denyWritten  bool
	hasAddress   bool
}

type decision uint8

const (
	unspecified decision = iota
	admitted
	denied
	notAllowed
)

// Members reads a service leaf-list from a delivered block. Only absence
// means unrestricted. A present empty or malformed list MUST reach Build
// as a refusal, even when LeafList could extract some valid members.
func Members(block map[string]any, leaf string) []string {
	raw, present := block[leaf]
	// refuse-by-default: guards Build -- only nil marks an absent list. A written empty list must reach validation.
	if !present {
		return nil
	}
	members := configvalue.LeafList(raw)
	switch v := raw.(type) {
	case string:
		if v == "" {
			return []string{""}
		}
	case []any:
		if len(v) != len(members) {
			return []string{""}
		}
	}
	if members == nil {
		return []string{}
	}
	return members
}

// Build compiles a service's committed configuration. Callers MUST pass nil
// for an absent list and preserve every token of a written list. The service
// supplies its own exceptions separately from the configured allow list.
func Build(path string, allow, deny []string, groups policygroup.Lookup, always ...netip.Prefix) (*Policy, error) {
	c := &checkLists{allowWritten: allow != nil, denyWritten: deny != nil}
	var tb textbuf.Buffer
	if c.allowWritten {
		r, err := policygroup.ResolveStatic(tb.Str(path).Str(" allow-from").String(), allow, groups)
		if err != nil {
			return nil, err
		}
		c.insert(&r, admitted)
		c.hasAddress = c.matches.Size() > 0
	}
	// Inserting deny last replaces exactly the equal prefixes. BART
	// keeps all more specific entries in their respective family tries.
	if c.denyWritten {
		r, err := policygroup.ResolveStatic(tb.Reset().Str(path).Str(" deny-from").String(), deny, groups)
		if err != nil {
			return nil, err
		}
		c.insert(&r, denied)
	}
	for _, prefix := range always {
		if prefix.IsValid() && prefix == prefix.Masked() {
			c.always.Insert(prefix)
			continue
		}
		return nil, opererr.New(
			tb.Reset().Str(path).Str(" has an invalid service exception").String(),
			"Service exceptions require a valid network with host bits clear.",
			"check the service's own addresses and network lengths",
		)
	}
	return &Policy{checks: []*checkLists{c}}, nil
}

func (c *checkLists) insert(r *policygroup.Resolution, result decision) {
	for _, prefix := range r.IPv4 {
		c.matches.Insert(prefix, result)
	}
	for _, prefix := range r.IPv6 {
		c.matches.Insert(prefix, result)
	}
}

// HasAllowedAddress reports whether every constituent lists at least one
// allow address, before deny rules and service exceptions are applied.
func (p *Policy) HasAllowedAddress() bool {
	if !p.defined() {
		return false
	}
	for _, c := range p.checks {
		if !c.hasAddress {
			return false
		}
	}
	return true
}

func (p *Policy) defined() bool { return p != nil && len(p.checks) > 0 }

// Compose admits only sources passing both checks, including during reload.
// A service exception in one policy never bypasses the other policy.
func Compose(a, b *Policy) *Policy {
	if !a.defined() {
		return &Policy{}
	}
	if !b.defined() {
		return &Policy{}
	}
	checks := make([]*checkLists, 0, len(a.checks)+len(b.checks))
	checks = append(checks, a.checks...)
	return &Policy{checks: append(checks, b.checks...)}
}

// Allows checks a peer without counting a refusal, for example before a commit.
func (p *Policy) Allows(src netip.Addr) bool {
	return p.lookup(src) == admitted
}

func (p *Policy) lookup(src netip.Addr) decision {
	if !p.defined() {
		return notAllowed
	}
	src = src.Unmap().WithZone("")
	for _, c := range p.checks {
		if result := c.lookup(src); result != admitted {
			return result
		}
	}
	return admitted
}

func (c *checkLists) lookup(src netip.Addr) decision {
	if !c.allowWritten && !c.denyWritten {
		return admitted
	}
	if !src.IsValid() {
		return notAllowed
	}
	if c.always.Lookup(src) {
		return admitted
	}
	if result, ok := c.matches.Lookup(src); ok {
		return result
	}
	if c.allowWritten {
		return notAllowed
	}
	return admitted
}

// Counters belong to a service and survive policy changes. The zero value
// is ready for use. Safe for concurrent use. Callers MUST NOT copy after use.
type Counters struct {
	// Report optionally publishes each refusal to the service's metrics.
	// Set it before first use. The callback MUST be safe for concurrent use.
	Report     func(reason string)
	denied     atomic.Uint64
	notAllowed atomic.Uint64
}

// Admit counts a refusal once, by the first check that refused this source.
func (c *Counters) Admit(p *Policy, src netip.Addr) bool {
	switch p.lookup(src) {
	case admitted:
		return true
	case denied:
		c.denied.Add(1)
		if c.Report != nil {
			c.Report("denied")
		}
	case notAllowed, unspecified:
		c.notAllowed.Add(1)
		if c.Report != nil {
			c.Report("not-allowed")
		}
	}
	return false
}

// Denied counts refusals due to a winning deny prefix.
func (c *Counters) Denied() uint64 { return c.denied.Load() }

// NotAllowed counts refusals due to an allow miss or unreadable source.
func (c *Counters) NotAllowed() uint64 { return c.notAllowed.Load() }
