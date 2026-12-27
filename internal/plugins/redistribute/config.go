// Design: docs/guide/redistribution.md -- route redistribution
// Related: register.go -- binds these handlers to the plugin's config stages
// Related: ../../component/config/loader_redistribute.go -- ExtractRedistributeRules, the one rule parser

package redistribute

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// configRoot is the config root this plugin owns and is auto-loaded by.
const configRoot = "redistribute"

// chainAttachment is the filter attachment an import rule's chain compiles
// against, registered in register.go with the fields a redistributed route
// carries.
const chainAttachment = "redistribute import"

// rulesFromSections builds the import rules from each delivered `redistribute`
// section, the one of the top level and the one of each network instance, with
// the one parser the config component owns, so this plugin and the config
// doors refuse the same rules in the same words, then compiles each rule's
// chain against the delivered policy root. A delivery with no such section, or
// an empty one (a reload that deleted the root), answers no rules:
// redistribution then moves nothing, which is what the config says.
func rulesFromSections(sections []sdk.ConfigSection) ([]configredist.ImportRule, error) {
	var policyCfg map[string]any
	for i := range sections {
		if sections[i].Root != policy.RootName {
			continue
		}
		data, err := sectionData(&sections[i])
		if err != nil {
			return nil, err
		}
		// The section carries the root wrapped in its own path; an absent
		// or empty policy root defines no instance.
		policyCfg, _ = data[policy.RootName].(map[string]any)
	}
	var rules []configredist.ImportRule
	for i := range sections {
		section := &sections[i]
		if section.Root != configRoot && section.Root != instanceRoot {
			continue
		}
		found, err := sectionRules(section)
		if err != nil {
			return nil, err
		}
		if err := compileRuleChains(blockPath(section.NetworkInstance), found, policyCfg); err != nil {
			return nil, err
		}
		rules = append(rules, found...)
	}
	return rules, nil
}

// sectionData decodes the data of one delivered section.
func sectionData(section *sdk.ConfigSection) (map[string]any, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(section.Data), &data); err != nil {
		return nil, fmt.Errorf("redistribute: the delivered %s section is not a JSON object: %w", section.Root, err)
	}
	return data, nil
}

// sectionRules reads the rules of one `redistribute` section. A rule of the
// top-level section states the main table, and a rule of an instance section the
// table that section carries.
func sectionRules(section *sdk.ConfigSection) ([]configredist.ImportRule, error) {
	data, err := sectionData(section)
	if err != nil {
		return nil, err
	}
	// The section carries the root wrapped in its own path
	// (config.ExtractConfigSubtree), the shape TreeFromPluginMap reads.
	tree, err := config.TreeFromPluginMap(data)
	if err != nil {
		return nil, fmt.Errorf("redistribute: rebuild the delivered config: %w", err)
	}
	if section.Root == instanceRoot {
		return config.ExtractInstanceRedistributeRules(tree, section.NetworkInstance, section.Table)
	}
	return config.ExtractRedistributeRules(tree)
}

// compileRuleChains compiles the chain of every rule that names one, with the
// policy library's one compile path, so a redistribute import chain refuses
// the names a Loc-RIB import chain refuses, in the same words. block is the
// config path of the block the rules are in.
func compileRuleChains(block string, rules []configredist.ImportRule, policyCfg map[string]any) error {
	for i := range rules {
		rule := &rules[i]
		// refuse-by-default: guards configredist.ImportRule.Accept -- a rule with no final has no chain and moves every route of its source
		if rule.Final == "" {
			continue
		}
		var final policy.Final
		switch rule.Final {
		case "accept":
			final = policy.FinalAccept
		case "deny":
			final = policy.FinalReject
		default:
			return fmt.Errorf("%s: import %q under destination %q has an invalid final %q; write final accept or final deny",
				block, rule.Source, rule.Destination, rule.Final)
		}
		chain, err := policy.CompileRouteChain(chainAttachment, rule.Filters, final, policyCfg)
		if err != nil {
			return fmt.Errorf("%s: import %q under destination %q: %w", block, rule.Source, rule.Destination, err)
		}
		rule.Chain = chain
	}
	return nil
}

// tablesFromSections returns the active (tableID -> networkInstance) mapping
// carried by sections, always including the default main table.
func tablesFromSections(sections []sdk.ConfigSection) map[uint32]string {
	tables := map[uint32]string{mainTable: ""}
	for i := range sections {
		section := &sections[i]
		if section.Root != instanceRoot {
			continue
		}
		if section.Table == 0 {
			continue
		}
		if section.NetworkInstance == "" {
			continue
		}
		tables[section.Table] = canonicalInstanceName(section.NetworkInstance)
	}
	return tables
}

