package policyroute

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	policyrouteyang "github.com/ze-software/ze/internal/plugins/policyroute/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// configRoot is the list policy routing owns under the shared policy root. A
// nested root auto-loads policy routing only when `policy route` is
// configured, never for a policy block holding only filter lists, and its
// section still arrives as {"policy": {"route": ...}} (ExtractConfigSubtree).
const (
	configRoot       = "policy/route"
	configRootPolicy = "policy"
	configKeyRoute   = "route"
	configKeyRule    = "rule"
	depNetlink       = "netlink"
)

// pluginName is the registered name of the plugin. The same name owns its
// firewall tables, names its SDK connection, and is the component its kernel
// capabilities and doctor check report under.
const pluginName = "policy-routes"

func init() {
	config.MustRegisterMisplacedBlock([]string{configRootPolicy, configKeyRoute, configKeyRule}, "from", "when")
	if err := tx.RegisterOperationDecomposer(configRoot, decomposePolicyOperations, operationFurtherRoots...); err != nil {
		panic("BUG: policy-routes: operation decomposer registration failed: " + err.Error())
	}

	reg := registry.Registration{
		Name:        pluginName,
		Description: "Policy-based routing: nftables packet marking and ip rule table selection",
		Features:    "yang",
		YANG:        policyrouteyang.ZePolicyrouteConf,
		ConfigRoots: []string{configRoot},
		// Read policy so policy group definitions arrive beside policy/route.
		// Read interface for the addresses a next hop can wait for, and network for the
		// members of the network instances.
		ConfigReads:  []string{configRootPolicy, configRootInterface, networkinstance.ConfigRoot},
		Dependencies: []string{"firewall"},
		// No StartAfter on interface: the policies would go in after the interfaces are up, and not
		// at all when the interface plugin fails to start. A policy on an interface that has
		// another device gets it from the first look (OnAllPluginsReady below).
		// The table goes into the daemon's firewall table registry
		// (firewall.RegisterTables, firewall.Reconcile), and a stop reads the
		// daemon's flush-on-shutdown option beside it. A process of its own
		// would program the kernel from a registry of its own, which the daemon
		// neither reconciles nor flushes.
		RunsInProcessOnly: true,
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath: "policy route",
			Why:        "policy routing programs Linux kernel ip rule entries and nftables marks",
			Planes:     []string{"kernel"},
			InUseKind:  registry.DataPlaneInUseConfigRoot,
		}},
		InProcessConfigVerifier: verifyPolicyConfig,
		RunEngine:               runPolicyRoutePlugin,
		BootEffect:              func(string, []byte) { policyRouting.removeLeftAtStart() },
		ConfigureEventBus:       func(bus ze.EventBus) { eventBus.Store(&bus) },
		Commands:                commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: policy-routes: registration failed: " + err.Error())
	}
	slogutil.RegisterSubsystem("policy.routes", "Policy-based routing rules and table cleanup")
}

// eventBus is the bus the daemon hands over before the plugin runs.
var eventBus atomic.Pointer[ze.EventBus]

func verifyPolicyConfig(sections []sdk.ConfigSection) error {
	_, err := verifyPolicySections(sections)
	return err
}

// hasPolicySection reports whether a delivery carries the policy/route root.
func hasPolicySection(sections []sdk.ConfigSection) bool {
	for _, section := range sections {
		if section.Root == configRoot {
			return true
		}
	}
	return false
}

// errApplyWithoutVerify rejects a config-apply that arrives without the
// config-verify that stages its candidate. Returning nil accepted the
// transaction while silently keeping the PREVIOUS policies, so the daemon
// would report a successful reload over config it never installed.
var errApplyWithoutVerify = errors.New("policy-routes config apply: no verified policies staged (config-apply arrived without config-verify); refusing to report success over the previous policies")

// pendingPolicies is what OnConfigVerify stages for OnConfigApply.
//
// staged and policies answer two different questions, and one slice cannot
// answer both. staged says a verify ran for this transaction. policies says
// what that verify found, and an empty set is a real answer: the operator
// deleted the `policy` block, or the last `policy route` under it, and the
// nftables tables and the ip rules this plugin installed have to come out of
// the kernel.
//
// Folding them made nil mean both "nothing staged" and "there are no policies
// left", and the apply read the second as the first and removed nothing
// (plan/journal/component-rebuilt-during-reload.md;
// ai/rules/principles.md -- a value that is silently wrong must not be
// reachable). parsePolicyConfig returns (nil, nil) both for the empty body a
// reload delivers for a removed root and for a `policy` block with no `route`
// child, so both reached that branch.
//
// NOT safe for concurrent use on its own: the caller holds the plugin's mutex
// across stage and take, as the handlers below do.
type pendingPolicies struct {
	policies []PolicyRoute
	staged   bool
}

