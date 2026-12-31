// Design: docs/architecture/pki/tls-listeners.md -- shared looking-glass endpoint verdict
// Related: loader_extract.go -- LGListenConfig, LGServerEndpoint, LGServerTLS
// Related: cmd/ze/hub/lg_transport.go -- hub start and reload consumer of PlanLGEndpoints
// Related: cmd/ze/hub/lg_doctor.go -- doctor consumer of PlanLGEndpoints

package config

import (
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Looking-glass auth-mode YANG enumeration values.
// enumeration: yang ze-hub-conf/environment/looking-glass/auth-mode
const (
	LGAuthModeOpen   = "open"
	LGAuthModeSecret = "secret"
	LGAuthModeUser   = "user"
)

// LGDefaultListen is the endpoint of a looking glass no config names an address
// for: the one extractServerList synthesizes for a block with no server entry.
const LGDefaultListen = "0.0.0.0:8443"

// Looking-glass listener diagnostic codes shared by validation, startup, reload,
// and doctor so every surface emits the exact same code for one verdict.
const (
	CodeDoctorLGListenUnreadable = "doctor-lg-listen-unreadable"
	CodeDoctorLGTLSUnservable    = "doctor-lg-tls-unservable"
	CodeDoctorLGPlainHTTP        = "doctor-lg-plain-http"
)

// CodedError pairs a diagnostic code with an underlying validation error so
// scoped tree validators retain their specific diagnostic code (such as
// config-lg-invalid or config-gnmi-invalid) across ValidateCustomSections and
// cmd_validate.go, where a refusal with no code gets config-plugin-verify.
type CodedError struct {
	Code string
	Err  error
}

// Error returns the underlying error text.
func (e *CodedError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

// Unwrap returns the underlying error so errors.As reaches *opererr.Error.
func (e *CodedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// LGAuthModeRequiresCredentials reports whether mode authenticates requests
// with a secret or user password and therefore requires TLS off loopback.
func LGAuthModeRequiresCredentials(mode string) bool {
	return mode == LGAuthModeSecret || mode == LGAuthModeUser
}

// LGStoreCapability aliases diagnostic.TargetStoreCapability so config
// validation, doctor, and hub share one definition of target self-signed
// storage availability.
type LGStoreCapability = diagnostic.TargetStoreCapability

const (
	LGStoreUnknown      LGStoreCapability = diagnostic.TargetStoreUnknown
	LGStorePresent      LGStoreCapability = diagnostic.TargetStorePresent
	LGStoreAbsent       LGStoreCapability = diagnostic.TargetStoreAbsent
	LGStoreInspectError LGStoreCapability = diagnostic.TargetStoreInspectError
)

// LGTargetCapability carries the target's ability to store a self-signed TLS
// certificate and any storage inspection error when Store is
// LGStoreInspectError.
type LGTargetCapability struct {
	Store      LGStoreCapability
	InspectErr error
}

// ValidationContext carries the target deployment capability for config
// validation. Its zero value is detached (LGStoreUnknown): explicit plaintext
// and other provable faults are refused while target-dependent inherited TLS
// produces an informational notice outside force-gated warnings.
type ValidationContext struct {
	target            validationTarget
	LGStore           LGStoreCapability
	LGStoreInspectErr error
	// ProbeLGStore, when non-nil and LGStore is LGStoreUnknown, is called
	// lazily only when an active looking-glass endpoint's verdict depends on
	// storage (used for local stdin validation against resolve.StoreDir("-")).
	ProbeLGStore func() LGTargetCapability
	// mcpSecret is the MCP secret the target daemon was started with on its
	// command line, empty when there is none or the target is no daemon.
	mcpSecret string
}

// DetachedValidationContext returns the detached context for backup editing,
// supplied edits, and artifact publication where no deployment target exists.
func DetachedValidationContext() ValidationContext {
	return ValidationContext{target: validationTargetDetached, LGStore: LGStoreUnknown}
}

// LocalFileValidationContext returns the local file launch context modeling
// `ze start <file>`, where openExplicitStore opens or creates a store.
func LocalFileValidationContext() ValidationContext {
	return ValidationContext{target: validationTargetLocal, LGStore: LGStorePresent}
}

// DaemonValidationContext returns the live daemon capability derived from its
// borrowed lifetime store (disk or memory store = present; nil = absent) and
// the MCP secret SetDaemonMCPSecret recorded for this process.
func DaemonValidationContext(hasStore bool) ValidationContext {
	vctx := ValidationContext{target: validationTargetDaemon, LGStore: LGStoreAbsent, mcpSecret: startMCPSecret()}
	if hasStore {
		vctx.LGStore = LGStorePresent
	}
	return vctx
}

// LocalStdinValidationContext returns a local stdin launch context that probes
// read-only storage lazily only when the verdict depends on storage.
func LocalStdinValidationContext(probe func() LGTargetCapability) ValidationContext {
	return ValidationContext{target: validationTargetLocal, LGStore: LGStoreUnknown, ProbeLGStore: probe}
}

// ResolveLGTarget resolves the target's self-signed storage capability, calling
// ProbeLGStore only when needsStore is true and LGStore is LGStoreUnknown.
func (c ValidationContext) ResolveLGTarget(needsStore bool) LGTargetCapability {
	if c.LGStore != LGStoreUnknown {
		return LGTargetCapability{Store: c.LGStore, InspectErr: c.LGStoreInspectErr}
	}
	if needsStore && c.ProbeLGStore != nil {
		return c.ProbeLGStore()
	}
	return LGTargetCapability{Store: LGStoreUnknown}
}

// CandidateCertResolver verifies whether certName resolves to a usable serving
// certificate+key pair in the candidate tree's `pki` section without reading
// or mutating the live installed PKI store.
type CandidateCertResolver func(tree *Tree, certName string) error

var lgCandidateCertResolver struct {
	sync.RWMutex
	fn CandidateCertResolver
}

// RegisterLGCandidateCertResolver installs the candidate PKI certificate
// resolver registered by internal/component/lg at init().
func RegisterLGCandidateCertResolver(fn CandidateCertResolver) {
	lgCandidateCertResolver.Lock()
	lgCandidateCertResolver.fn = fn
	lgCandidateCertResolver.Unlock()
}

// SnapshotLGCandidateCertResolverForTest saves and restores the candidate PKI
// certificate resolver for tests.
func SnapshotLGCandidateCertResolverForTest() func() {
	lgCandidateCertResolver.Lock()
	saved := lgCandidateCertResolver.fn
	lgCandidateCertResolver.Unlock()
	return func() {
		lgCandidateCertResolver.Lock()
		lgCandidateCertResolver.fn = saved
		lgCandidateCertResolver.Unlock()
	}
}

// ErrLGCandidateCertResolverUnavailable is returned when a candidate names a
// looking-glass certificate but no candidate PKI resolver is registered.
var ErrLGCandidateCertResolverUnavailable = errors.New("candidate PKI certificate checker is unavailable")

// CheckLGCandidateCertificate checks whether certName is presentable from
// tree's candidate `pki` section. Returns nil when certName is empty.
func CheckLGCandidateCertificate(tree *Tree, certName string) error {
	if certName == "" {
		return nil
	}
	lgCandidateCertResolver.RLock()
	fn := lgCandidateCertResolver.fn
	lgCandidateCertResolver.RUnlock()
	if fn == nil {
		return ErrLGCandidateCertResolverUnavailable
	}
	return fn(tree, certName)
}

// EffectiveLGConfig holds the resolved looking-glass configuration from a
// pruned tree plus process environment overrides.
type EffectiveLGConfig struct {
	Active      bool
	Servers     []LGServerEndpoint
	AuthMode    string
	Secret      string
	Certificate string
	AllowFrom   []string
	DenyFrom    []string
}

// ModeRefusals validates the effective authentication mode and companion secret
// leaf of an active looking glass.
func (e EffectiveLGConfig) ModeRefusals() []*opererr.Error {
	if !e.Active {
		return nil
	}
	return LGListenConfig{
		Servers:     e.Servers,
		AuthMode:    e.AuthMode,
		Secret:      e.Secret,
		Certificate: e.Certificate,
	}.ModeRefusals()
}

// ServersNeedStore reports whether any effective server endpoint depends on a
// self-signed certificate store (no named certificate and at least one server
// with Required or Inherited TLS).
func (e EffectiveLGConfig) ServersNeedStore() bool {
	if !e.Active {
		return false
	}
	if e.Certificate != "" {
		return false
	}
	for _, srv := range e.Servers {
		if srv.TLS != LGServerTLSOff {
			return true
		}
	}
	return false
}

// lgServersAskForTLS reports whether at least one server endpoint requests TLS.
func lgServersAskForTLS(servers []LGServerEndpoint) bool {
	for _, srv := range servers {
		if srv.TLS != LGServerTLSOff {
			return true
		}
	}
	return false
}

// ResolveEffectiveLG resolves the effective looking-glass configuration from a
// pruned config tree and process environment overrides:
//   - ze.looking-glass.listen selects parsed endpoints with Inherited TLS.
//   - Otherwise an enabled block supplies its server entries.
//   - ze.looking-glass.enabled starts a disabled block using ExtractLGSettings,
//     or starts the default 0.0.0.0:8443 when no block exists.
//   - Mode, secret, and certificate are read independently of enabled (env over
//     config). When active endpoints all say tls false, Certificate is cleared.
func ResolveEffectiveLG(tree *Tree) (EffectiveLGConfig, error) {
	settings, hasBlock := ExtractLGSettings(tree)

	out := EffectiveLGConfig{
		AuthMode:    env.Get("ze.looking-glass.auth-mode"),
		Secret:      env.Get("ze.looking-glass.secret"),
		Certificate: env.Get("ze.looking-glass.certificate"),
	}
	if hasBlock {
		if out.AuthMode == "" {
			out.AuthMode = settings.AuthMode
		}
		if out.Secret == "" {
			out.Secret = settings.Secret
		}
		if out.Certificate == "" {
			out.Certificate = settings.Certificate
		}
		out.AllowFrom = settings.AllowFrom
		out.DenyFrom = settings.DenyFrom
	}

	if listen := env.Get("ze.looking-glass.listen"); listen != "" {
		endpoints, err := ParseCompoundListen(listen)
		if err != nil {
			return EffectiveLGConfig{}, LGListenUnreadable(listen, err)
		}
		out.Active = true
		out.Servers = make([]LGServerEndpoint, 0, len(endpoints))
		for _, ep := range endpoints {
			out.Servers = append(out.Servers, LGServerEndpoint{Host: ep.IP, Port: itoaPort(ep.Port), TLS: LGServerTLSInherited})
		}
	} else if cfg, ok := ExtractLGConfig(tree); ok {
		out.Active = true
		out.Servers = cfg.Servers
	} else if env.IsEnabled("ze.looking-glass.enabled") {
		out.Active = true
		if hasBlock {
			out.Servers = settings.Servers
		} else {
			out.Servers = []LGServerEndpoint{{Host: "0.0.0.0", Port: "8443", TLS: LGServerTLSInherited}}
		}
	}

	if len(out.Servers) > 0 && !lgServersAskForTLS(out.Servers) {
		out.Certificate = ""
	}
	return out, nil
}

func itoaPort(port int) string {
	// ParseCompoundListen guarantees 1..65535.
	var buf [8]byte
	i := len(buf)
	for port > 0 {
		i--
		buf[i] = byte('0' + port%10)
		port /= 10
	}
	return string(buf[i:])
}

// LGEndpointPlanInput holds the inputs of the shared looking-glass endpoint
// verdict.
type LGEndpointPlanInput struct {
	AuthMode    string
	Servers     []LGServerEndpoint
	CertName    string
	CertProblem error
	Target      LGTargetCapability
}

// LGBinding is one servable looking-glass endpoint with its resolved protocol.
type LGBinding struct {
	Addr     string
	Instance string
	TLS      bool
}

// LGUnservable is one described endpoint that cannot be served, carrying both
// its diagnostic code (config-lg-invalid for credential plaintext exposure,
// doctor-lg-tls-unservable for certificate/store failures, or
// doctor-storage-unavailable for inspection errors) and its operator error.
type LGUnservable struct {
	Addr     string
	Instance string
	Code     string
	Problem  *opererr.Error
}

// LGEndpointNotice is a non-blocking informational finding for a detached
// candidate whose TLS serving depends on the future deployment target.
type LGEndpointNotice struct {
	Addr     string
	Code     string
	Severity diagnostic.Severity
	Problem  *opererr.Error
}

// LGTransportPlan is the shared verdict over every described looking-glass
// endpoint.
type LGTransportPlan struct {
	Bindings   []LGBinding
	Downgraded []string
	Unservable []LGUnservable
	Notices    []LGEndpointNotice
}

// ServesTLS reports whether at least one servable binding uses TLS.
func (p LGTransportPlan) ServesTLS() bool {
	for _, b := range p.Bindings {
		if b.TLS {
			return true
		}
	}
	return false
}

// Refusal returns the first unservable endpoint's operator error, or nil if
// every described endpoint is servable.
func (p LGTransportPlan) Refusal() error {
	if len(p.Unservable) == 0 {
		return nil
	}
	return p.Unservable[0].Problem
}

// PlanLGEndpoints decides the protocol, warning, informational notice, or
// refusal of each looking-glass server endpoint. Start, reload, validation,
// editor commit/verify, and doctor all consume this single verdict.
func PlanLGEndpoints(in LGEndpointPlanInput) LGTransportPlan {
	credMode := LGAuthModeRequiresCredentials(in.AuthMode)
	namedCert := in.CertName != ""
	namedUnpresentable := namedCert && in.CertProblem != nil
	hasStore := in.Target.Store == LGStorePresent
	storeUnknown := in.Target.Store == LGStoreUnknown
	storeInspectErr := in.Target.Store == LGStoreInspectError

	plan := LGTransportPlan{Bindings: make([]LGBinding, 0, len(in.Servers))}
	for _, srv := range in.Servers {
		addr := srv.Listen()
		inst := srv.Instance
		loopback := network.ListenAddrIsLoopback(addr)
		nonLoopbackCred := credMode && !loopback

		switch srv.TLS {
		case LGServerTLSOff:
			if nonLoopbackCred {
				plan.Unservable = append(plan.Unservable, LGUnservable{
					Addr:     addr,
					Instance: inst,
					Code:     diagnostic.CodeConfigLGInvalid,
					Problem:  LGPlaintextExposureRefusal(addr, in.AuthMode),
				})
				continue
			}
			plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: false})

		case LGServerTLSRequired:
			if namedCert {
				if namedUnpresentable {
					plan.Unservable = append(plan.Unservable, LGUnservable{
						Addr:     addr,
						Instance: inst,
						Code:     CodeDoctorLGTLSUnservable,
						Problem:  LGCertificateUnpresentable(addr, in.CertName, in.CertProblem),
					})
					continue
				}
				plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: true})
				continue
			}
			if hasStore {
				plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: true})
				continue
			}
			if storeInspectErr {
				plan.Unservable = append(plan.Unservable, LGUnservable{
					Addr:     addr,
					Instance: inst,
					Code:     diagnostic.CodeDoctorStorageUnavailable,
					Problem:  LGStoreInspectFailureRefusal(addr, in.Target.InspectErr),
				})
				continue
			}
			if storeUnknown {
				plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: true})
				plan.Notices = append(plan.Notices, LGEndpointNotice{
					Addr:     addr,
					Code:     diagnostic.CodeConfigLGInvalid,
					Severity: diagnostic.SeverityInfo,
					Problem:  LGDetachedInheritedTLSNotice(addr, in.AuthMode),
				})
				continue
			}
			plan.Unservable = append(plan.Unservable, LGUnservable{
				Addr:     addr,
				Instance: inst,
				Code:     CodeDoctorLGTLSUnservable,
				Problem:  LGTLSNeedsCertificate(addr, !nonLoopbackCred),
			})

		case LGServerTLSInherited:
			if namedCert {
				if namedUnpresentable {
					plan.Unservable = append(plan.Unservable, LGUnservable{
						Addr:     addr,
						Instance: inst,
						Code:     CodeDoctorLGTLSUnservable,
						Problem:  LGCertificateUnpresentable(addr, in.CertName, in.CertProblem),
					})
					continue
				}
				plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: true})
				continue
			}
			if hasStore {
				plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: true})
				continue
			}
			if storeInspectErr {
				plan.Unservable = append(plan.Unservable, LGUnservable{
					Addr:     addr,
					Instance: inst,
					Code:     diagnostic.CodeDoctorStorageUnavailable,
					Problem:  LGStoreInspectFailureRefusal(addr, in.Target.InspectErr),
				})
				continue
			}
			if storeUnknown {
				plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: true})
				if nonLoopbackCred {
					plan.Notices = append(plan.Notices, LGEndpointNotice{
						Addr:     addr,
						Code:     diagnostic.CodeConfigLGInvalid,
						Severity: diagnostic.SeverityInfo,
						Problem:  LGDetachedInheritedTLSNotice(addr, in.AuthMode),
					})
				}
				continue
			}
			// LGStoreAbsent: credential modes off loopback refuse HTTP fallback;
			// open mode and loopback keep the existing warned HTTP downgrade.
			if nonLoopbackCred {
				plan.Unservable = append(plan.Unservable, LGUnservable{
					Addr:     addr,
					Instance: inst,
					Code:     diagnostic.CodeConfigLGInvalid,
					Problem:  LGInheritedNoStoreExposureRefusal(addr, in.AuthMode),
				})
				continue
			}
			plan.Downgraded = append(plan.Downgraded, addr)
			plan.Bindings = append(plan.Bindings, LGBinding{Addr: addr, Instance: inst, TLS: false})

		case LGServerTLSUnspecified:
			panic("BUG: looking-glass listener " + addr + " built with no tls state")
		}
	}
	return plan
}

