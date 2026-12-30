// Design: docs/architecture/pki/tls-listeners.md -- each looking-glass entry chooses HTTPS or HTTP, one rule for start and reload
//
// Always on, although the looking glass itself is tagged (ze_lg). The start
// path (service_lg.go) and the reload path (listener_migrate.go, main_reload.go)
// both ask this file which listeners a config describes and which protocol each
// one serves, so a restart and a reload cannot disagree about one config.
//
// Related: service_lg.go -- startLGService applies the plan at start
// Related: listener_migrate.go -- updateLGTransport applies it at reload
// Related: service_tls.go -- listenerTLSMaterial, the certificate a TLS entry presents

package hub

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// lgDefaultListen is the endpoint of a looking glass no config names an address
// for: the one extractServerList synthesizes for a block with no server entry.
const lgDefaultListen = zeconfig.LGDefaultListen

// lgListener is one looking-glass listener a config describes: the endpoint it
// binds (address and network instance), and what its server entry says about TLS.
type lgListener struct {
	addr     string
	endpoint vrfnet.Endpoint
	tls      zeconfig.LGServerTLS
}

func (l lgListener) ep() (vrfnet.Endpoint, bool) {
	if l.endpoint.Validate() == nil {
		return l.endpoint, true
	}
	ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), l.addr)
	if err != nil {
		return vrfnet.Endpoint{}, false
	}
	return ep, true
}

// lgListenerConfig is what one config asks of the looking-glass listeners: the
// listeners, authentication mode, shared secret, and the certificate the TLS
// ones present. An empty certName is the self-signed pair, as it is for
// listenerTLSMaterial.
type lgListenerConfig struct {
	// listeners is empty when the config starts no looking glass. A running
	// one then keeps its listeners and their protocol.
	listeners    []lgListener
	certName     string
	authMode     string
	secret       string
	sourceAccess *sourceaccess.Policy
}

// lgListenerConfigFrom reads what tree asks of the looking-glass listeners: the
// addresses through resolveServiceListeners, and the authentication mode, the
// secret and the certificate name through zeconfig.ResolveEffectiveLG, which
// ranks each ze.looking-glass variable above its leaf. The startup path and the
// reload path both call it, and so does the read of the running config a
// rollback returns to (runningListenerCertificates).
//
// An empty authMode is the operator's omission and is never filled in: there is
// no default mode, and the start refuses the looking glass over it (ModeRefusals).
func lgListenerConfigFrom(tree *zeconfig.Tree) (lgListenerConfig, error) {
	endpoints, err := resolveServiceListeners(svcLG, tree, listenerResolveInputs{
		Logger: slogutil.Logger("lg.server"),
	})
	if err != nil {
		return lgListenerConfig{}, err
	}
	effective, err := zeconfig.ResolveEffectiveLG(tree)
	if err != nil {
		return lgListenerConfig{}, err
	}
	// An absent block has no server entries, so the zero settings are right.
	settings, _ := zeconfig.ExtractLGSettings(tree)
	// When ze.looking-glass.listen overrides the configured server entries (0 or
	// 1 distinct configured instance), the resulting endpoints come from the env
	// variable rather than any server entry, so they take the default TLS leaf
	// (LGServerTLSInherited) rather than inheriting a server entry's tls setting.
	configuredForTLS := settings.Servers
	if strings.TrimSpace(env.Get("ze.looking-glass.listen")) != "" && lgDistinctInstanceCount(settings.Servers) <= 1 {
		configuredForTLS = nil
	}
	listeners := lgListenersFromResolved(endpoints, configuredForTLS)
	// Listeners that all say `tls false` present no certificate, so the name is
	// inert. Judge it on the listeners resolved here: they differ from the
	// servers of ResolveEffectiveLG when the listen variable is ignored.
	certName := effective.Certificate
	if len(listeners) > 0 && !lgAsksForTLS(listeners) {
		certName = ""
	}
	return lgListenerConfig{
		listeners: listeners,
		certName:  certName,
		authMode:  effective.AuthMode,
		secret:    effective.Secret,
	}, nil
}

func lgDistinctInstanceCount(servers []zeconfig.LGServerEndpoint) int {
	seen := make(map[string]struct{}, len(servers))
	for _, srv := range servers {
		inst := srv.Instance
		if inst == "" {
			inst = networkinstance.DefaultName
		}
		seen[inst] = struct{}{}
	}
	return len(seen)
}