// stage records the candidate a config-verify accepted. An empty set is the
// operator removing every policy route, which is a decision the apply must act
// on.
func (p *pendingPolicies) stage(policies []PolicyRoute) {
	p.policies = policies
	p.staged = true
}

// take returns the staged candidate and unstages it, so a second apply behind
// one verify gets staged false and the caller's fail-closed branch.
func (p *pendingPolicies) take() (policies []PolicyRoute, staged bool) {
	policies, staged = p.policies, p.staged
	p.clear()
	return policies, staged
}

// clear unstages the candidate without applying it. The rollback path calls it:
// a transaction that verified here and then failed elsewhere never reaches this
// plugin's apply, and a candidate left staged is applied by the NEXT
// transaction that reaches an apply without a verify. A rolled-back removal
// would leave (nil, true) behind, so that later apply would tear down policy
// routes nobody asked it to remove.
func (p *pendingPolicies) clear() {
	p.policies = nil
	p.staged = false
}

// applyStagedPolicies is the body of the plugin's OnConfigApply handler: it
// takes the candidate a config-verify staged and installs it, recording the
// undo the transaction needs if a later participant fails.
//
// An EMPTY staged set is a removal, and it is applied rather than skipped.
// install with no policies is what takes the nftables tables and the ip rules
// back out. The handler used to guard on the slice alone, so deleting
// every policy route looked exactly like a transaction with nothing to do.
//
// install and undo are the journal's two arms, policyState.apply and
// policyState.undo in production. They are parameters so the verify-to-apply
// seam can be proven without a firewall backend and without root.
func applyStagedPolicies(pending *pendingPolicies, mu *sync.Mutex, install func([]PolicyRoute) error, undo func() error) (*sdk.Journal, error) {
	mu.Lock()
	policies, staged := pending.take()
	mu.Unlock()

	if !staged {
		// Fail closed. The reload transaction drives verify and apply over the
		// SAME participant set -- runTxCoordinator builds both from `affected`
		// (internal/component/plugin/server/reload_tx.go) -- so reaching apply
		// with nothing staged is a protocol violation, not a normal state.
		return nil, errApplyWithoutVerify
	}

	j := sdk.NewJournal()
	err := j.Record(
		func() error { return install(policies) },
		func() error { return undo() },
	)
	if err != nil {
		j.Rollback()
		return nil, err
	}
	return j, nil
}