// ValidateLGEndpoints evaluates an active looking glass against vctx and
// returns error diagnostics for mode/secret refusals (when includeModeRefusals
// is true) and credential-mode endpoint TLS refusals, plus informational
// notices for detached target-dependent inherited TLS.
//
// In open mode, named-certificate usability (such as a missing private key)
// and store availability stay with `ze doctor` and runtime endpoint planning
// so schema-valid open looking-glass configs keep their existing contract.
func ValidateLGEndpoints(tree *Tree, vctx ValidationContext, includeModeRefusals bool) []diagnostic.Diagnostic {
	eff, err := ResolveEffectiveLG(tree)
	if err != nil {
		return []diagnostic.Diagnostic{operErrDiagnostic(CodeDoctorLGListenUnreadable, diagnostic.SeverityError, err)}
	}
	if !eff.Active {
		return nil
	}

	var diags []diagnostic.Diagnostic
	if includeModeRefusals {
		for _, refusal := range eff.ModeRefusals() {
			diags = append(diags, operErrDiagnostic(diagnostic.CodeConfigLGInvalid, diagnostic.SeverityError, refusal))
		}
	}
	if !LGAuthModeRequiresCredentials(eff.AuthMode) {
		return diags
	}

	var certProblem error
	if eff.Certificate != "" {
		certProblem = CheckLGCandidateCertificate(tree, eff.Certificate)
	}
	target := vctx.ResolveLGTarget(eff.ServersNeedStore())
	plan := PlanLGEndpoints(LGEndpointPlanInput{
		AuthMode:    eff.AuthMode,
		Servers:     eff.Servers,
		CertName:    eff.Certificate,
		CertProblem: certProblem,
		Target:      target,
	})
	for _, down := range plan.Unservable {
		diags = append(diags, operErrDiagnostic(down.Code, diagnostic.SeverityError, down.Problem))
	}
	for _, notice := range plan.Notices {
		diags = append(diags, operErrDiagnostic(notice.Code, notice.Severity, notice.Problem))
	}
	return diags
}

