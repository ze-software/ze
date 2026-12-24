// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS auth plugin lifecycle
// Related: l2tpauthradius.go -- atomic logger, Name constant
// Related: handler.go -- RADIUS auth handler
// Related: doctor.go -- RADIUS server reachability doctor check

package l2tpauthradius

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/plugins/authradius/yang"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	authInstance = newRADIUSAuth()
	acctInstance = newRADIUSAcct()
	eventBusMu   sync.Mutex
	storedBus    ze.EventBus
	activeCoA    *coaListener
)

// configRootL2TP is the YANG container this plugin owns; configRootEnvironment
// carries environment l2tp server entries for Option A listener source reuse.
const (
	configRootL2TP        = "l2tp"
	configRootEnvironment = "environment"
)

func authRadiusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request l2tp shaper rate"},
		{Message: events.NamespaceCLI + ":request class-of-service session"},
		{Message: subevents.Namespace + ":" + subevents.SessionRateChangeEvent},
		{Message: subevents.Namespace + ":" + subevents.SessionCoSChangeEvent},
	}
}

func init() {
	registerDoctorCodes()
	reg := registry.Registration{
		Name:                    Name,
		Description:             "RADIUS authentication and accounting for L2TP PPP sessions",
		Features:                "yang",
		YANG:                    yang.ZeL2TPAuthRadiusConf,
		ConfigRoots:             []string{configRootL2TP},
		ConfigReads:             []string{policy.RootName, configRootEnvironment},
		InProcessConfigVerifier: verifyRadiusAuthConfig,
		// The daemon's L2TP and PPPoE servers call the handler this plugin
		// registers with them (l2tp.RegisterAuthHandler). A process of its own
		// registers it in a registry no server reads, so no login would reach
		// RADIUS.
		RunsInProcessOnly: true,
		Sends:             authRadiusSends(),
		RunEngine:         runPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			bindRADIUSMetrics(reg)
			coaGuard.SetMetricsRegistry(reg)
			authGuard.SetMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			eventBusMu.Lock()
			storedBus = eb
			eventBusMu.Unlock()
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "l2tp-auth-radius-servers",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        710,
			Dependencies: []string{"radius-server"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorRADIUSUnreachable, codeDoctorRADIUSUnsignedResponse, codeDoctorRADIUSInvalid},
			Check:        checkRADIUSServers,
		}},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + ": registration failed: " + err.Error())
	}
	if err := config.RegisterServiceChildren("l2tp/auth/radius", "radius-coa",
		"coa-port", "coa-require-message-authenticator", "allow-from", "deny-from"); err != nil {
		panic("BUG: " + Name + ": service children registration failed: " + err.Error())
	}
	// A skipped framed route is raised on the report bus (extract.go
	// reportFramedRouteSkipped), so recent-events declares and reports it.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorRADIUSFramedRouteSkipped}); err != nil {
		panic("BUG: RADIUS framed-route event registration failed: " + err.Error())
	}
	// A login refused because its profile requires PPP encryption is raised on
	// the report bus (encryption_policy.go reportEncryptionRefusal).
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorRADIUSEncryptionRequired}); err != nil {
		panic("BUG: RADIUS encryption-policy event registration failed: " + err.Error())
	}
	// A login refused over the length of an attribute, or over the service it
	// authorizes, is raised on the report bus (handler.go raiseLoginRefusal).
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorRADIUSAttributeInvalid}); err != nil {
		panic("BUG: RADIUS attribute event registration failed: " + err.Error())
	}
	// So is a login the server answered with no decision.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorRADIUSUnexpectedAnswer}); err != nil {
		panic("BUG: RADIUS unexpected-answer event registration failed: " + err.Error())
	}
	// A Framed-MTU Ze did not apply as sent is raised on the report bus, by
	// extractFramedMTU here and by the PPP session when the value keeps IPv6CP
	// from starting; only this plugin stages the value, so it declares the code.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: ppp.CodeDoctorRADIUSFramedMTU}); err != nil {
		panic("BUG: RADIUS Framed-MTU event registration failed: " + err.Error())
	}
}