func runPolicyRoutePlugin(conn net.Conn) int {
	logger().Debug("policy-routes plugin starting")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	var mu sync.Mutex
	var pending pendingPolicies
	var pendingConfig policyConfig // Of the same delivery as pending.

	var bus ze.EventBus
	if stored := eventBus.Load(); stored != nil {
		bus = *stored
	}
	// A registration that the engine refuses starts nothing. The look at the end of the startup
	// (OnAllPluginsReady) finds what an interface event before OnStarted announced.
	var stopRepair func()
	defer func() {
		if stopRepair != nil {
			stopRepair()
		}
	}()
	p.OnStarted(func(context.Context) error {
		stopRepair = startRepairWorker(policyRouting, bus)
		return nil
	})
	defer policyRouting.runEnded()

	// A verify stages on every delivery, a policy-only one included. The
	// policy root is a read root, so a delivery that lacks policy/route
	// means the configuration holds no policy route (parsePolicySections),
	// and the apply that follows still owes the transaction its answer.
	// verifyPolicySections also runs the translation, so a refusal only
	// translate can give is a commit refusal rather than an apply failure.
	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		policies, err := verifyPolicySections(sections)
		if err != nil {
			return nil, err
		}
		config, err := configWith(policies, sections)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		pending.stage(policies)
		pendingConfig = config
		mu.Unlock()
		return policyRouteRiskWarnings(policyRouting.snapshot(), policies, origin), nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if !hasPolicySection(sections) {
			return nil
		}
		policies, err := parsePolicySections(sections)
		if err != nil {
			return err
		}
		config, err := configWith(policies, sections)
		if err != nil {
			return err
		}
		return policyRouting.apply(config)
	})

	// The interface plugin has published its selectors by now.
	p.OnAllPluginsReady(func() error {
		policyRouting.lookSoon()
		return nil
	})

	var activeJournal *sdk.Journal

	// installStaged is the whole change of policy routing in a commit, whether it is one step
	// or the operation install-policy after a hold. The caller, or that hold, began the reload.
	installStaged := func() (*sdk.Journal, error) {
		mu.Lock()
		config := pendingConfig
		mu.Unlock()
		old := policyRouting.snapshot()

		return applyStagedPolicies(&pending, &mu,
			func(policies []PolicyRoute) error {
				config.policies = policies
				return policyRouting.apply(config)
			},
			func() error { return policyRouting.undo(old) },
		)
	}
	operations := &policyOperations{state: policyRouting, install: installStaged}

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		policyRouting.beginReload()
		j, err := installStaged()
		if err != nil {
			return err
		}
		activeJournal = j
		return nil
	})

	p.OnConfigOperationVerify(func(input sdk.ConfigOperationVerifyInput) error {
		return verifyPolicyOperation(&input.Operation)
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if err := operations.apply(input.TransactionID, &input.Operation); err != nil {
			return nil, err
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})

	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		mu.Lock()
		pending.clear() // As in the rollback of a section below.
		mu.Unlock()
		return operations.rollback(input.TransactionID, input.Operations)
	})

	// The undo stays until the whole reload is over: a later step can still refuse it.
	p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })

	p.OnConfigRollback(func(_ string) error {
		// A rollback ends the transaction, so the candidate this plugin verified
		// is unstaged (pendingPolicies.clear). The SDK runs this handler
		// only after an apply this plugin accepted (pkg/plugin/sdk/config_tx_gate.go). A
		// candidate verified in a transaction that failed before this plugin's
		// apply stays staged, as after an abort, until the next verify replaces it.
		mu.Lock()
		pending.clear()
		mu.Unlock()

		j := activeJournal
		activeJournal = nil
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("policy-routes rollback: %w", errors.Join(errs...))
		}
		return nil
	})

	// The reload is over, accepted or not: no undo comes any more.
	p.OnConfigComplete(func(_ context.Context, input sdk.ConfigCompleteInput) error {
		activeJournal = nil
		operations.complete(input.TransactionID)
		policyRouting.endReload()
		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command == "show policy routes" {
			return "done", formatPolicies(policyRouting.installedPolicies()), nil
		}
		return "error", "", fmt.Errorf("unknown command: %s", command)
	})

	// removed is set when a reload removes this plugin while the daemon keeps
	// running. The engine says so with a bye, and sends none on a daemon stop
	// (sdk.Plugin.OnBye). Run returns after the bye, so it is read once below.
	var removed bool
	p.OnBye(func(reason string) error {
		removed = reason == byeReasonRemoved
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		// The sum of these budgets is the deadline of the whole commit. A commit that moves
		// an interface changes the firewall twice, for hold-policy and for install-policy,
		// at 2 seconds each. The wait for an address belongs to the interface component.
		ApplyBudget:      4,
		ConfigOperations: policyOperationDecls(),
		Commands:         commandDecls(),
	})
	if err != nil {
		logger().Error("policy-routes plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}

	policyRouting.stop(removed, firewall.FlushOnShutdownEnabled())

	return 0
}

// byeReasonRemoved is the reason the engine's bye carries when a reload removes
// the plugin while the daemon keeps running (sdk.Plugin.OnBye).
const byeReasonRemoved = "removed"

type showPolicy struct {
	Name       string     `json:"name"`
	Interfaces []string   `json:"interfaces"`
	Rules      []showRule `json:"rules"`
}

type showRule struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

func formatPolicies(policies []PolicyRoute) any {
	out := make([]showPolicy, 0, len(policies))
	for _, p := range policies {
		sp := showPolicy{Name: p.Name}
		for _, iface := range p.Interfaces {
			name := iface.Name
			if iface.Wildcard {
				name += "*"
			}
			sp.Interfaces = append(sp.Interfaces, name)
		}
		for i := range p.Rules {
			r := &p.Rules[i]
			sp.Rules = append(sp.Rules, showRule{Name: r.Name, Action: formatRuleAction(&r.Action)})
		}
		out = append(out, sp)
	}
	return out
}

func formatRuleAction(act *PolicyAction) string {
	var b textbuf.Buffer
	switch act.Type {
	case ActionNone:
		if act.TCPMSS > 0 {
			b.Str("tcp-mss ").Int(int64(act.TCPMSS)).Byte(' ')
		}
	case ActionTable:
		b.Str("table ").Int(int64(act.Table)).Byte(' ')
	case ActionNextHop:
		b.Str("next-hop ").Addr(act.NextHop).Byte(' ')
	case ActionNetworkInstance:
		b.Str("network-instance ").Str(act.NetworkInstance).Byte(' ')
	default:
		panic("BUG: invalid policy route action")
	}
	switch act.Disposition {
	case DispositionAccept:
		b.Str("accept")
	case DispositionDrop:
		b.Str("drop")
	case DispositionContinue:
		b.Str("continue")
	case DispositionUnspecified:
		if b.Len() == 0 {
			return "unknown"
		}
		return b.String()[:b.Len()-1]
	default:
		panic("BUG: invalid policy route disposition")
	}
	return b.String()
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:    cmdShowPolicyRoutes,
			Shape:   rpc.AnswerTypeTable,
			Columns: []string{"name", "interfaces", "rules"},
		},
	}
}