func operErrDiagnostic(code string, severity diagnostic.Severity, err error) diagnostic.Diagnostic {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		d := diagnostic.Diagnostic{
			Code:     code,
			Severity: severity,
			Message:  opErr.Problem(),
			Help:     opErr.Why(),
			Fix:      opErr.Fix(),
		}
		if cause := opErr.Unwrap(); cause != nil {
			d.Actual = cause.Error()
		}
		return d
	}
	return diagnostic.Diagnostic{
		Code:     code,
		Severity: severity,
		Message:  err.Error(),
		Fix:      "ze config validate",
	}
}

// LGListenUnreadable is the refusal of a ze.looking-glass.listen value that
// does not parse: the looking glass cannot tell which addresses to bind.
func LGListenUnreadable(listen string, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"The environment variable ze.looking-glass.listen holds "+listen+", which is not a list of listen endpoints.",
		"The looking glass binds the addresses this variable names, so it cannot start or move its listeners",
		"Set ze.looking-glass.listen to endpoints such as 0.0.0.0:8443, or unset it and name the addresses in `environment looking-glass server`.",
	)
}

// LGTLSNeedsCertificate is the operator error of a server entry whose operator
// wrote `tls true` on a daemon that has no certificate to present there.
func LGTLSNeedsCertificate(addr string, allowHTTPFix bool) *opererr.Error {
	fix := "Name a pki certificate in `environment looking-glass certificate`, or run `ze init` and restart ze."
	if allowHTTPFix {
		fix = "Name a pki certificate in `environment looking-glass certificate`, or run `ze init` and restart ze, or write `tls false` in that server entry to serve HTTP."
	}
	return opererr.New(
		"The looking glass server "+addr+" cannot serve TLS.",
		"Its entry says `tls true`, no certificate is named, and the self-signed certificate is kept in the database store, which this daemon runs without.",
		fix,
	)
}