// parseRadiusSections reads l2tp, policy, and environment sections in any order.
// present is false when the delivery carries no l2tp section.
func parseRadiusSections(sections []sdk.ConfigSection) (*radiusConfig, bool, error) {
	var l2tpTree map[string]any
	var envTree map[string]any
	var groups policygroup.Lookup
	var present bool
	for _, sec := range sections {
		switch sec.Root {
		case configRootL2TP:
			present = true
			if sec.Data == "" {
				l2tpTree = nil
				continue
			}
			var tree map[string]any
			if err := json.Unmarshal([]byte(sec.Data), &tree); err != nil {
				return nil, true, fmt.Errorf("%s: invalid config JSON: %w", Name, err)
			}
			l2tpTree = tree
		case configRootEnvironment:
			if sec.Data == "" {
				envTree = nil
				continue
			}
			var tree map[string]any
			if err := json.Unmarshal([]byte(sec.Data), &tree); err != nil {
				return nil, true, fmt.Errorf("%s: decode %s: %w", Name, sec.Root, err)
			}
			envTree = tree
		case policy.RootName:
			var root map[string]any
			if sec.Data != "" {
				if err := json.Unmarshal([]byte(sec.Data), &root); err != nil {
					return nil, true, fmt.Errorf("%s: decode %s: %w", Name, sec.Root, err)
				}
			}
			section := configvalue.Section(policy.RootName, root)
			if section == nil {
				// The engine delivers {} when the last policy was removed.
				section = map[string]any{}
			}
			groups = policygroup.FromSection(section)
		}
	}
	if !present {
		return nil, false, nil
	}
	if l2tpTree == nil {
		return nil, true, errNoRADIUSConfig
	}
	listeners, err := l2tpListenerCandidatesFromMap(envTree)
	if err != nil {
		return nil, true, err
	}
	cfg, err := parseConfigFromTreeWithListeners(l2tpTree, groups, listeners)
	if err != nil {
		return nil, true, err
	}
	return cfg, true, nil
}

func verifyRadiusAuthConfig(sections []sdk.ConfigSection) error {
	cfg, present, err := parseRadiusSections(sections)
	// refuse-by-default: guards init -- when no l2tp section is delivered there is no RADIUS config to reject.
	if !present {
		return nil
	}
	if errors.Is(err, errNoRADIUSConfig) {
		return nil
	}
	if err != nil {
		return err
	}
	return firstSourceErr(cfg)
}

