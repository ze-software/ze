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
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// configRoot is the config root this plugin owns and is auto-loaded by.
	configRoot      = "redistribute"
	destinationLeaf = "destination"
	importLeaf      = "import"
	fromLeaf        = "from"
	filtersLeaf     = "filters"
	showErrorsCmd   = "ze show errors"
)

// chainAttachment is the filter attachment an import rule's chain compiles
// against, registered in register.go with the fields a redistributed route
// carries.
const chainAttachment = "redistribute import"

// rulesAndImportsFromSections builds both intra-instance `redistribute` rules
// and cross-instance `network ... import` rules from sections, along with the
// set of table IDs running BGP (used to defer BGP-to-BGP leaking to Option B2).
func rulesAndImportsFromSections(sections []sdk.ConfigSection) ([]configredist.ImportRule, []configredist.InstanceImportRule, map[uint32]bool, error) {
	policyCfg, instanceTables, bgpTables, err := extractSectionMetadata(sections)
	if err != nil {
		return nil, nil, nil, err
	}
	var (
		rules   []configredist.ImportRule
		imports []configredist.InstanceImportRule
	)
	for i := range sections {
		section := &sections[i]
		switch section.Root {
		case importRoot:
			found, err := extractDefaultImportSection(section, instanceTables, policyCfg)
			if err != nil {
				return nil, nil, nil, err
			}
			imports = append(imports, found...)
		case instanceImportRoot:
			found, err := extractInstanceImportSection(section, instanceTables, policyCfg)
			if err != nil {
				return nil, nil, nil, err
			}
			imports = append(imports, found...)
		case configRoot, instanceRoot:
			found, err := sectionRules(section)
			if err != nil {
				return nil, nil, nil, err
			}
			if err := compileRuleChains(blockPath(section.NetworkInstance), found, policyCfg); err != nil {
				return nil, nil, nil, err
			}
			rules = append(rules, found...)
		}
	}
	return rules, imports, bgpTables, nil
}

// verifyRedistributeConfig is the offline InProcessConfigVerifier for
// `ze config validate` and commit validation: it validates all cross-instance
// `import` sections and compiles filter chains against `policy`. Intra-instance
// `redistribute` source/destination errors are left to config.RefuseRedistributeRules.
func verifyRedistributeConfig(sections []sdk.ConfigSection) error {
	policyCfg, instanceTables, _, err := extractSectionMetadata(sections)
	if err != nil {
		return err
	}
	for i := range sections {
		section := &sections[i]
		switch section.Root {
		case importRoot:
			if _, err := extractDefaultImportSection(section, instanceTables, policyCfg); err != nil {
				return err
			}
		case instanceImportRoot:
			if _, err := extractInstanceImportSection(section, instanceTables, policyCfg); err != nil {
				return err
			}
		case configRoot, instanceRoot:
			found, err := sectionRules(section)
			if err != nil {
				// config.RefuseRedistributeRules already reports syntax/source/destination errors.
				continue
			}
			if err := compileRuleChains(blockPath(section.NetworkInstance), found, policyCfg); err != nil {
				return err
			}
		}
	}
	return nil
}

func extractSectionMetadata(sections []sdk.ConfigSection) (policyCfg map[string]any, instanceTables map[string]uint32, bgpTables map[uint32]bool, err error) {
	instanceTables = map[string]uint32{ni.DefaultName: mainTable}
	bgpTables = make(map[uint32]bool)
	for i := range sections {
		section := &sections[i]
		switch section.Root {
		case policy.RootName:
			data, err := sectionData(section)
			if err != nil {
				return nil, nil, nil, err
			}
			policyCfg, _ = data[policy.RootName].(map[string]any)
		case bgpDestination:
			data, err := sectionData(section)
			if err != nil {
				return nil, nil, nil, err
			}
			if bgpMap, ok := data[bgpDestination].(map[string]any); ok && len(bgpMap) > 0 {
				bgpTables[mainTable] = true
			}
		case ni.ConfigRoot:
			data, err := sectionData(section)
			if err != nil {
				return nil, nil, nil, err
			}
			networkMap, _ := data[ni.ConfigRoot].(map[string]any)
			for _, entry := range configvalue.ListEntries(networkMap[ni.InstanceListKey]) {
				tableVal, ok := configvalue.Int(entry.Fields[ni.TableLeaf])
				if !ok {
					continue
				}
				if tableVal <= 0 {
					continue
				}
				tableID := uint32(tableVal)
				if err := ni.ValidateTableID(entry.Key, tableID); err != nil {
					continue
				}
				instanceTables[entry.Key] = tableID
				if bgpMap, ok := entry.Fields["bgp"].(map[string]any); ok && len(bgpMap) > 0 {
					bgpTables[tableID] = true
				}
			}
		case instanceRoot, instanceImportRoot:
			if section.NetworkInstance != "" && section.Table != 0 {
				if _, exists := instanceTables[section.NetworkInstance]; !exists {
					instanceTables[section.NetworkInstance] = section.Table
				}
			}
		}
	}
	return policyCfg, instanceTables, bgpTables, nil
}