// LGCertificateUnpresentable is the operator error of a server entry that asks
// for TLS while the certificate the looking glass names cannot be presented.
func LGCertificateUnpresentable(addr, certName string, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"The looking glass server "+addr+" cannot serve TLS: the certificate "+certName+" cannot be presented.",
		"`environment looking-glass certificate` names it, and ze never serves a self-signed certificate or plain HTTP in place of a named certificate",
		"Define it with `edit pki certificate "+certName+"`, or delete `environment looking-glass certificate`, then restart ze.",
	)
}

// LGDowngradeWarning is the warning of a listener whose entry left tls unset
// and that serves HTTP for want of a certificate in open mode or on loopback.
func LGDowngradeWarning(addr string) *opererr.Error {
	return opererr.New(
		"The looking glass server "+addr+" serves plain HTTP: its tls leaf is unset and TLS has no certificate to present.",
		"No certificate is named, and the self-signed certificate is kept in the database store, which this daemon runs without.",
		"Run `ze init` and restart ze to serve HTTPS, or write `tls false` in that server entry to serve HTTP on purpose.",
	)
}

// LGPlaintextExposureRefusal is the AC-21 refusal for an explicit `tls false`
// non-loopback looking-glass server in a credential-bearing auth-mode.
func LGPlaintextExposureRefusal(addr, authMode string) *opererr.Error {
	return opererr.New(
		"The looking glass server "+addr+" cannot serve plain HTTP in auth-mode "+authMode+".",
		"Credentials must not cross a non-loopback network in clear text (`tls false` is permitted only in auth-mode open or on loopback addresses).",
		"Remove `tls false` on that server entry, bind it to 127.0.0.1/::1, or set `environment looking-glass auth-mode open`.",
	)
}