func lgListenersFromResolved(endpoints []vrfnet.Endpoint, configured []zeconfig.LGServerEndpoint) []lgListener {
	if len(endpoints) == 0 {
		return nil
	}
	tlsByEndpoint := make(map[vrfnet.Endpoint]zeconfig.LGServerTLS, len(configured))
	for _, srv := range configured {
		if ep, err := srv.Endpoint(); err == nil {
			tlsByEndpoint[ep] = srv.TLS
		}
	}
	listeners := make([]lgListener, 0, len(endpoints))
	for _, ep := range endpoints {
		tlsMode := zeconfig.LGServerTLSInherited
		if configuredTLS, ok := tlsByEndpoint[ep]; ok {
			tlsMode = configuredTLS
		}
		listeners = append(listeners, lgListener{addr: ep.Address(), endpoint: ep, tls: tlsMode})
	}
	return listeners
}

// resolveLGListeners returns the effective looking-glass listeners of tree.
func resolveLGListeners(tree *zeconfig.Tree) ([]lgListener, error) {
	cfg, err := lgListenerConfigFrom(tree)
	if err != nil {
		return nil, err
	}
	return cfg.listeners, nil
}

// lgListenersOf lowers the server entries of a looking-glass block to listeners.
func lgListenersOf(servers []zeconfig.LGServerEndpoint) []lgListener {
	if len(servers) == 0 {
		return nil
	}
	listeners := make([]lgListener, 0, len(servers))
	for _, server := range servers {
		ep, _ := server.Endpoint()
		listeners = append(listeners, lgListener{addr: server.Listen(), endpoint: ep, tls: server.TLS})
	}
	return listeners
}

// lgEndpointsOf lifts hub lgListener values back to zeconfig.LGServerEndpoint
// so PlanLGEndpoints runs over one canonical type.
func lgEndpointsOf(listeners []lgListener) []zeconfig.LGServerEndpoint {
	out := make([]zeconfig.LGServerEndpoint, 0, len(listeners))
	for _, listener := range listeners {
		se := lgAddrToServerEndpoint(listener.addr)
		if ep, ok := listener.ep(); ok {
			se.Instance = ep.Device()
		}
		out = append(out, zeconfig.LGServerEndpoint{
			ServerEndpoint: se,
			TLS:            listener.tls,
		})
	}
	return out
}

func lgAddrToServerEndpoint(addr string) zeconfig.ServerEndpoint {
	if host, port, err := net.SplitHostPort(addr); err == nil {
		return zeconfig.ServerEndpoint{Host: host, Port: port}
	}
	return zeconfig.ServerEndpoint{Host: addr}
}

// lgListenerAddrs returns the addresses of listeners, in order.
func lgListenerAddrs(listeners []lgListener) []string {
	addrs := make([]string, 0, len(listeners))
	for _, listener := range listeners {
		addrs = append(addrs, listener.addr)
	}
	return addrs
}

// lgAsksForTLS reports whether one listener's entry asks for TLS: every entry
// but one whose operator wrote `tls false`.
func lgAsksForTLS(listeners []lgListener) bool {
	for _, listener := range listeners {
		if listener.tls != zeconfig.LGServerTLSOff {
			return true
		}
	}
	return false
}

// lgBinding is one listener with the protocol the plan gives it.
type lgBinding struct {
	addr     string
	endpoint vrfnet.Endpoint
	tls      bool
}

func (b lgBinding) ep() (vrfnet.Endpoint, bool) {
	if b.endpoint.Validate() == nil {
		return b.endpoint, true
	}
	ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), b.addr)
	if err != nil {
		return vrfnet.Endpoint{}, false
	}
	return ep, true
}

// lgUnservable is one described listener this daemon cannot serve, with the
// diagnostic code and operator error that say why and how to fix it.
type lgUnservable struct {
	addr    string
	code    string
	problem *opererr.Error
}

