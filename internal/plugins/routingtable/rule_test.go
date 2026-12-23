// Design: docs/architecture/policyroute/policy-routing.md -- standalone routing rule validation, data-plane predicate, reconciler, and show command

package routingtable

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	rt "github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func tableAndRuleSections(tableJSON, ruleJSON string) []sdk.ConfigSection {
	body := make(map[string]json.RawMessage, 2)
	if tableJSON != "" {
		body[rt.TableListKey] = json.RawMessage(tableJSON)
	}
	if ruleJSON != "" {
		body[rt.RuleListKey] = json.RawMessage(ruleJSON)
	}
	payload, err := json.Marshal(map[string]any{rt.ConfigRoot: body})
	if err != nil {
		panic("BUG: marshal test routing section: " + err.Error())
	}
	return []sdk.ConfigSection{{Root: rt.ConfigRoot, Data: string(payload)}}
}

// VALIDATES: AC-4, AC-5, and AC-6 of spec-tproxy-intercept-2 -- valid IPv4 and
// IPv6 `routing { rule ... }` entries (including shared priority across
// distinct families, optional mark-mask defaulting to 0xffffffff, optional
// input-interface), refusals for reserved priority 30000, out-of-range
// priorities 0 and 32766, duplicate (family, priority), unknown or deleted
// target routing table, zero mark, zero mark-mask, policyroute reserved mark
// overlap 0x50000..0x5FFFF, invalid family, and invalid input-interface; plus
// DataPlaneFeature predicate isolation on VPP and `show routing rule`
// kebab-case JSON shape and `| limit` filtering.
// PREVENTS: silent acceptance of colliding kernel priorities or policyroute
// fwmarks, orphaned rules surviving table deletion, VPP refusing
// table-only configs, or non-kebab-case / null JSON answers.
func TestRoutingRuleValidationAndCollisions(t *testing.T) {
	t.Run("valid IPv4 and IPv6 rules with shared priority across families", func(t *testing.T) {
		tables := map[string]uint32{"tproxy": 100}
		ruleJSON := `{
			"routing": {
				"rule": {
					"tproxy-v6": {
						"priority": "1100",
						"family": "ipv6",
						"mark": "0x1",
						"table": "tproxy"
					},
					"tproxy-v4": {
						"priority": "1100",
						"family": "ipv4",
						"mark": "0x20001",
						"mark-mask": "0x20001",
						"input-interface": "eth0",
						"table": "tproxy"
					},
					"decimal-rule": {
						"priority": "1200",
						"family": "ipv4",
						"mark": "42",
						"table": "tproxy"
					}
				}
			}
		}`
		rules, err := parseRoutingRules(ruleJSON, tables)
		if err != nil {
			t.Fatalf("parseRoutingRules() error = %v", err)
		}
		if len(rules) != 3 {
			t.Fatalf("got %d rules, want 3", len(rules))
		}
		// Sorted by (family, priority, name): ipv4 prio 1100, ipv4 prio 1200, ipv6 prio 1100.
		if rules[0].Name != "tproxy-v4" || rules[0].Family != RuleFamilyIPv4 || rules[0].Priority != 1100 {
			t.Errorf("rules[0] = %+v, want tproxy-v4 ipv4 prio 1100", rules[0])
		}
		if rules[0].Mark != 0x20001 || rules[0].MarkMask != 0x20001 || rules[0].InputInterface != "eth0" || rules[0].TableID != 100 {
			t.Errorf("rules[0] fields = %+v", rules[0])
		}
		if rules[1].Name != "decimal-rule" || rules[1].Mark != 42 || rules[1].MarkMask != math.MaxUint32 {
			t.Errorf("rules[1] = %+v, want decimal-rule mark 42 default mask 0xffffffff", rules[1])
		}
		if rules[2].Name != "tproxy-v6" || rules[2].Family != RuleFamilyIPv6 || rules[2].Priority != 1100 || rules[2].MarkMask != math.MaxUint32 {
			t.Errorf("rules[2] = %+v, want tproxy-v6 ipv6 prio 1100 default mask 0xffffffff", rules[2])
		}
	})

	t.Run("refusals return opererr with clear diagnostic", func(t *testing.T) {
		tables := map[string]uint32{"tproxy": 100}
		cases := []struct {
			name        string
			ruleJSON    string
			wantContain string
		}{
			{
				name:        "reserved IPsec priority 30000",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"30000","family":"ipv4","mark":"0x1","table":"tproxy"}}}}`,
				wantContain: "30000",
			},
			{
				name:        "priority 0 below minimum",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"0","family":"ipv4","mark":"0x1","table":"tproxy"}}}}`,
				wantContain: "below minimum",
			},
			{
				name:        "priority 32766 above maximum",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"32766","family":"ipv4","mark":"0x1","table":"tproxy"}}}}`,
				wantContain: "32765",
			},
			{
				name: "duplicate priority in same family",
				ruleJSON: `{"routing":{"rule":{
					"a":{"priority":"1100","family":"ipv4","mark":"0x1","table":"tproxy"},
					"b":{"priority":"1100","family":"ipv4","mark":"0x2","table":"tproxy"}
				}}}`,
				wantContain: "duplicate priority 1100",
			},
			{
				name:        "unknown target table",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","table":"missing"}}}}`,
				wantContain: `"missing"`,
			},
			{
				name:        "built-in default table refused",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","table":"default"}}}}`,
				wantContain: "default",
			},
			{
				name:        "mark zero refused",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x0","table":"tproxy"}}}}`,
				wantContain: "non-zero",
			},
			{
				name:        "explicit mark-mask zero refused",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","mark-mask":"0","table":"tproxy"}}}}`,
				wantContain: "mark-mask must be non-zero",
			},
			{
				name:        "disjoint mark and mark-mask refused",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","mark-mask":"0x2","table":"tproxy"}}}}`,
				wantContain: "no overlapping bits",
			},
			{
				name:        "policyroute reserved mark lower bound 0x50000",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x50000","table":"tproxy"}}}}`,
				wantContain: "0x50000-0x5ffff",
			},
			{
				name:        "policyroute reserved mark interior 0x50001",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x50001","table":"tproxy"}}}}`,
				wantContain: "0x50000-0x5ffff",
			},
			{
				name:        "policyroute reserved mark upper bound 0x5FFFF",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x5ffff","table":"tproxy"}}}}`,
				wantContain: "0x50000-0x5ffff",
			},
			{
				name:        "invalid family",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"inet","mark":"0x1","table":"tproxy"}}}}`,
				wantContain: "invalid family",
			},
			{
				name:        "input-interface exceeds 15 chars",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","input-interface":"sixteencharacter","table":"tproxy"}}}}`,
				wantContain: "15 characters",
			},
			{
				name:        "input-interface contains slash",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","input-interface":"eth0/1","table":"tproxy"}}}}`,
				wantContain: "invalid input-interface",
			},
			{
				name:        "input-interface contains whitespace",
				ruleJSON:    `{"routing":{"rule":{"bad":{"priority":"1100","family":"ipv4","mark":"0x1","input-interface":"eth 0","table":"tproxy"}}}}`,
				wantContain: "invalid input-interface",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := parseRoutingRules(tc.ruleJSON, tables)
				if err == nil {
					t.Fatalf("parseRoutingRules() succeeded, want error containing %q", tc.wantContain)
				}
				if _, ok := errors.AsType[*opererr.Error](err); !ok {
					t.Errorf("error type = %T, want *opererr.Error: %v", err, err)
				}
				if !strings.Contains(err.Error(), tc.wantContain) {
					t.Errorf("error = %q, want substring %q", err.Error(), tc.wantContain)
				}
			})
		}
	})

	t.Run("deleting routing table referenced by routing rule is refused", func(t *testing.T) {
		t.Cleanup(func() { SetRegistry(nil) })

		// 1. Candidate routing section with table missing while rule references it.
		sections := tableAndRuleSections(
			`{}`,
			`{"tproxy-v4":{"priority":"1100","family":"ipv4","mark":"0x1","table":"tproxy"}}`,
		)
		if err := verifyRoutingTableConfig(sections); err == nil {
			t.Fatal("verifyRoutingTableConfig accepted rule referencing deleted table")
		}

		// 2. Live reload through ConfigTx with single routing section.
		rec := &routingRuleReconciler{
			addRule:    func(iprule.Mark) error { return nil },
			removeRule: func(iprule.Mark) error { return nil },
		}
		state := newRoutingTableState(rec)
		tx := newRoutingTableConfigTxWithState(state)
		boot := tableAndRuleSections(
			`{"tproxy":{"id":"100"}}`,
			`{"tproxy-v4":{"priority":"1100","family":"ipv4","mark":"0x1","table":"tproxy"}}`,
		)
		if err := tx.Configure(boot); err != nil {
			t.Fatalf("Configure() error = %v", err)
		}

		// Reload deleting table while rule stays present is refused.
		if err := tx.Verify(tableAndRuleSections("", `{"tproxy-v4":{"priority":"1100","family":"ipv4","mark":"0x1","table":"tproxy"}}`)); err == nil {
			t.Fatal("live reload Verify accepted deleting routing table referenced by routing rule")
		}

		// Reload editing rule while keeping table updates active rule.
		ruleEdit := tableAndRuleSections(
			`{"tproxy":{"id":"100"}}`,
			`{"tproxy-v4":{"priority":"1110","family":"ipv4","mark":"0x2","table":"tproxy"}}`,
		)
		if err := tx.Verify(ruleEdit); err != nil {
			t.Fatalf("live reload editing routing rule failed: %v", err)
		}
		if err := tx.Apply(); err != nil {
			t.Fatalf("live reload Apply failed: %v", err)
		}
		active := rec.activeRules()
		if len(active) != 1 || active[0].Priority != 1110 || active[0].Mark != 0x2 || active[0].TableID != 100 {
			t.Fatalf("active rules after rule reload = %+v", active)
		}

		// Reload changing table id updates active rule's TableID automatically.
		tableIDEdit := tableAndRuleSections(
			`{"tproxy":{"id":"200"}}`,
			`{"tproxy-v4":{"priority":"1110","family":"ipv4","mark":"0x2","table":"tproxy"}}`,
		)
		if err := tx.Verify(tableIDEdit); err != nil {
			t.Fatalf("live reload changing table id Verify failed: %v", err)
		}
		if err := tx.Apply(); err != nil {
			t.Fatalf("live reload changing table id Apply failed: %v", err)
		}
		active = rec.activeRules()
		if len(active) != 1 || active[0].TableID != 200 {
			t.Fatalf("active rules after table-id reload = %+v, want TableID=200", active)
		}
	})

	t.Run("DataPlaneFeature predicate allows table-only on VPP and refuses routing rule", func(t *testing.T) {
		reg := registry.Lookup(pluginName)
		if reg == nil {
			t.Fatal("routing-table plugin not registered")
		}
		if !slices.Equal(reg.ConfigRoots, []string{rt.ConfigRoot}) {
			t.Fatalf("ConfigRoots = %v, want [%s]", reg.ConfigRoots, rt.ConfigRoot)
		}
		if len(reg.DataPlaneFeatures) != 1 {
			t.Fatalf("DataPlaneFeatures len = %d, want 1", len(reg.DataPlaneFeatures))
		}
		feat := reg.DataPlaneFeatures[0]
		if feat.ConfigPath != routingRuleConfigPath {
			t.Errorf("ConfigPath = %q, want %q", feat.ConfigPath, routingRuleConfigPath)
		}
		if !slices.Equal(feat.Planes, []string{"kernel"}) {
			t.Errorf("Planes = %v, want [kernel]", feat.Planes)
		}
		if feat.InUseKind != registry.DataPlaneInUsePredicate {
			t.Errorf("InUseKind = %v, want DataPlaneInUsePredicate", feat.InUseKind)
		}
		if !slices.Equal(feat.DisablePaths, []string{rt.RuleConfigPath}) {
			t.Errorf("DisablePaths = %v, want [%s]", feat.DisablePaths, rt.RuleConfigPath)
		}
		if feat.InUse == nil {
			t.Fatal("DataPlaneFeature.InUse is nil")
		}

		rtOnly := map[string]any{
			"routing": map[string]any{
				"table": map[string]any{
					"tproxy": map[string]any{"id": "100"},
				},
			},
		}
		if use := feat.InUse(rtOnly); use.InUse {
			t.Errorf("InUse(table-only) = true, want false")
		}

		emptyRuleMap := map[string]any{
			"routing": map[string]any{
				"rule": map[string]any{},
			},
		}
		if use := feat.InUse(emptyRuleMap); use.InUse {
			t.Errorf("InUse(empty routing rule) = true, want false")
		}

		withRule := map[string]any{
			"routing": map[string]any{
				"table": map[string]any{
					"tproxy": map[string]any{"id": "100"},
				},
				"rule": map[string]any{
					"tproxy-v4": map[string]any{
						"priority": "1100",
						"family":   "ipv4",
						"mark":     "0x1",
						"table":    "tproxy",
					},
				},
			},
		}
		if use := feat.InUse(withRule); !use.InUse {
			t.Errorf("InUse(with routing rule) = false, want true")
		}
	})

	t.Run("reconciler adds new rules first, deletes stale second, and rolls back on add failure", func(t *testing.T) {
		var ops []string
		failOnPrio := 1200
		rec := &routingRuleReconciler{
			addRule: func(m iprule.Mark) error {
				ops = append(ops, "add:"+formatHexUint32(m.Mark))
				if m.Priority == failOnPrio {
					return errors.New("simulated EPERM")
				}
				return nil
			},
			removeRule: func(m iprule.Mark) error {
				ops = append(ops, "del:"+formatHexUint32(m.Mark))
				return nil
			},
		}

		initial := []routingRule{
			{Name: "r1", Priority: 1100, Family: RuleFamilyIPv4, Mark: 0x1, MarkMask: 0x1, Table: "t1", TableID: 100},
		}
		if err := rec.reconcile(initial); err != nil {
			t.Fatalf("initial reconcile: %v", err)
		}

		// Replace r1 with r2 + r3 where r3 fails: r2 must be rolled back and r1 must NOT be deleted.
		ops = nil
		failing := []routingRule{
			{Name: "r2", Priority: 1150, Family: RuleFamilyIPv4, Mark: 0x2, MarkMask: 0x2, Table: "t1", TableID: 100},
			{Name: "r3", Priority: 1200, Family: RuleFamilyIPv4, Mark: 0x3, MarkMask: 0x3, Table: "t1", TableID: 100},
		}
		if err := rec.reconcile(failing); err == nil {
			t.Fatal("reconcile succeeded on simulated add error, want failure")
		}
		wantOps := []string{"add:0x2", "add:0x3", "del:0x2"}
		if !slices.Equal(ops, wantOps) {
			t.Fatalf("rollback ops = %v, want %v", ops, wantOps)
		}
		if active := rec.activeRules(); len(active) != 1 || active[0].Name != "r1" {
			t.Fatalf("active rules after failed reconcile = %+v, want [r1]", active)
		}

		// Now allow prio 1200: add happens before delete of r1.
		ops = nil
		failOnPrio = -1
		if err := rec.reconcile(failing); err != nil {
			t.Fatalf("second reconcile: %v", err)
		}
		wantSuccessOps := []string{"add:0x2", "add:0x3", "del:0x1"}
		if !slices.Equal(ops, wantSuccessOps) {
			t.Fatalf("reconcile ops = %v, want %v", ops, wantSuccessOps)
		}
		if findings := rec.doctorDeleteFindings(); len(findings) != 0 {
			t.Fatalf("doctorDeleteFindings after clean reconcile = %+v, want empty", findings)
		}

		// A delete failure retains leaked marks in pendingDeletes, surfaces
		// through doctorDeleteFindings with code + fix, retries deletion on
		// subsequent reconciles, and clears doctorDeleteFindings ONLY once all
		// leaked marks are deleted cleanly.
		var retried []string
		rec.removeRule = func(m iprule.Mark) error {
			retried = append(retried, formatHexUint32(m.Mark))
			return errors.New("simulated EPERM delete")
		}
		if err := rec.reconcile(nil); err != nil {
			t.Fatalf("reconcile with delete warning returned error = %v", err)
		}
		wantFirstAttempt := []string{"0x2", "0x3"}
		if !slices.Equal(retried, wantFirstAttempt) {
			t.Fatalf("first delete attempt marks = %v, want %v", retried, wantFirstAttempt)
		}
		findings := rec.doctorDeleteFindings()
		if len(findings) != 1 || findings[0].Code != codeRoutingRuleDeleteFailed || findings[0].Fix == "" {
			t.Fatalf("doctorDeleteFindings after delete failure = %+v, want 1 finding with code %q and non-empty Fix", findings, codeRoutingRuleDeleteFailed)
		}

		// Reconcile 2: 0x2 deletes cleanly, 0x3 still fails -> BOTH leaked
		// marks must be retried, 0x3 stays in pendingDeletes, and
		// doctorDeleteFindings must remain non-empty.
		retried = nil
		rec.removeRule = func(m iprule.Mark) error {
			retried = append(retried, formatHexUint32(m.Mark))
			if m.Mark == 0x3 {
				return errors.New("simulated EPERM still failing")
			}
			return nil
		}
		if err := rec.reconcile(nil); err != nil {
			t.Fatalf("partial retry reconcile: %v", err)
		}
		if !slices.Equal(retried, wantFirstAttempt) {
			t.Fatalf("reconcile 2 retried marks = %v, want %v", retried, wantFirstAttempt)
		}
		if findings := rec.doctorDeleteFindings(); len(findings) != 1 || findings[0].Code != codeRoutingRuleDeleteFailed {
			t.Fatalf("doctorDeleteFindings with 0x3 still pending = %+v, want 1 finding", findings)
		}

		// Reconcile 3: 0x3 now succeeds -> ONLY 0x3 is retried, and
		// doctorDeleteFindings clears.
		retried = nil
		rec.removeRule = func(m iprule.Mark) error {
			retried = append(retried, formatHexUint32(m.Mark))
			return nil
		}
		if err := rec.reconcile(nil); err != nil {
			t.Fatalf("clean reconcile: %v", err)
		}
		wantFinalRetry := []string{"0x3"}
		if !slices.Equal(retried, wantFinalRetry) {
			t.Fatalf("reconcile 3 retried marks = %v, want %v", retried, wantFinalRetry)
		}
		if findings := rec.doctorDeleteFindings(); len(findings) != 0 {
			t.Fatalf("doctorDeleteFindings after clean reconcile = %+v, want cleared", findings)
		}

		// Shutdown deletes BOTH owned and pendingDeletes marks, keeping any
		// failed shutdown deletion in pendingDeletes.
		if err := rec.reconcile(initial); err != nil {
			t.Fatalf("re-add initial: %v", err)
		}
		rec.removeRule = func(iprule.Mark) error { return errors.New("simulated leak") }
		if err := rec.reconcile(failing[:1]); err != nil {
			t.Fatalf("replace with leak: %v", err)
		}
		// Now owned has 0x2 and pendingDeletes has 0x1.
		var shutdownDeleted []string
		rec.removeRule = func(m iprule.Mark) error {
			shutdownDeleted = append(shutdownDeleted, formatHexUint32(m.Mark))
			if m.Mark == 0x1 {
				return errors.New("simulated shutdown EPERM")
			}
			return nil
		}
		rec.shutdown()
		wantShutdown := []string{"0x2", "0x1"}
		if !slices.Equal(shutdownDeleted, wantShutdown) {
			t.Fatalf("shutdown deleted marks = %v, want %v", shutdownDeleted, wantShutdown)
		}
		if len(rec.pendingDeletes) != 1 || rec.pendingDeletes[0].Mark != 0x1 {
			t.Fatalf("pendingDeletes after failed shutdown delete = %+v, want [mark=0x1]", rec.pendingDeletes)
		}
		if findings := rec.doctorDeleteFindings(); len(findings) != 1 {
			t.Fatalf("doctorDeleteFindings after failed shutdown delete = %+v, want 1 finding", findings)
		}
	})

	t.Run("show routing rule returns kebab-case rows, hex marks, empty array, and honors limit filters", func(t *testing.T) {
		rec := &routingRuleReconciler{
			addRule:    func(iprule.Mark) error { return nil },
			removeRule: func(iprule.Mark) error { return nil },
		}

		// Empty state returns [] (never null).
		status, data, err := handleCommand(newRoutingTableState(rec), cmdShowRoutingRule, nil)
		if err != nil || status != rpc.StatusDone {
			t.Fatalf("empty handleCommand = (%q, %v), want done/nil", status, err)
		}
		rawEmpty, err := json.Marshal(data)
		if err != nil {
			t.Fatalf("marshal empty: %v", err)
		}
		if string(rawEmpty) != "[]" {
			t.Fatalf("empty show routing rule JSON = %s, want []", rawEmpty)
		}

		rules := []routingRule{
			{Name: "tproxy-v4", Priority: 1100, Family: RuleFamilyIPv4, Mark: 0x1, MarkMask: 0x1, InputInterface: "eth0", Table: "tproxy", TableID: 100},
			{Name: "alt-v4", Priority: 1200, Family: RuleFamilyIPv4, Mark: 0x2, MarkMask: math.MaxUint32, Table: "alt", TableID: 200},
			{Name: "tproxy-v6", Priority: 1100, Family: RuleFamilyIPv6, Mark: 0x1, MarkMask: math.MaxUint32, Table: "tproxy", TableID: 100},
		}
		if err := rec.reconcile(rules); err != nil {
			t.Fatalf("reconcile: %v", err)
		}

		status, data, err = handleCommand(newRoutingTableState(rec), cmdShowRoutingRule, nil)
		if err != nil || status != rpc.StatusDone {
			t.Fatalf("handleCommand = (%q, %v)", status, err)
		}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatalf("marshal rows: %v", err)
		}
		var decoded []map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal rows: %v", err)
		}
		if len(decoded) != 3 {
			t.Fatalf("decoded rows = %d, want 3", len(decoded))
		}
		wantKeys := []string{"family", "input-interface", "mark", "mark-mask", "name", "priority", "table", "table-id"}
		for i, row := range decoded {
			gotKeys := make([]string, 0, len(row))
			for k := range row {
				gotKeys = append(gotKeys, k)
			}
			slices.Sort(gotKeys)
			if !slices.Equal(gotKeys, wantKeys) {
				t.Errorf("row[%d] keys = %v, want %v", i, gotKeys, wantKeys)
			}
		}
		if decoded[0]["name"] != "tproxy-v4" || decoded[0]["mark"] != "0x1" || decoded[0]["mark-mask"] != "0x1" || decoded[0]["input-interface"] != "eth0" {
			t.Errorf("row[0] = %+v", decoded[0])
		}
		if decoded[1]["mark-mask"] != "0xffffffff" {
			t.Errorf("row[1] mark-mask = %v, want 0xffffffff", decoded[1]["mark-mask"])
		}

		// Filter by | limit family ipv6.
		_, famData, err := handleCommand(newRoutingTableState(rec), cmdShowRoutingRule, []sdk.PipeOperation{{Name: "limit", Args: []string{"family", "ipv6"}}})
		if err != nil {
			t.Fatalf("limit family ipv6 error = %v", err)
		}
		famRows, ok := famData.([]showRoutingRuleRow)
		if !ok {
			t.Fatalf("limit family ipv6 payload type = %T, want []showRoutingRuleRow", famData)
		}
		if len(famRows) != 1 || famRows[0].Name != "tproxy-v6" {
			t.Errorf("limit family ipv6 rows = %+v, want [tproxy-v6]", famRows)
		}

		// Filter by | limit table tproxy.
		_, tblData, err := handleCommand(newRoutingTableState(rec), cmdShowRoutingRule, []sdk.PipeOperation{{Name: "limit", Args: []string{"table", "tproxy"}}})
		if err != nil {
			t.Fatalf("limit table tproxy error = %v", err)
		}
		tblRows, ok := tblData.([]showRoutingRuleRow)
		if !ok {
			t.Fatalf("limit table tproxy payload type = %T, want []showRoutingRuleRow", tblData)
		}
		if len(tblRows) != 2 || tblRows[0].Name != "tproxy-v4" || tblRows[1].Name != "tproxy-v6" {
			t.Errorf("limit table tproxy rows = %+v", tblRows)
		}

		// Filter by | limit name alt-v4.
		_, nameData, err := handleCommand(newRoutingTableState(rec), cmdShowRoutingRule, []sdk.PipeOperation{{Name: "limit", Args: []string{"name", "alt-v4"}}})
		if err != nil {
			t.Fatalf("limit name alt-v4 error = %v", err)
		}
		nameRows, ok := nameData.([]showRoutingRuleRow)
		if !ok {
			t.Fatalf("limit name alt-v4 payload type = %T, want []showRoutingRuleRow", nameData)
		}
		if len(nameRows) != 1 || nameRows[0].Name != "alt-v4" {
			t.Errorf("limit name alt-v4 rows = %+v", nameRows)
		}
	})
}