func runPlugin(conn net.Conn) int {
	logger().Debug(Name + " plugin starting (RPC)")

	p := sdk.NewWithConn(Name, conn)
	p.OnDoctorCheck(checkRuntimeHealth)
	defer func() {
		// refuse-by-default: guards runPlugin -- deferred SDK close runs only on plugin shutdown after runPlugin exits; no caller or operator action applies.
		if err := p.Close(); err != nil {
			logger().Debug("plugin close error", "error", err)
		}
	}()
	// Config validation, the process start and `ze plugin l2tp-auth-radius` all
	// refuse a separate process from RunsInProcessOnly, so this guard answers
	// only a caller that runs the engine over a plain connection itself.
	if !p.IsInternal() {
		logger().Error("l2tp-auth-radius requires internal mode for engine-local authentication and accounting")
		return 1
	}

	var current, pending, previous *radiusConfig
	var verified, applied bool
	var awaitingAcceptance, previousAcceptance string
	var previousAccounting, previousAccepted bool
	var transactionMu sync.Mutex
	var retirements sync.WaitGroup
	var stopped bool
	var initialized bool
	var (
		unsubscribeAccounting func()
		unsubscribeCoAHealth  func()
		unsubscribeCommit     func()
		unsubscribeAcceptance func()
	)
	retireAccounting := func() {
		if retired := acctInstance.detach(); retired != nil {
			retirements.Go(func() {
				retired.stopDetached()
			})
		}
	}
	// subscribeOnceLocked attaches the four EventBus listeners once after
	// Stage 1 succeeds (inside OnConfigure), guarding against Stage 2
	// configure redelivery. Caller MUST hold transactionMu.
	subscribeOnceLocked := func() {
		if initialized {
			return
		}
		initialized = true
		eventBusMu.Lock()
		bus := storedBus
		eventBusMu.Unlock()
		unsubscribeAccounting = acctInstance.subscribeEventBus(bus)
		unsubscribeCoAHealth = subscribeCoAHealth(bus)
		if bus == nil {
			return
		}
		unsubscribeCommit = bus.Subscribe(txevents.Namespace, txevents.EventCommitted, func(payload any) {
			txID := configTransactionID(payload)
			transactionMu.Lock()
			defer transactionMu.Unlock()
			if stopped || !applied || txID == "" {
				return
			}
			// The coordinator has discarded its rollback journal, but the hub
			// can still reject this candidate and compensate in a new transaction.
			awaitingAcceptance = txID
			previous, applied = nil, false
			previousAcceptance, previousAccepted = "", false
		})
		unsubscribeAcceptance = bus.Subscribe(txevents.Namespace, txevents.EventAccepted, func(payload any) {
			txID := configTransactionID(payload)
			transactionMu.Lock()
			defer transactionMu.Unlock()
			if stopped || txID == "" {
				return
			}
			if applied && txID == previousAcceptance {
				// A can complete while B is tentative. Keep B intact, but
				// remember the accepted verdict if rollback restores A.
				previousAccepted = true
				return
			}
			if txID != awaitingAcceptance {
				return
			}
			if current == nil {
				retireAccounting()
			}
			awaitingAcceptance = ""
		})
	}
	defer func() {
		transactionMu.Lock()
		if !initialized {
			transactionMu.Unlock()
			return
		}
		unsubCommit := unsubscribeCommit
		unsubAcceptance := unsubscribeAcceptance
		unsubAccounting := unsubscribeAccounting
		unsubCoAHealth := unsubscribeCoAHealth
		unsubscribeCommit = nil
		unsubscribeAcceptance = nil
		unsubscribeAccounting = nil
		unsubscribeCoAHealth = nil
		stopped = true
		transactionMu.Unlock()

		if unsubCommit != nil {
			unsubCommit()
		}
		if unsubAcceptance != nil {
			unsubAcceptance()
		}
		if unsubAccounting != nil {
			unsubAccounting()
		}
		if unsubCoAHealth != nil {
			unsubCoAHealth()
		}

		transactionMu.Lock()
		if current != nil {
			l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
		}
		retireAuthClient()
		closeCoAListener()
		// Releasing the provider also settles evicted report subjects.
		report.ClearSource(Name)
		retireAccounting()
		transactionMu.Unlock()
		retirements.Wait()
	}()
	parseSections := func(sections []sdk.ConfigSection) (*radiusConfig, error) {
		cfg, present, err := parseRadiusSections(sections)
		// refuse-by-default: guards runPlugin -- a delivery that omits the l2tp root keeps the running RADIUS config unchanged.
		if !present {
			if current == nil {
				return nil, errNoRADIUSConfig
			}
			return current, nil
		}
		if err != nil {
			return nil, err
		}
		return cfg, nil
	}
	replaceConfig := func(cfg *radiusConfig) error {
		if cfg != nil {
			return activateRadiusConfig(cfg, p.DispatchCommandArgs)
		}
		if current != nil {
			l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
			acctInstance.pauseAdmissions()
			// Accounting retains its own client until whole-reload
			// acceptance. Compensation can resume the existing accounting
			// sessions.
			retireAuthClient()
			closeCoAListener()
		}
		return nil
	}
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		transactionMu.Lock()
		defer transactionMu.Unlock()
		pending, verified = nil, false
		cfg, err := parseSections(sections)
		if errors.Is(err, errNoRADIUSConfig) {
			cfg, err = nil, nil
		}
		if err != nil {
			return err
		}
		if srcErr := firstSourceErr(cfg); srcErr != nil {
			return srcErr
		}
		pending, verified = cfg, true
		return nil
	})
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		transactionMu.Lock()
		defer transactionMu.Unlock()
		cfg, err := parseSections(sections)
		if errors.Is(err, errNoRADIUSConfig) {
			cfg, err = nil, nil
		}
		if err != nil {
			return err
		}
		subscribeOnceLocked()
		if err := replaceConfig(cfg); err != nil {
			return err
		}
		current = cfg
		awaitingAcceptance, previous, applied = "", nil, false
		previousAcceptance, previousAccepted = "", false
		if cfg == nil {
			retireAccounting()
		}
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		transactionMu.Lock()
		defer transactionMu.Unlock()
		if !verified {
			return nil
		}
		verified = false
		acctInstance.mu.Lock()
		previousAccounting = acctInstance.endpoint != nil
		acctInstance.mu.Unlock()
		previousAcceptance = awaitingAcceptance
		previousAccepted = false
		if err := replaceConfig(pending); err != nil {
			pending = nil
			return err
		}
		previous, current, pending = current, pending, nil
		applied = true
		// An older reload completion cannot retire state this apply replaced.
		awaitingAcceptance = ""
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		transactionMu.Lock()
		defer transactionMu.Unlock()
		pending, verified = nil, false
		if applied {
			if err := replaceConfig(previous); err != nil {
				return err
			}
			current, previous, applied = previous, nil, false
			awaitingAcceptance, previousAcceptance = previousAcceptance, ""
			if current == nil && (!previousAccounting || previousAccepted) {
				retireAccounting()
			}
			if previousAccepted {
				awaitingAcceptance = ""
			}
			previousAccepted = false
		}
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootL2TP, configRootEnvironment},
		VerifyBudget: 1,
		ApplyBudget:  1,
		DoctorChecks: runtimeCheckDeclarations(),
		Sends:        authRadiusSends(),
	}); err != nil {
		logger().Error(Name+" plugin failed", "error", err)
		return 1
	}
	return 0
}