func extractDefaultImportSection(section *sdk.ConfigSection, instanceTables map[string]uint32, policyCfg map[string]any) ([]configredist.InstanceImportRule, error) {
	data, err := sectionData(section)
	if err != nil {
		return nil, err
	}
	networkMap, _ := data[ni.ConfigRoot].(map[string]any)
	if networkMap == nil {
		return nil, nil
	}
	importMap, _ := networkMap["import"].(map[string]any)
	if importMap == nil {
		return nil, nil
	}
	rules, err := configredist.ExtractInstanceImportRules(ni.DefaultName, mainTable, importMap, instanceTables)
	if err != nil {
		return nil, err
	}
	if err := compileInstanceImportChains(rules, policyCfg); err != nil {
		return nil, err
	}
	return rules, nil
}

func extractInstanceImportSection(section *sdk.ConfigSection, instanceTables map[string]uint32, policyCfg map[string]any) ([]configredist.InstanceImportRule, error) {
	data, err := sectionData(section)
	if err != nil {
		return nil, err
	}
	networkMap, _ := data[ni.ConfigRoot].(map[string]any)
	if networkMap == nil {
		return nil, nil
	}
	var all []configredist.InstanceImportRule
	for _, entry := range configvalue.ListEntries(networkMap[ni.InstanceListKey]) {
		targetInst := entry.Key
		if section.NetworkInstance != "" && targetInst != section.NetworkInstance {
			return nil, fmt.Errorf("redistribute: the section of network instance %q holds the import block of %q", section.NetworkInstance, targetInst)
		}
		targetTable := section.Table
		if targetTable == 0 {
			targetTable = instanceTables[targetInst]
		}
		if err := ni.ValidateTableID(targetInst, targetTable); err != nil {
			return nil, err
		}
		importMap, _ := entry.Fields["import"].(map[string]any)
		if importMap == nil {
			continue
		}
		rules, err := configredist.ExtractInstanceImportRules(targetInst, targetTable, importMap, instanceTables)
		if err != nil {
			return nil, err
		}
		if err := compileInstanceImportChains(rules, policyCfg); err != nil {
			return nil, err
		}
		all = append(all, rules...)
	}
	return all, nil
}

func compileInstanceImportChains(rules []configredist.InstanceImportRule, policyCfg map[string]any) error {
	for i := range rules {
		r := &rules[i]
		pathPrefix := "network import from " + configtext.QuoteCommandWord(r.SourceInstance)
		if r.TargetInstance != ni.DefaultName {
			pathPrefix = "network instance " + configtext.QuoteCommandWord(r.TargetInstance) + " import from " + configtext.QuoteCommandWord(r.SourceInstance)
		}
		if err := compileInstanceFamilyChain(pathPrefix+" ipv4", &r.IPv4, policyCfg); err != nil {
			return err
		}
		if err := compileInstanceFamilyChain(pathPrefix+" ipv6", &r.IPv6, policyCfg); err != nil {
			return err
		}
	}
	return nil
}

func compileInstanceFamilyChain(path string, fam *configredist.InstanceImportFamily, policyCfg map[string]any) error {
	if !fam.Enabled {
		return nil
	}
	if fam.Final == "" {
		return nil
	}
	var final policy.Final
	switch fam.Final {
	case "accept":
		final = policy.FinalAccept
	case "deny":
		final = policy.FinalReject
	default:
		return fmt.Errorf("%s: invalid final %q; write final accept or final deny", path, fam.Final)
	}
	chain, err := policy.CompileRouteChain(chainAttachment, fam.Filters, final, policyCfg)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	fam.Chain = chain
	return nil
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
	runtimeContext   context.Context
	hub              *tableConsumerHub
	mu               sync.Mutex
	activeTables     map[uint32]string
	activeBGPTables  map[uint32]bool
	pending          []configredist.ImportRule
	pendingImports   []configredist.InstanceImportRule
	pendingTables    map[uint32]string // non-nil when verify succeeded for the current transaction
	pendingBGPTables map[uint32]bool
	verified         bool
	previous         *configredist.Evaluator
	prevTables       map[uint32]string // non-nil when apply replaced the running rules
	prevBGPTables    map[uint32]bool
	retiredTables    map[string]map[uint32]string // txID -> retired (table -> instance) saved for rollback
}

