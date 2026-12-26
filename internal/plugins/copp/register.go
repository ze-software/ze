// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- plugin registration
// Related: apply.go -- coppEngine, the config handlers and what a failed apply leaves active

package copp

import (
	"errors"
	"net"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/slogutil"
	coppyang "github.com/ze-software/ze/internal/plugins/copp/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const configRoot = "control-plane-protection"

// bgpConfigRoot is the root copp reads, never owns, to learn the configured
// BGP neighbors. As a read root it reaches copp's verify, apply and the
// offline validator, and a config that holds only bgp does not load copp, so
// CoPP stays opt-in.
const bgpConfigRoot = "bgp"

// instanceBGPConfigRoot is the per-VRF BGP root copp reads (never owns) so
// CoPP learns neighbors configured inside named network instances while staying
// opt-in.
const instanceBGPConfigRoot = "network/instance/*/bgp"

const firewallPluginName = "firewall"

func init() {
	reg := registry.Registration{
		Name:         "copp",
		Description:  "Control-plane policing: rate-limit new TCP connections to BGP listen port",
		Features:     "yang",
		YANG:         coppyang.ZeCoppConf,
		ConfigRoots:  []string{configRoot},
		ConfigReads:  []string{bgpConfigRoot, instanceBGPConfigRoot, policy.RootName},
		Dependencies: []string{firewallPluginName},
		// The table goes into the daemon's firewall table registry
		// (firewall.ApplyTables). A process of its own
		// would program the kernel from a registry of its own, which the daemon
		// neither reconciles nor flushes.
		RunsInProcessOnly: true,
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:      configRoot,
			Why:             "control-plane protection registers firewall tables",
			FollowsSelector: firewallPluginName,
			InUseKind:       registry.DataPlaneInUseConfigRoot,
		}},
		InProcessConfigVerifier: verifyCoppConfig,
		RunEngine:               runCoppPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "copp-input-chain",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        720,
			Dependencies: []string{firewallPluginName},
			Platforms:    []string{"any"},
			Codes:        []string{"doctor-copp-missing"},
			Check:        checkCoppInputChain,
		}},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: copp: registration failed: " + err.Error())
	}
	if err := config.RegisterServiceBlock(configRoot, "control-plane protection"); err != nil {
		panic("BUG: copp: service block registration: " + err.Error())
	}
}

func verifyCoppConfig(sections []sdk.ConfigSection) error {
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		_, _, err := parseCoppSections(sections, section.Data)
		if err != nil {
			return err
		}
	}
	return nil
}

// stageVerifiedPolicy is the body of the plugin's OnConfigVerify handler: it
// parses the delivery's control-plane-protection and bgp sections and stages
// the candidate for the apply. A delivery without a control-plane-protection
// section stages nothing, as before copp read the bgp root.
//
// It is a named function so the verify-to-apply seam can be driven by a test
// with the same sections the SDK delivers (TestCoppDropTermWiring).
//
// MUST be called with mu unlocked; it takes mu around the stage.
func stageVerifiedPolicy(sections []sdk.ConfigSection, pending *pendingPolicy, mu *sync.Mutex) error {
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		// RFC 7454 Section 4: the neighbor set this candidate carries is read
		// from the bgp section of the same delivery.
		policy, found, err := parseCoppSections(sections, section.Data)
		if err != nil {
			return err
		}
		mu.Lock()
		if found {
			pending.stage(&policy)
		} else {
			// The operator deleted the section, or left it with no `bgp` body.
			// Either way there is no policy to install and the table must come
			// out, so the answer is STAGED rather than left unstaged.
			pending.stage(nil)
		}
		mu.Unlock()
	}
	return nil
}

// errApplyWithoutVerify rejects a config-apply that arrives without the
// config-verify that stages its candidate. Returning nil accepted the
// transaction while silently keeping the PREVIOUS policy, so the daemon would
// report a successful reload over config it never installed.
var errApplyWithoutVerify = errors.New("copp config apply: no verified policy staged (config-apply arrived without config-verify); refusing to report success over the previous policy")

// pendingPolicy is what OnConfigVerify stages for OnConfigApply.
//
// staged and policy answer two different questions, and one pointer cannot
// answer both. staged says a verify ran for this transaction. policy says what
// that verify found, and nil is a real answer: the operator deleted the
// `control-plane-protection` block, and the table has to come out of the
// kernel.
//
// Folding them made nil mean both "nothing staged" and "the section is gone",
// and the apply read the second as the first and withdrew nothing, so copp's
// nftables table stayed in the kernel after the block was deleted
// (plan/journal/component-rebuilt-during-reload.md, 2026-09-09;
// ai/rules/principles.md -- a value that is silently wrong must not be
// reachable).
//
// NOT safe for concurrent use on its own: the caller holds the plugin's mutex
// across stage and take, as the handlers do.
type pendingPolicy struct {
	policy *coppPolicy
	staged bool
}