// LGInheritedNoStoreExposureRefusal is the AC-21 refusal for an unset `tls`
// non-loopback looking-glass server in a credential-bearing auth-mode when no
// certificate is named and the target runs without a database store.
func LGInheritedNoStoreExposureRefusal(addr, authMode string) *opererr.Error {
	return opererr.New(
		"The looking glass server "+addr+" cannot serve TLS in auth-mode "+authMode+" without a certificate or database store.",
		"Its tls leaf is unset, no certificate is named, and this target runs without a database store to hold a self-signed pair; plain HTTP fallback is refused for non-loopback credential modes.",
		"Name a pki certificate in `environment looking-glass certificate`, run `ze init` to create a database store, or bind it to 127.0.0.1/::1.",
	)
}

// LGStoreInspectFailureRefusal reports that local storage could not be
// inspected when a looking-glass TLS verdict depended on it.
func LGStoreInspectFailureRefusal(addr string, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"The looking glass server "+addr+" TLS availability could not be verified: local config storage could not be inspected.",
		"The endpoint relies on the target database store for a self-signed certificate and inspecting that store failed",
		"Check permissions on the config directory or name a pki certificate in `environment looking-glass certificate`.",
	)
}

// LGDetachedInheritedTLSNotice is the informational finding emitted in a
// detached validation context (backup/artifact) when inherited TLS on a
// non-loopback credential-mode endpoint depends on the deployment target.
func LGDetachedInheritedTLSNotice(addr, authMode string) *opererr.Error {
	return opererr.New(
		"The looking glass server "+addr+" requires a database store or named certificate at deployment.",
		"In auth-mode "+authMode+", non-loopback endpoints with no named certificate rely on the target's database store to serve TLS and cannot fall back to plain HTTP.",
		"Ensure the target daemon has a database store (run `ze init`) or set `environment looking-glass certificate <name>`.",
	)
}