// configure installs the startup rules. A config this plugin cannot turn into
// rules refuses the startup: a missing evaluator disables every rule in the
// file, and the operator would see nothing move with no reason given.
func (s *ruleState) configure(sections []sdk.ConfigSection) error {
	rules, imports, bgpTables, err := rulesAndImportsFromSections(sections)
	if err != nil {
		return err
	}
	tables := tablesFromSections(sections)
	s.mu.Lock()
	s.activeTables = tables
	s.activeBGPTables = maps.Clone(bgpTables)
	hub := s.hub
	s.mu.Unlock()
	if hub != nil {
		hub.syncTables(tables)
	}
	instanceLeaks.setBGPTables(bgpTables)
	consumerHeld.install(configredist.NewEvaluatorWithImports(rules, imports))
	return nil
}

// verify parses a reload's candidate and keeps its rules for apply. Each
// transaction starts empty, so an apply never installs rules a verify of an
// earlier, aborted transaction left behind.
func (s *ruleState) verify(sections []sdk.ConfigSection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending, s.verified = nil, false
	s.pendingImports = nil
	s.pendingTables, s.pendingBGPTables = nil, nil
	rules, imports, bgpTables, err := rulesAndImportsFromSections(sections)
	if err != nil {
		return err
	}
	s.pending, s.verified = rules, true
	s.pendingImports = imports
	s.pendingTables = tablesFromSections(sections)
	s.pendingBGPTables = bgpTables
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
	s.prevBGPTables = maps.Clone(s.activeBGPTables)
	newTables := s.pendingTables
	if newTables == nil {
		newTables = map[uint32]string{mainTable: ""}
	}
	newBGPTables := s.pendingBGPTables
	s.activeTables = newTables
	s.activeBGPTables = maps.Clone(newBGPTables)
	ev := configredist.NewEvaluatorWithImports(s.pending, s.pendingImports)
	instanceLeaks.setBGPTables(newBGPTables)
	consumerHeld.install(ev)
	s.pending, s.verified = nil, false
	s.pendingImports = nil
	s.pendingTables, s.pendingBGPTables = nil, nil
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
		restoredBGPTables := s.prevBGPTables
		s.activeTables = restoredTables
		s.activeBGPTables = maps.Clone(restoredBGPTables)
		instanceLeaks.setBGPTables(restoredBGPTables)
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
	s.prevBGPTables = nil
	s.pending = nil
	s.pendingImports = nil
	s.pendingTables = nil
	s.pendingBGPTables = nil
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
	instanceLeaks.reconcile(ev)
	replayConsumers(getEventBus(), getReplayCoordinator())
}

// retireForTx drops held records and unregisters consumers for non-default
// tables being deleted or table-rebound in Phase 2 pre-teardown (txID), saving
// their table-to-instance mapping in case the transaction rolls back.
func (s *ruleState) retireForTx(txID string, raw []byte) error {
	var sections []rpc.ConfigDiffSection
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &sections); err != nil {
			return fmt.Errorf("redistribute: decode section-retire payload: %w", err)
		}
	}
	tableSet := make(map[uint32]bool)
	retired := make(map[uint32]string)
	for _, sec := range sections {
		if sec.Table == 0 {
			continue
		}
		if sec.Table == mainTable {
			continue
		}
		tableSet[sec.Table] = true
		retired[sec.Table] = sec.NetworkInstance
	}
	if len(tableSet) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.retiredTables == nil {
		s.retiredTables = make(map[string]map[uint32]string)
	}
	s.retiredTables[txID] = retired
	hub := s.hub
	s.mu.Unlock()

	consumerHeld.dropTables(tableSet)
	hub.retireTables(tableSet)
	return nil
}

// rollbackRetired restores per-table consumers retired by OperationSectionRetire
// for txID when a transaction fails before committed.
func (s *ruleState) rollbackRetired(txID string) error {
	s.mu.Lock()
	retired := s.retiredTables[txID]
	delete(s.retiredTables, txID)
	hub := s.hub
	s.mu.Unlock()
	if len(retired) == 0 {
		return nil
	}
	if hub == nil {
		return fmt.Errorf("redistribute: rollback retired instances for %s: no consumer hub", txID)
	}
	hub.syncTables(retired)
	return nil
}

// committed drops the undo state once the transaction holds.
func (s *ruleState) committed() {
	s.committedTx("")
}

func (s *ruleState) committedTx(txID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if txID != "" {
		delete(s.retiredTables, txID)
	}
	s.previous = nil
	s.prevTables = nil
	s.prevBGPTables = nil
}