// lgTransportPlan is what this daemon does with each described listener: the
// protocol of the ones it serves, the ones that serve HTTP only because TLS has
// nothing to present, and the ones it cannot serve at all.
type lgTransportPlan struct {
	// bindings holds the listeners that are served, in the order of the config.
	bindings []lgBinding
	// downgraded holds the addresses whose entry left tls unset and that serve
	// HTTP for want of a certificate. Each one owes the operator a warning.
	downgraded []string
	// unservable holds the listeners that cannot be served (AC-21 plaintext
	// exposure in credential mode or missing/unusable TLS certificate). A start
	// leaves each one down and serves the others; a reload is refused over the
	// first (refusal).
	unservable []lgUnservable
}

// servesTLS reports whether one binding of the plan serves TLS, which is when
// the looking glass needs a certificate.
func (p lgTransportPlan) servesTLS() bool {
	for _, binding := range p.bindings {
		if binding.tls {
			return true
		}
	}
	return false
}

// tlsByAddr returns the plan keyed by Endpoint.String (address alone in the
// default instance, "<addr> in network instance <name>" in a named instance),
// the form the running looking glass takes it in (lgTransportUpdatable).
func (p lgTransportPlan) tlsByAddr() map[string]bool {
	out := make(map[string]bool, len(p.bindings))
	for _, binding := range p.bindings {
		key := binding.addr
		if ep, ok := binding.ep(); ok {
			key = ep.String()
		}
		out[key] = binding.tls
	}
	return out
}

// refusal answers the operator error of the first listener the plan cannot
// serve, which is what refuses a reload. It answers nil when every described
// listener is served.
func (p lgTransportPlan) refusal() error {
	if len(p.unservable) == 0 {
		return nil
	}
	return p.unservable[0].problem
}

// planLGEndpoints decides what this daemon does with every listener a config
// describes by delegating to zeconfig.PlanLGEndpoints, the single shared
// verdict consumed by start, reload, validation, and doctor.
func planLGEndpoints(authMode string, listeners []lgListener, certName string, certProblem error, hasStore bool) lgTransportPlan {
	target := zeconfig.LGTargetCapability{Store: zeconfig.LGStoreAbsent}
	if hasStore {
		target.Store = zeconfig.LGStorePresent
	}
	shared := zeconfig.PlanLGEndpoints(zeconfig.LGEndpointPlanInput{
		AuthMode:    authMode,
		Servers:     lgEndpointsOf(listeners),
		CertName:    certName,
		CertProblem: certProblem,
		Target:      target,
	})
	plan := lgTransportPlan{
		bindings:   make([]lgBinding, 0, len(shared.Bindings)),
		downgraded: shared.Downgraded,
		unservable: make([]lgUnservable, 0, len(shared.Unservable)),
	}
	for _, b := range shared.Bindings {
		scope := networkinstance.DefaultScope()
		if b.Instance != "" {
			if named, err := networkinstance.NamedScope(b.Instance); err == nil {
				scope = named
			}
		}
		ep, _ := vrfnet.NewEndpoint(scope, b.Addr)
		plan.bindings = append(plan.bindings, lgBinding{addr: b.Addr, endpoint: ep, tls: b.TLS})
	}
	for _, u := range shared.Unservable {
		plan.unservable = append(plan.unservable, lgUnservable{addr: u.Addr, code: u.Code, problem: u.Problem})
	}
	return plan
}

// planLGTransports is planLGEndpoints for a config that must be served whole,
// which is what a reload asks: it answers the plan when every described
// listener is served, and the refusal of the first one that is not, with no
// plan.
func planLGTransports(authMode string, listeners []lgListener, certName string, certProblem error, hasStore bool) (lgTransportPlan, error) {
	plan := planLGEndpoints(authMode, listeners, certName, certProblem, hasStore)
	if refusal := plan.refusal(); refusal != nil {
		return lgTransportPlan{}, refusal
	}
	return plan, nil
}

// lgCertificateProblem answers why the looking glass cannot present the
// certificate certName names, resolved against the installed pki store as the
// listener resolves it. It answers nil when the name resolves, and for an empty
// name, which is the self-signed pair and names nothing to resolve.
func lgCertificateProblem(certName string) error {
	if certName == "" {
		return nil
	}
	_, _, err := zepki.ServerTLSMaterial(certName)
	return err
}