// ConfigEventGateway delivers JSON strings for transaction events.
func configTransactionID(payload any) string {
	raw, ok := payload.(string)
	if !ok {
		return ""
	}
	var event struct {
		TransactionID string `json:"transaction-id"`
	}
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		return ""
	}
	return event.TransactionID
}

// retireAuthClient uninstalls the authentication client and closes it. The
// accountant holds a client of its own (activateRadiusConfig), so nothing else
// reads this one once it is uninstalled.
func retireAuthClient() {
	if old := authInstance.swapClient(nil, "", "", nil, ""); old != nil {
		old.Close() //nolint:errcheck // best-effort on a retired client
	}
}

const codeDoctorServiceNotStarted = "doctor-service-not-started"

func activateRadiusConfig(cfg *radiusConfig, dispatch coaCommandDispatch) error {
	for _, srv := range cfg.Servers {
		if srv.SourceErr != nil {
			logger().Error("l2tp-auth-radius: server has no usable source-address and will not be contacted",
				"code", codeDoctorServiceNotStarted,
				"server", srv.ConfigPath, "error", srv.SourceErr)
		}
	}
	// The check of a server that is down names the NAS as a login does.
	nasID := cfg.NASIdentifier
	if nasID == "" {
		nasID = hostNASIdentifier()
	}
	client, err := radius.NewClient(radius.ClientConfig{
		Servers:       cfg.Servers,
		Timeout:       cfg.Timeout,
		Retries:       cfg.Retries,
		Logger:        logger(),
		Purpose:       aaa.PurposeSubscriber,
		NASIdentifier: nasID,
	})
	if err != nil {
		return fmt.Errorf("%s: create client: %w", Name, err)
	}
	// RFC 2866 Section 3: accounting has its own destination port, so the
	// accountant holds its own client, built on the accounting-port list. A
	// client sends every packet to its servers' one address; giving accounting
	// a client of its own is what keeps an Accounting-Request off the
	// authentication port.
	acctClient, err := radius.NewClient(radius.ClientConfig{
		Servers:       cfg.AccountingServers,
		Timeout:       cfg.Timeout,
		Retries:       cfg.Retries,
		Logger:        logger(),
		NASIdentifier: nasID,
	})
	if err != nil {
		client.Close() //nolint:errcheck // best-effort on a client never installed
		return fmt.Errorf("%s: create accounting client: %w", Name, err)
	}
	var primaryAddr, acctPrimaryAddr string
	if len(cfg.Servers) > 0 {
		primaryAddr = cfg.Servers[0].Address
	}
	if len(cfg.AccountingServers) > 0 {
		acctPrimaryAddr = cfg.AccountingServers[0].Address
	}
	// Per-server NAS-IP-Address / NAS-Identifier is applied by radius.Client
	// when sending to each server, so pass nil as the block-level source here.
	oldClient := authInstance.swapClient(client, cfg.NASIdentifier, primaryAddr, nil, cfg.NASPortIDFormat)
	authInstance.setExclusions(cfg.Exclusions)
	// Register at AuthPriorityRemote HERE, once RADIUS is configured, rather
	// than in init(). The subscriber auth registry orders providers by
	// AuthPriority (internal/component/l2tp/subscriber/handler_registry.go):
	// AuthPriorityRemote (50) beats AuthPriorityLocal (200) regardless of
	// registration order, and unregistering AuthPriorityRemote immediately
	// falls back to l2tp-auth-local without snapshotting or restoring state.
	// Keeping AuthPriorityRemote installed even when zero servers have a usable
	// source ensures subscriber logins fail instead of falling back to local users.
	l2tp.RegisterAuthHandler(l2tp.AuthPriorityRemote, func(req ppp.EventAuthRequest, respond l2tp.AuthRespondFunc) l2tp.AuthResult {
		return authInstance.handle(req, respond)
	})
	// The accountant owns the accounting client from here, and closes the one
	// it replaces once the sessions that started under it have sent their Stops.
	acctInstance.setClient(acctClient, cfg.NASIdentifier, cfg.AcctInterval, acctPrimaryAddr, cfg.NASPortIDFormat)
	acctInstance.setExclusions(cfg.Exclusions)
	if oldClient != nil {
		oldClient.Close() //nolint:errcheck // best-effort on replaced client
	}
	logger().Info("l2tp-auth-radius: configured",
		"servers", len(cfg.Servers), "timeout", cfg.Timeout)

	eventBusMu.Lock()
	bus := storedBus
	eventBusMu.Unlock()
	reconcileCoAListener(cfg, bus, dispatch)
	return nil
}