// showRuleState is the state `show routing rule` reads: two IPv4 rules that
// select table tproxy, and a configured table spare that no rule selects.
func showRuleState(t *testing.T) *routingTableState {
	t.Helper()
	state := newRoutingTableState(&routingRuleReconciler{
		addRule:    func(iprule.Mark) error { return nil },
		removeRule: func(iprule.Mark) error { return nil },
	})
	if err := state.reconciler.reconcile([]routingRule{
		{Name: "web", Priority: 1100, Family: RuleFamilyIPv4, Mark: 0x1, MarkMask: 0x1, Table: "tproxy", TableID: 100},
		{Name: "dns", Priority: 1200, Family: RuleFamilyIPv4, Mark: 0x2, MarkMask: 0x2, Table: "tproxy", TableID: 100},
	}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	state.setTables(map[string]uint32{"tproxy": 100, "spare": 200})
	return state
}

// limitOps builds one `| limit <key> <value>` operation per pair.
func limitOps(pairs ...[2]string) []sdk.PipeOperation {
	ops := make([]sdk.PipeOperation, 0, len(pairs))
	for _, pair := range pairs {
		ops = append(ops, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{pair[0], pair[1]}})
	}
	return ops
}

// VALIDATES: the owner rule of the name kind: `show routing rule | limit name`
// and `| limit table` refuse a name the plugin does not hold, with the name
// typed, the names held, and the command that lists them.
// PREVENTS: a mistyped rule or table answered with an empty list.
func TestShowRoutingRuleRefusesUnknownName(t *testing.T) {
	empty := newRoutingTableState(newRoutingRuleReconciler())
	for _, tc := range []struct {
		name              string
		state             *routingTableState
		pipe              []sdk.PipeOperation
		problem, why, fix string
	}{
		{
			name: "unknown rule", state: showRuleState(t), pipe: limitOps([2]string{limitKeyName, "wbe"}),
			problem: `show routing rule: no routing rule is named "wbe"`,
			why:     "the active routing rules are dns, web",
			fix:     "show routing rule",
		},
		{
			name: "unknown table", state: showRuleState(t), pipe: limitOps([2]string{limitKeyTable, "tporxy"}),
			problem: `show routing rule: no routing table is named "tporxy"`,
			why:     "the configured routing tables are spare, tproxy",
			fix:     "show config running | get routing",
		},
		{
			name: "held rule and unknown table", state: showRuleState(t),
			pipe:    limitOps([2]string{limitKeyName, "web"}, [2]string{limitKeyTable, "tporxy"}),
			problem: `show routing rule: no routing table is named "tporxy"`,
			why:     "the configured routing tables are spare, tproxy",
			fix:     "show config running | get routing",
		},
		{
			name: "no rule active", state: empty, pipe: limitOps([2]string{limitKeyName, "web"}),
			problem: `show routing rule: no routing rule is named "web"`,
			why:     "no routing rule is active",
			fix:     "show routing rule",
		},
		{
			name: "no table configured", state: empty, pipe: limitOps([2]string{limitKeyTable, "tproxy"}),
			problem: `show routing rule: no routing table is named "tproxy"`,
			why:     "no routing table is configured",
			fix:     "show config running",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, data, err := handleCommand(tc.state, cmdShowRoutingRule, tc.pipe)
			if status != rpc.StatusError || data != nil {
				t.Fatalf("handleCommand = (%q, %v), want an error with no data", status, data)
			}
			refusal, isOperator := errors.AsType[*opererr.Error](err)
			if !isOperator {
				t.Fatalf("error = %v, want an operator error", err)
			}
			if refusal.Problem() != tc.problem {
				t.Errorf("problem = %q, want %q", refusal.Problem(), tc.problem)
			}
			if refusal.Why() != tc.why {
				t.Errorf("why = %q, want %q", refusal.Why(), tc.why)
			}
			if refusal.Fix() != tc.fix {
				t.Errorf("fix = %q, want %q", refusal.Fix(), tc.fix)
			}
		})
	}
}