// lgCandidateCertificateProblem checks certName against an explicit parsed
// candidate PKI config without reading or mutating the installed live PKI
// store.
func lgCandidateCertificateProblem(cfg *zepki.PKIConfig, certName string) error {
	if certName == "" {
		return nil
	}
	_, _, err := zepki.ServerTLSMaterialFrom(cfg, certName)
	return err
}

// lgTLSNeedsCertificate is the operator error of a server entry whose operator
// wrote `tls true` on a daemon that has no certificate to present there.
func lgTLSNeedsCertificate(addr string) *opererr.Error {
	return zeconfig.LGTLSNeedsCertificate(addr, true)
}

// reportLGNotStarted tells the operator that a start runs without the looking
// glass because the addresses it binds cannot be read (zeconfig.LGListenUnreadable): an
// error line on log under the doctor code `ze doctor` reports the value with,
// and the same text on console.
func reportLGNotStarted(log *slog.Logger, console io.Writer, cause error) {
	const effect = "the looking glass is not started; ze and its other services keep running"
	log.Error("The looking glass cannot read the addresses it binds.",
		"code", codeDoctorLGListenUnreadable, "effect", effect, "error", cause)
	var line textbuf.Buffer
	line.Str("error: ").Str(effect).Str(": ").Err(cause).Byte('\n')
	if _, err := console.Write(line.Bytes()); err != nil {
		log.Warn("the looking glass report could not be written to the terminal",
			"code", codeDoctorLGListenUnreadable, "error", err)
	}
}

// lgServerDownEffect is what a start does with a listener it cannot serve. The
// log line and the terminal line both carry it, so the operator reads that ze
// itself is running.
const lgServerDownEffect = "this looking glass server is not started; ze and its other services keep running"

// reportLGServerDown tells the operator that a start left one looking-glass
// listener down: an error line on log under the endpoint refusal's own
// diagnostic code (config-lg-invalid for AC-21 credential plaintext exposure,
// doctor-lg-tls-unservable for certificate/store failures), and the same text
// on console.
func reportLGServerDown(log *slog.Logger, console io.Writer, down lgUnservable) {
	ctx := context.Background()
	switch down.code {
	case diagnostic.CodeConfigLGInvalid:
		log.LogAttrs(ctx, slog.LevelError, down.problem.Problem(),
			down.problem.LogAttrs(slog.String("code", diagnostic.CodeConfigLGInvalid),
				slog.String("address", down.addr), slog.String("effect", lgServerDownEffect))...)
	case diagnostic.CodeDoctorStorageUnavailable:
		log.LogAttrs(ctx, slog.LevelError, down.problem.Problem(),
			down.problem.LogAttrs(slog.String("code", diagnostic.CodeDoctorStorageUnavailable),
				slog.String("address", down.addr), slog.String("effect", lgServerDownEffect))...)
	default:
		log.LogAttrs(ctx, slog.LevelError, down.problem.Problem(),
			down.problem.LogAttrs(slog.String("code", codeDoctorLGTLSUnservable),
				slog.String("address", down.addr), slog.String("effect", lgServerDownEffect))...)
	}
	var line textbuf.Buffer
	line.Str("error: ").Str(lgServerDownEffect).Str(": ").Str(down.problem.Error()).Byte('\n')
	if _, err := console.Write(line.Bytes()); err != nil {
		switch down.code {
		case diagnostic.CodeConfigLGInvalid:
			log.Warn("the looking glass report could not be written to the terminal",
				"code", diagnostic.CodeConfigLGInvalid, "address", down.addr, "error", err)
		case diagnostic.CodeDoctorStorageUnavailable:
			log.Warn("the looking glass report could not be written to the terminal",
				"code", diagnostic.CodeDoctorStorageUnavailable, "address", down.addr, "error", err)
		default:
			log.Warn("the looking glass report could not be written to the terminal",
				"code", codeDoctorLGTLSUnservable, "address", down.addr, "error", err)
		}
	}
}

// lgDowngradeWarning is the warning of a listener whose entry left tls unset
// and that serves HTTP for want of a certificate (lgTransportPlan.downgraded).
// The start path prints it, the reload path logs it, and `ze doctor` reports
// it (lg_doctor.go), so the three say the same thing.
func lgDowngradeWarning(addr string) *opererr.Error {
	return zeconfig.LGDowngradeWarning(addr)
}
