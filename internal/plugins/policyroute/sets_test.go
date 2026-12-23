// Design: docs/architecture/policyroute/policy-routing.md -- policy routes resolve policy groups and diff ip rules
// Overview: sets.go -- parsePolicySections, verifyPolicySections

package policyroute

import (
	"strings"
	"testing"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// policyWithLeaves is a policy/route section whose one rule carries the when
// leaves supplied as raw JSON fields.
func policyWithLeaves(when string) sdk.ConfigSection {
	return sdk.ConfigSection{
		Root: configRoot,
		Data: `{"policy":{"route":{"steer":{"interface":"eth0","rule":{"bypass":{` +
			`"when":{` + when + `},"then":{"accept":{}}}}}}}}`,
	}
}

// TestPolicyVerifyRunsTheTranslation proves a refusal only translate gives
// reaches verify. The tcp-flags value is stored as written by the parser and
// read only by translate (buildPolicyMatch, firewall.ParseTCPFlags), so before
// verify ran the translation this config committed and failed at apply.
func TestPolicyVerifyRunsTheTranslation(t *testing.T) {
	section := policyWithLeaves(`"protocol":"tcp","tcp-flags":"bogus"`)
	if _, err := parsePolicySections([]sdk.ConfigSection{section}); err != nil {
		t.Fatalf("the parse already refuses the value, so this test proves nothing about translate: %v", err)
	}
	err := verifyPolicyConfig([]sdk.ConfigSection{section})
	if err == nil {
		t.Fatal("verify accepted a tcp-flags value translate cannot read")
	}
	if !strings.Contains(err.Error(), "tcp-flags") {
		t.Fatalf("verify refused with %q, want the tcp-flags leaf named", err)
	}
}

// recordingRules is a ruleInstaller that records every call replaceRules makes.
type recordingRules struct {
	addedRules, removedRules   []ipRuleSpec
	addedRoutes, removedRoutes []autoRouteSpec
}

func (r *recordingRules) applyAutoRoutes(routes []autoRouteSpec) error {
	r.addedRoutes = append(r.addedRoutes, routes...)
	return nil
}

func (r *recordingRules) applyIPRules(rules []ipRuleSpec) error {
	r.addedRules = append(r.addedRules, rules...)
	return nil
}

func (r *recordingRules) removeIPRules(rules []ipRuleSpec) error {
	r.removedRules = append(r.removedRules, rules...)
	return nil
}

func (r *recordingRules) removeAutoRoutes(routes []autoRouteSpec) error {
	r.removedRoutes = append(r.removedRoutes, routes...)
	return nil
}

// tablesUnchanged is the switchTables of a test that looks at the rules and routes alone.
func tablesUnchanged() error { return nil }

// TestReplaceRulesMovesOnlyTheDifference proves a reinstall touches only the
// rules that changed: a rule both results hold is neither removed nor added,
// so the packets it steers are steered throughout. The control is the rule
// that changed table, which must be added and its old form removed.
func TestReplaceRulesMovesOnlyTheDifference(t *testing.T) {
	kept := ipRuleSpec{Priority: 100, Mark: 0x50000, Mask: 0xFFFFFFFF, Table: 100}
	moved := ipRuleSpec{Priority: 101, Mark: 0x50001, Mask: 0xFFFFFFFF, Table: 200}
	movedTo := ipRuleSpec{Priority: 101, Mark: 0x50001, Mask: 0xFFFFFFFF, Table: 300}
	old := &translationResult{IPRules: []ipRuleSpec{kept, moved}}
	next := &translationResult{IPRules: []ipRuleSpec{kept, movedTo}}

	rec := &recordingRules{}
	if err := replaceRules(rec, old, next, tablesUnchanged); err != nil {
		t.Fatalf("replaceRules: %v", err)
	}
	if len(rec.addedRules) != 1 || rec.addedRules[0] != movedTo {
		t.Fatalf("added %+v, want only %+v", rec.addedRules, movedTo)
	}
	if len(rec.removedRules) != 1 || rec.removedRules[0] != moved {
		t.Fatalf("removed %+v, want only %+v", rec.removedRules, moved)
	}

	same := &recordingRules{}
	if err := replaceRules(same, old, old, tablesUnchanged); err != nil {
		t.Fatalf("replaceRules over identical results: %v", err)
	}
	if len(same.addedRules)+len(same.removedRules)+len(same.addedRoutes)+len(same.removedRoutes) != 0 {
		t.Fatalf("identical results touched rules or routes: %+v", same)
	}
}
