// Design: docs/architecture/policyroute/policy-routing.md -- policy routing reload conformance
// Related: register.go -- plugin registration and staged policy apply
// Related: installer.go -- policyState and policyKernel abstraction

package policyroute

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      reloadConformanceTrees,
		NewHarness: newReloadConformanceHarness,
	}); err != nil {
		panic("BUG: policy-routes: reload conformance registration failed: " + err.Error())
	}
}

func reloadConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"policy": map[string]any{
			"route": map[string]any{
				"wan": map[string]any{
					"interface": []any{"eth0"},
					"rule": map[string]any{
						"r1": map[string]any{
							"order": "10",
							"when": map[string]any{
								"protocol": "tcp",
							},
							"then": map[string]any{
								"table":  "100",
								"accept": map[string]any{},
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"policy": map[string]any{
			"route": map[string]any{
				"wan": map[string]any{
					"interface": []any{"eth1"},
					"rule": map[string]any{
						"r1": map[string]any{
							"order": "10",
							"when": map[string]any{
								"protocol": "udp",
							},
							"then": map[string]any{
								"table":  "200",
								"accept": map[string]any{},
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

// conformancePolicyKernel is an in-memory policyKernel for Darwin and Linux
// conformance testing without touching netlink or nftables.
type conformancePolicyKernel struct {
	mu     sync.Mutex
	rules  []ipRuleSpec
	routes []autoRouteSpec
	table  *firewall.Table
}

func newConformancePolicyKernel() *conformancePolicyKernel {
	return &conformancePolicyKernel{}
}

func (k *conformancePolicyKernel) load(tables []firewall.Table) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(tables) == 0 {
		k.table = nil
		return
	}
	t := tables[0]
	t.Chains = slices.Clone(t.Chains)
	t.Sets = slices.Clone(t.Sets)
	k.table = &t
}

func (k *conformancePolicyKernel) applyAutoRoutes(routes []autoRouteSpec) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, route := range routes {
		k.routes = slices.DeleteFunc(k.routes, func(r autoRouteSpec) bool { return r.Table == route.Table })
		k.routes = append(k.routes, route)
	}
	return nil
}

func (k *conformancePolicyKernel) applyIPRules(rules []ipRuleSpec) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, rule := range rules {
		if slices.Contains(k.rules, rule) {
			return errors.New("file exists")
		}
		k.rules = append(k.rules, rule)
	}
	return nil
}

func (k *conformancePolicyKernel) removeIPRules(rules []ipRuleSpec) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, rule := range rules {
		k.rules = slices.DeleteFunc(k.rules, func(r ipRuleSpec) bool { return r == rule })
	}
	return nil
}

func (k *conformancePolicyKernel) removeAutoRoutes(routes []autoRouteSpec) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, route := range routes {
		k.routes = slices.DeleteFunc(k.routes, func(r autoRouteSpec) bool { return r == route })
	}
	return nil
}

func (k *conformancePolicyKernel) held() (*translationResult, usedNumbers, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	used := usedNumbers{marks: map[uint32]bool{}, tables: map[uint32]bool{}}
	for _, rule := range k.rules {
		used.marks[rule.Mark] = true
		used.tables[rule.Table] = true
	}
	for _, route := range k.routes {
		used.tables[route.Table] = true
	}
	return &translationResult{IPRules: slices.Clone(k.rules), AutoRoutes: slices.Clone(k.routes)}, used, nil
}

func (k *conformancePolicyKernel) addressesUp(string) (map[netip.Addr]bool, error) {
	return map[netip.Addr]bool{}, nil
}

func (k *conformancePolicyKernel) policyTableHeld() (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.table != nil, nil
}

func (k *conformancePolicyKernel) deletePolicyTable() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.table = nil
	return nil
}

func (k *conformancePolicyKernel) places() (map[string]linkPlace, error) {
	return map[string]linkPlace{}, nil
}

func (k *conformancePolicyKernel) instanceAddresses(string) ([]netip.Addr, error) {
	return nil, nil
}

func (k *conformancePolicyKernel) syncGuardSet(firewall.Set) error { return nil }

func (k *conformancePolicyKernel) close() {}

type observedTermTarget struct {
	Term      string   `json:"term"`
	Iface     string   `json:"interface,omitempty"`
	Protocols []string `json:"protocols,omitempty"`
	Lead      string   `json:"lead"`
}

type reloadConformanceObserved struct {
	TableName string               `json:"table-name"`
	RuleCount int                  `json:"rule-count"`
	Terms     []observedTermTarget `json:"terms"`
	Policies  any                  `json:"policies"`
}

type reloadConformanceHarness struct {
	mu       sync.Mutex
	pending  pendingPolicies
	kernel   *conformancePolicyKernel
	state    *policyState
	prevTree map[string]any
}

func newReloadConformanceHarness() (registry.ReloadConformanceHarness, error) {
	fk := newConformancePolicyKernel()
	st := &policyState{
		openKernel: func() (policyKernel, error) { return fk, nil },
		register: func(tables []firewall.Table) error {
			fk.load(tables)
			return nil
		},
		reconcile: func() error { return nil },
		resolve:   func(name string) (string, error) { return name, nil },
	}
	return &reloadConformanceHarness{
		kernel: fk,
		state:  st,
	}, nil
}

func (h *reloadConformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{configRoot, configRootPolicy, configRootInterface, ni.ConfigRoot}, nil)
	if err != nil {
		return err
	}
	if err := verifyPolicyConfig(sections); err != nil {
		return err
	}
	policies, err := verifyPolicySections(sections)
	if err != nil {
		return err
	}
	cfg, err := configWith(policies, sections)
	if err != nil {
		return err
	}

	h.mu.Lock()
	h.pending.stage(policies)
	h.mu.Unlock()

	h.state.beginReload()
	old := h.state.snapshot()
	j, err := applyStagedPolicies(&h.pending, &h.mu,
		func(staged []PolicyRoute) error {
			cfg.policies = staged
			return h.state.apply(cfg)
		},
		func() error { return h.state.undo(old) },
	)
	if err != nil {
		h.state.endReload()
		return err
	}
	if j == nil {
		h.state.endReload()
		return errors.New("policy-routes conformance: missing apply journal")
	}
	h.state.endReload()
	h.prevTree = tree
	return nil
}

func (h *reloadConformanceHarness) Observe(_ context.Context) (any, error) {
	h.kernel.mu.Lock()
	table := h.kernel.table
	rules := slices.Clone(h.kernel.rules)
	routes := slices.Clone(h.kernel.routes)
	h.kernel.mu.Unlock()

	var tableName string
	var terms []observedTermTarget
	if table != nil {
		tableName = table.Name
		for _, chain := range table.Chains {
			if chain.Name == arrivalChain {
				continue
			}
			for _, term := range chain.Terms {
				if term.Name == arrivalChain {
					continue
				}
				lead := "ordinary"
				for _, act := range term.Actions {
					if markAct, ok := act.(firewall.SetMark); ok {
						lead = kernelLeadForMark(rules, routes, markAct.Value)
					}
				}
				var iface string
				var protos []string
				for _, m := range term.Matches {
					switch v := m.(type) {
					case firewall.MatchInputInterface:
						iface = v.Name
						if v.Wildcard {
							iface += "*"
						}
					case firewall.MatchProtocol:
						protos = append(protos, v.Protocol)
					default:
						// Only interface and protocol matches are summarized here.
					}
				}
				slices.Sort(protos)
				terms = append(terms, observedTermTarget{
					Term:      term.Name,
					Iface:     iface,
					Protocols: protos,
					Lead:      lead,
				})
			}
		}
	}
	slices.SortFunc(terms, func(a, b observedTermTarget) int {
		return cmp.Compare(a.Term, b.Term)
	})

	return reloadConformanceObserved{
		TableName: tableName,
		RuleCount: len(rules),
		Terms:     terms,
		Policies:  formatPolicies(h.state.installedPolicies()),
	}, nil
}

func kernelLeadForMark(rules []ipRuleSpec, routes []autoRouteSpec, mark uint32) string {
	for _, r := range rules {
		if r.Mark != mark {
			continue
		}
		if r.IsV6 {
			continue
		}
		if r.Table < autoTableBase {
			var tb textbuf.Buffer
			return tb.Str("table ").Uint32(r.Table).String()
		}
		if r.Table > autoTableMax {
			var tb textbuf.Buffer
			return tb.Str("table ").Uint32(r.Table).String()
		}
		for _, route := range routes {
			if route.Table == r.Table {
				return route.NextHop.String()
			}
		}
	}
	return "ordinary"
}

func (h *reloadConformanceHarness) Close() error {
	h.state.stop(true, true)
	return nil
}