// ruleState carries the rules a reload verified until it applies them, and the
// evaluator an apply replaced until the transaction commits or rolls back.
// Safe for concurrent use: the SDK may run the stages on different goroutines.
type ruleState struct {
	// runtimeContext keeps this original SDK instance's report queue on
	// apply and rollback. A zero-value test state has no running reporter.
	runtimeContext context.Context
	hub            *tableConsumerHub
	mu             sync.Mutex
	activeTables   map[uint32]string
	pending        []configredist.ImportRule
	pendingTables  map[uint32]string // non-nil when verify succeeded for the current transaction
	verified       bool
	previous       *configredist.Evaluator
	prevTables     map[uint32]string // non-nil when apply replaced the running rules
}

// configure installs the startup rules. A config this plugin cannot turn into
// rules refuses the startup: a missing evaluator disables every rule in the
// file, and the operator would see nothing move with no reason given.
func (s *ruleState) configure(sections []sdk.ConfigSection) error {
	rules, err := rulesFromSections(sections)
	if err != nil {
		return err
	}
	tables := tablesFromSections(sections)
	s.mu.Lock()
	s.activeTables = tables
	hub := s.hub
	s.mu.Unlock()
	if hub != nil {
		hub.syncTables(tables)
	}
	consumerHeld.install(configredist.NewEvaluator(rules))
	return nil
}

// verify parses a reload's candidate and keeps its rules for apply. Each
// transaction starts empty, so an apply never installs rules a verify of an
// earlier, aborted transaction left behind.
func (s *ruleState) verify(sections []sdk.ConfigSection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending, s.verified = nil, false
	s.pendingTables = nil
	rules, err := rulesFromSections(sections)
	if err != nil {
		return err
	}
	s.pending, s.verified = rules, true
	s.pendingTables = tablesFromSections(sections)
	return nil
}

// apply installs the verified rules, keeps the evaluator it replaced for a
// rollback, ensures per-table factory consumers exist for newly configured
// network instances, reconciles every consumer with the new rules
// (reconcileConsumers), and retires consumers of removed instances. An apply
// with no verified candidate changes nothing: the transaction did not touch
// this plugin's root.
func (s *ruleState) apply() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// refuse-by-default: guards ruleState.verify -- no verified candidate means the transaction never delivered this root, so the running rules stand
	if !s.verified {
		return nil
	}
	prevTables := maps.Clone(s.activeTables)
	if prevTables == nil {
		prevTables = map[uint32]string{mainTable: ""}
	}
	s.previous = configredist.Global()
	s.prevTables = prevTables
	newTables := s.pendingTables
	if newTables == nil {
		newTables = map[uint32]string{mainTable: ""}
	}
	s.activeTables = newTables
	ev := configredist.NewEvaluator(s.pending)
	consumerHeld.install(ev)
	s.pending, s.verified = nil, false
	s.pendingTables = nil
	if s.hub != nil {
		s.hub.syncTables(newTables)
	}
	reconcileConsumers(s.runtimeContext, ev)
	if s.hub != nil {
		s.hub.retireRemovedTables(newTables)
	}
	return nil
}

// rollback restores the evaluator the last apply replaced, and puts every
// consumer back to what those rules decide: the routes the apply withdrew are
// sent again, and the ones it admitted are withdrawn.
func (s *ruleState) rollback() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prevTables != nil {
		restoredTables := s.prevTables
		s.activeTables = restoredTables
		consumerHeld.install(s.previous)
		if s.hub != nil {
			s.hub.syncTables(restoredTables)
		}
		reconcileConsumers(s.runtimeContext, s.previous)
		if s.hub != nil {
			s.hub.retireRemovedTables(restoredTables)
		}
	}
	s.previous = nil
	s.prevTables = nil
	s.pending = nil
	s.pendingTables = nil
	return nil
}

// reconcileConsumers makes what each consumer holds agree with ev, the rules
// just installed, without waiting for any source to announce again. A held
// route ev rejects is withdrawn now. Then every registered consumer is
// replayed (replayConsumers): each producer re-sends its current set, which ev
// judges, so a route ev newly accepts is dispatched and a route whose chain now
// sets another tag or metric is sent again with it. The withdraw runs first,
// so the replay never races a withdraw of the route it re-sends.
//
// The config stages carry no request context, so their original SDK runtime
// supplies reporting scope. The withdraw is the dispatch an accepted Remove
// makes. A nil runtime is a zero-value test state with no running reporter.
func reconcileConsumers(ctx context.Context, ev *configredist.Evaluator) {
	if ctx == nil {
		ctx = context.Background()
	}
	withdrawRejectedHeld(ctx, ev)
	replayConsumers(getEventBus(), getReplayCoordinator())
}

// committed drops the undo state once the transaction holds.
func (s *ruleState) committed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.previous = nil
	s.prevTables = nil
}