// VALIDATES: a filter that names what the plugin holds and matches no rule
// answers an empty list: a family with no rule, a configured table no rule
// selects, and a held rule of the other family.
// PREVENTS: the refusal of an unknown name reaching a true empty answer.
func TestShowRoutingRuleHeldNameWithNoMatchIsEmpty(t *testing.T) {
	for _, tc := range []struct {
		name string
		pipe []sdk.PipeOperation
	}{
		{name: "family with no rule", pipe: limitOps([2]string{limitKeyFamily, "ipv6"})},
		{name: "table no rule selects", pipe: limitOps([2]string{limitKeyTable, "spare"})},
		{name: "held rule of the other family", pipe: limitOps([2]string{limitKeyName, "web"}, [2]string{limitKeyFamily, "ipv6"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, data, err := handleCommand(showRuleState(t), cmdShowRoutingRule, tc.pipe)
			if err != nil {
				t.Fatalf("handleCommand error = %v, want none", err)
			}
			if status != rpc.StatusDone {
				t.Fatalf("status = %q, want %q", status, rpc.StatusDone)
			}
			rows, ok := data.([]showRoutingRuleRow)
			if !ok {
				t.Fatalf("payload type = %T, want []showRoutingRuleRow", data)
			}
			if rows == nil || len(rows) != 0 {
				t.Errorf("rows = %#v, want an empty list", rows)
			}
		})
	}
}

// VALIDATES: a refusal lists at most heldNamesListed names and counts the rest.
// PREVENTS: a router with many routing tables answering one unbounded line.
func TestShowRoutingRuleRefusalBoundsTheNames(t *testing.T) {
	names := make([]string, 0, heldNamesListed+1)
	for i := range heldNamesListed {
		names = append(names, "t"+string(rune('a'+i)))
	}
	var atBound textbuf.Buffer
	writeHeldNames(&atBound, names)
	want := strings.Join(names, ", ")
	if got := atBound.String(); got != want {
		t.Errorf("names at the bound = %q, want %q", got, want)
	}
	var pastBound textbuf.Buffer
	writeHeldNames(&pastBound, append(names, "tz"))
	if got := pastBound.String(); got != want+" and 1 more" {
		t.Errorf("names past the bound = %q, want %q", got, want+" and 1 more")
	}
}