// reconcileCoAListener updates the running CoA listener in place when only the
// source access policy changed, avoiding a socket rebind; otherwise it closes
// any previous listener and starts a new one when CoA is enabled.
func reconcileCoAListener(cfg *radiusConfig, bus ze.EventBus, dispatch coaCommandDispatch) {
	if cfg.CoAPort <= 0 {
		closeCoAListener()
		return
	}
	if len(cfg.Servers) == 0 {
		closeCoAListener()
		return
	}
	// RFC 5176 Section 6.1: "A Dynamic Authorization Server MUST silently discard
	// Disconnect-Request or CoA-Request packets from untrusted sources." The
	// trusted sources are the configured RADIUS servers. When not one of their
	// addresses resolves there is no trusted client, so admitSource (coa.go)
	// would answer no to every packet. Binding the port anyway would give the
	// operator a listener that can never serve anybody, with nothing above Debug
	// to say why, so the reason is named here instead.
	allowed := serverIPs(cfg.Servers)
	if len(allowed) == 0 {
		closeCoAListener()
		logger().Warn("l2tp-auth-radius: CoA listener not started: no RADIUS server address resolved, so no dynamic authorization client is trusted",
			"servers", len(cfg.Servers), "port", cfg.CoAPort)
		return
	}
	secrets := serverSecrets(cfg.Servers)
	if activeCoA != nil && canUpdateCoAInPlace(activeCoA, cfg, secrets, bus) {
		if err := activeCoA.setSourceAccess(allowed, cfg.SourceAccess); err != nil {
			logger().Warn("l2tp-auth-radius: CoA source access update failed", "code", codeDoctorRADIUSCoAApply, "error", err)
			return
		}
		logger().Info("l2tp-auth-radius: CoA source access policy updated",
			"port", cfg.CoAPort, "trusted-sources", len(allowed))
		return
	}
	closeCoAListener()
	startCoAListener(cfg, allowed, secrets, bus, dispatch)
}

func canUpdateCoAInPlace(cl *coaListener, cfg *radiusConfig, secrets map[string][]byte, bus ze.EventBus) bool {
	if cl.cfg.Port != cfg.CoAPort {
		return false
	}
	if cl.cfg.CoARequireMessageAuthenticator != cfg.CoARequireMessageAuthenticator {
		return false
	}
	if cl.cfg.Bus != bus {
		return false
	}
	if !bytes.Equal(cl.cfg.DefaultSecret, cfg.Servers[0].SharedKey) {
		return false
	}
	return secretsEqual(cl.cfg.Secrets, secrets)
}

func secretsEqual(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if !bytes.Equal(va, vb) {
			return false
		}
	}
	return true
}