// stage records the candidate a config-verify accepted. A nil policy is the
// operator deleting the section, which is a decision the apply must act on.
func (p *pendingPolicy) stage(policy *coppPolicy) {
	p.policy = policy
	p.staged = true
}

// take returns the staged candidate and unstages it, so a second apply behind
// one verify gets staged false and the caller's fail-closed branch.
func (p *pendingPolicy) take() (policy *coppPolicy, staged bool) {
	policy, staged = p.policy, p.staged
	p.clear()
	return policy, staged
}

// clear unstages the candidate without applying it. The rollback path calls it:
// a transaction that verified here and then failed elsewhere never reaches this
// plugin's apply, and a candidate left staged is applied by the NEXT
// transaction that reaches an apply without a verify. That is the state the
// apply's staged check exists to refuse, and a stale candidate defeats it -- a
// rolled-back removal would leave (nil, true) behind, so the next apply would
// withdraw a table nobody asked it to withdraw.
func (p *pendingPolicy) clear() {
	p.policy = nil
	p.staged = false
}

func runCoppPlugin(conn net.Conn) int {
	logger().Debug("copp plugin starting")

	p := sdk.NewWithConn("copp", conn)
	defer func() { _ = p.Close() }()

	var engine coppEngine
	p.OnConfigVerify(engine.verify)
	p.OnConfigure(engine.configure)
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return engine.apply() })
	p.OnConfigRollback(func(_ string) error { return engine.rollback() })

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
	})
	if err != nil {
		logger().Error("copp plugin failed", "error", err)
		return 1
	}

	// No shutdown-time table withdrawal here: clean-shutdown teardown is owned
	// centrally by the firewall engine (firewall.FlushAllTables, gated on the
	// `flush-on-shutdown` option), which holds the shared in-process backend and
	// runs as a single ordered actor. A copp-side withdraw would race that close
	// and would also ignore the operator's flush-on-shutdown choice.
	//
	// Config removal while the daemon runs is the other stop, and it withdraws
	// through coppEngine.apply -> replacePolicy(nil, ...). That sentence stood
	// here while it was false: a removal delivers an empty body, which
	// parseCoppConfig reports as found false, and the apply read the nil that
	// produced as "nothing staged" and returned without withdrawing, leaving the
	// table in the kernel (plan/journal/component-rebuilt-during-reload.md,
	// 2026-09-09). pendingPolicy now carries the two facts separately, so the
	// apply can tell a removal from an empty stage and acts on it.
	return 0
}

// applyStagedPolicy is the body of the plugin's OnConfigApply handler: it takes
// the candidate a config-verify staged and installs it, recording the undo the
// transaction needs if a later participant fails.
//
// A nil staged policy is a REMOVAL, and it is applied rather than skipped. That
// distinction is the whole point of this function and of pendingPolicy: the
// handler used to guard on the policy pointer alone, so the operator deleting
// `control-plane-protection` looked exactly like a transaction with nothing to
// do, and copp's nftables table stayed in the kernel
// (plan/journal/component-rebuilt-during-reload.md, 2026-09-09).
//
// install is replacePolicy in production, closed over the running policy
// (coppEngine.apply). It is a parameter so the verify-to-apply seam can be
// proven without a firewall backend and without root; the Linux integration
// test drives the same seam through the kernel.
//
// After an error the journal is nil, because install left old in place. The one
// exception is sdk.ErrRunningConfigLost: the SDK then runs the rollback, and the
// journal installs old again.
func applyStagedPolicy(pending *pendingPolicy, mu *sync.Mutex, old *coppPolicy, install func(*coppPolicy) error) (*sdk.Journal, error) {
	mu.Lock()
	policy, staged := pending.take()
	mu.Unlock()

	if !staged {
		// Fail closed. The reload transaction drives verify and apply over the
		// SAME participant set -- runTxCoordinator builds both from `affected`
		// (internal/component/plugin/server/reload_tx.go) -- so reaching apply
		// with nothing staged is a protocol violation, not a normal state.
		// Returning no error accepted the transaction over the previous policy.
		return nil, errApplyWithoutVerify
	}

	undo := func() error { return install(old) }
	j := sdk.NewJournal()
	var lost error
	err := j.Record(func() error {
		installErr := install(policy)
		if errors.Is(installErr, sdk.ErrRunningConfigLost) {
			lost = installErr
			return nil // The journal keeps undo, which is the repair.
		}
		return installErr
	}, undo)
	if err != nil {
		return nil, err
	}
	return j, lost
}