// startCoAListener starts the RFC 5176 CoA/Disconnect listener and records it in
// activeCoA. The caller holds the same lock every other writer of activeCoA
// holds.
func startCoAListener(cfg *radiusConfig, allowed []net.IP, secrets map[string][]byte, bus ze.EventBus, dispatch coaCommandDispatch) {
	cl, coaErr := newCoAListener(coaListenerConfig{
		Port:                           cfg.CoAPort,
		Secrets:                        secrets,
		DefaultSecret:                  cfg.Servers[0].SharedKey,
		Bus:                            bus,
		Dispatch:                       dispatch,
		AllowedSources:                 allowed,
		SourceAccess:                   cfg.SourceAccess,
		CoARequireMessageAuthenticator: cfg.CoARequireMessageAuthenticator,
	})
	if coaErr != nil {
		logger().Warn("l2tp-auth-radius: CoA listener failed to start", "error", coaErr)
		return
	}
	activeCoA = cl
	logger().Info("l2tp-auth-radius: CoA listener started",
		"port", cfg.CoAPort,
		"trusted-sources", len(allowed),
		"coa-require-message-authenticator", cfg.CoARequireMessageAuthenticator)
}

func closeCoAListener() {
	if activeCoA != nil {
		if err := activeCoA.Close(); err != nil {
			logger().Warn("l2tp-auth-radius: CoA listener close failed", "error", err)
		}
		activeCoA = nil
	}
}

// coaResolveTimeout is the TOTAL wall-clock budget for resolving every hostname
// RADIUS server address when building the CoA source-address allow list. A
// single deadline is shared across all server lookups (not per-server), so the
// worst case is bounded regardless of how many hostname servers are configured.
// It must stay under the plugin's declared ApplyBudget (1s, register.go Run) so
// a dead resolver can never push OnConfigApply past the transaction deadline
// (see startup-resilience FIX 2). A var (not const) so tests can shrink it.
var coaResolveTimeout = 750 * time.Millisecond

// lookupIPAddr resolves a hostname to IP addresses. It is a test seam over
// net.Resolver.LookupIPAddr so unit tests can exercise the bounded-timeout and
// skip-on-failure behavior without real DNS. Production code leaves it at the
// real resolver.
var lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	var r net.Resolver
	return r.LookupIPAddr(ctx, host)
}

// serverIPs extracts the IP addresses from the configured RADIUS servers
// for CoA source address filtering. IP-literal addresses are used directly;
// hostname addresses are resolved under a single shared deadline
// (coaResolveTimeout) covering all of them, so total apply-path DNS work stays
// under the plugin's ApplyBudget even with several dead-resolver hostnames.
func serverIPs(servers []radius.Server) []net.IP {
	ctx, cancel := context.WithTimeout(context.Background(), coaResolveTimeout)
	defer cancel()
	var ips []net.IP
	for _, srv := range servers {
		host, _, err := net.SplitHostPort(srv.Address)
		if err != nil {
			host = srv.Address
		}
		if ip := net.ParseIP(host); ip != nil {
			ips = append(ips, ip)
			continue
		}
		ips = append(ips, resolveCoAHost(ctx, host)...)
	}
	return ips
}

// resolveCoAHost resolves a hostname RADIUS server address to IPs for the CoA
// source-address allow list under the caller's shared deadline. An unresolved
// (or timed-out) hostname is logged and skipped, so the allow list degrades to
// the resolvable subset and apply is never blocked on a dead resolver.
//
// That degradation is fail-closed at every size INCLUDING zero, which is a
// property of buildCoAServerPolicy and admitSource (coa.go) rather than of
// this function. Until 2026-08-31 this comment claimed fail-closed while the
// guard read an empty list as "allow every source", so an outage that left no
// hostname resolvable opened the CoA port instead of shutting it. The claim is
// true now because the guard was corrected, not because the wording was.
func resolveCoAHost(ctx context.Context, host string) []net.IP {
	addrs, err := lookupIPAddr(ctx, host)
	// refuse-by-default: guards serverIPs -- returning nil drops the unresolved host from the trusted set, and buildCoAServerPolicy fails closed when empty.
	if err != nil {
		logger().Warn("l2tp-auth-radius: CoA server hostname unresolved, skipping from source filter",
			"host", host, "error", err)
		return nil
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		ips = append(ips, a.IP)
	}
	return ips
}

// serverSecrets builds a map of server IP -> shared secret for per-source
// CoA/DM authenticator verification.
func serverSecrets(servers []radius.Server) map[string][]byte {
	secrets := make(map[string][]byte, len(servers))
	for _, srv := range servers {
		host, _, err := net.SplitHostPort(srv.Address)
		if err != nil {
			host = srv.Address
		}
		if ip := net.ParseIP(host); ip != nil {
			secrets[ip.String()] = srv.SharedKey
		}
	}
	return secrets
}
