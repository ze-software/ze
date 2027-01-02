// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: policy.go -- Policy compilation and source lookup
// Related: commit_check.go -- the registered checks that run after the source lists
// Related: commit_local_addr.go -- the address of this router that the session is connected to
// Related: commit_instance.go -- the network instance of the listener that accepted the session
// Related: regions.go -- Canonical winning regions for effective policy comparison

package sourceaccess

import (
	"context"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// CommitSurface names the transport surface that initiated a configuration
// commit. The zero value means the surface is unknown.
type CommitSurface uint8

const (
	// SurfaceUnspecified means no known commit surface was identified.
	SurfaceUnspecified CommitSurface = iota
	// SurfaceSSH is an SSH interactive, exec, or subsystem session.
	SurfaceSSH
	// SurfaceWeb is the HTTPS web interface (graphical editor, terminal, or upload).
	SurfaceWeb
	// SurfaceREST is the REST API transport.
	SurfaceREST
	// SurfaceGRPC is the gRPC API transport.
	SurfaceGRPC
	// SurfaceGNMI is the gNMI gRPC server.
	SurfaceGNMI
	// SurfaceMCP is the Model Context Protocol transport.
	SurfaceMCP
	// SurfaceLocalConsole is an in-process local console with no network socket.
	SurfaceLocalConsole
)

// String returns the human-readable surface name.
func (s CommitSurface) String() string {
	switch s {
	case SurfaceUnspecified:
		return "unknown"
	case SurfaceSSH:
		return audit.SSH
	case SurfaceWeb:
		return audit.Web
	case SurfaceREST:
		return audit.REST
	case SurfaceGRPC:
		return audit.GRPC
	case SurfaceGNMI:
		return audit.GNMI
	case SurfaceMCP:
		return audit.MCP
	case SurfaceLocalConsole:
		return "local-console"
	default:
		panic("BUG: sourceaccess: unknown CommitSurface")
	}
}

// SurfaceFromAudit maps a trusted audit surface string onto a CommitSurface.
// Unknown values, including empty and generic CLI/API labels, map to
// SurfaceUnspecified and never claim local-console exemption.
func SurfaceFromAudit(surface string) CommitSurface {
	switch surface {
	case audit.SSH:
		return SurfaceSSH
	case audit.Web:
		return SurfaceWeb
	case audit.REST:
		return SurfaceREST
	case audit.GRPC:
		return SurfaceGRPC
	case audit.GNMI:
		return SurfaceGNMI
	case audit.MCP:
		return SurfaceMCP
	default:
		return SurfaceUnspecified
	}
}

// CommitOrigin carries the trusted transport identity of the current commit
// request. Callers MUST populate it from the committing socket or positively
// verified local console, never from a client header, proxy header, or the
// editor session's original creator.
type CommitOrigin struct {
	Surface    CommitSurface
	Account    string
	RemoteAddr netip.Addr
	// LocalAddr is the address of this router that the session is connected to. It is
	// invalid when the transport cannot tell it.
	LocalAddr netip.Addr
	// RemotePort and LocalPort are the ports of the session at each end. Zero is one that the
	// transport did not tell, and a check then takes it for any port.
	RemotePort, LocalPort uint16
	// NetworkInstance is the named network instance of the accepting listener
	// (for example "mgmt"), or empty for the default instance. It MUST come
	// from the accepting listener, never inferred from LocalAddr because two
	// instances can hold the same address.
	NetworkInstance string
	LocalVerified   bool
	Confirmed       bool
	SupportsConfirm bool
	// Force authorizes proceeding past plugin "risk" verify warnings on a
	// remote commit. It is strictly separate from Confirmed: CheckCommitLockout
	// MUST ignore Force so direct management ACL and VRF lockouts remain
	// hard-gated on commit confirmed.
	Force bool
	// SessionRoute holds the optional hub-resolved egress route snapshot for
	// RemoteAddr, delivered to plugins during verify.
	SessionRoute *rpc.SessionRoute
}

// LocalCommitOrigin returns an origin for a positively verified local console
// or offline on-disk editor that has no network socket.
func LocalCommitOrigin() CommitOrigin {
	return CommitOrigin{
		Surface:       SurfaceLocalConsole,
		LocalVerified: true,
	}
}

// RemoteCommitOrigin builds a CommitOrigin for a network management surface
// from the authenticated account (or empty when no user account authenticated)
// and the committing connection's peer address. Missing or malformed peer
// addresses leave RemoteAddr invalid so the guard fails closed rather than
// bypassing lockout checks.
func RemoteCommitOrigin(surface CommitSurface, account, remoteAddr string, confirmed, supportsConfirm bool) CommitOrigin {
	return CommitOrigin{
		Surface:         surface,
		Account:         account,
		RemoteAddr:      parseRemoteAddr(remoteAddr),
		RemotePort:      parsePort(remoteAddr),
		Confirmed:       confirmed,
		SupportsConfirm: supportsConfirm,
	}
}

// WithConfirmed returns a copy of o with Confirmed set to confirmed.
func (o CommitOrigin) WithConfirmed(confirmed bool) CommitOrigin {
	o.Confirmed = confirmed
	return o
}

// WithSupportsConfirm returns a copy of o with SupportsConfirm set to supports.
func (o CommitOrigin) WithSupportsConfirm(supports bool) CommitOrigin {
	o.SupportsConfirm = supports
	return o
}

// WithForce returns a copy of o with Force set to force.
func (o CommitOrigin) WithForce(force bool) CommitOrigin {
	o.Force = force
	return o
}

// WithSessionRoute returns a copy of o with SessionRoute set to route.
func (o CommitOrigin) WithSessionRoute(route *rpc.SessionRoute) CommitOrigin {
	o.SessionRoute = route
	return o
}

// ToVerifyOrigin projects o into the plugin RPC VerifyOrigin wire payload.
func (o CommitOrigin) ToVerifyOrigin() *rpc.VerifyOrigin {
	vo := &rpc.VerifyOrigin{
		LocalVerified:   o.LocalVerified,
		Confirmed:       o.Confirmed && o.SupportsConfirm,
		SupportsConfirm: o.SupportsConfirm,
		Force:           o.Force,
	}
	if o.Surface != SurfaceUnspecified {
		vo.Surface = o.Surface.String()
	}
	if o.RemoteAddr.IsValid() {
		vo.RemoteAddr = o.RemoteAddr.String()
	}
	if o.LocalAddr.IsValid() {
		vo.LocalAddr = o.LocalAddr.String()
	}
	if o.NetworkInstance != "" {
		vo.NetworkInstance = o.NetworkInstance
	}
	if o.SessionRoute != nil {
		copied := *o.SessionRoute
		vo.SessionRoute = &copied
	}
	return vo
}

// ConfirmFix answers the fix line of a refusal that a confirmed commit gets past: the
// command to run in this session, or the sessions that have it when this one does not.
func (o CommitOrigin) ConfirmFix() string {
	if o.SupportsConfirm {
		return "run commit confirmed <seconds> to apply with automatic rollback"
	}
	return "apply this change with commit confirmed <seconds> from an SSH or web session"
}

// parseRemoteAddr extracts a normalized IP address from a trusted socket peer
// string (host:port, [ipv6]:port, or bare IP). IPv4-mapped IPv6 addresses are
// unmapped. An IPv6 zone is kept, because it names the interface of a
// link-local peer; the source lists are judged without it. Empty or malformed
// input returns the invalid zero netip.Addr.
func parseRemoteAddr(raw string) netip.Addr {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}
	}
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		return ap.Addr().Unmap()
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		addr, parseErr := netip.ParseAddr(host)
		if parseErr != nil {
			return netip.Addr{}
		}
		return addr.Unmap()
	}
	addr, err := netip.ParseAddr(raw)
	// refuse-by-default: guards CheckCommitLockout -- invalid zero netip.Addr fails closed so missing/malformed identity requires confirmation
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// parsePort extracts the port of a trusted socket address, and zero, the port that is not
// known (CommitOrigin.LocalPort), when it has none.
func parsePort(raw string) uint16 {
	pair, err := netip.ParseAddrPort(strings.TrimSpace(raw))
	// refuse-by-default: guards CommitOrigin.LocalPort -- zero is the port nobody knows, which a commit check takes for any port
	if err != nil {
		return 0
	}
	return pair.Port()
}

type commitOriginKey struct{}

// WithCommitOrigin attaches a trusted CommitOrigin to ctx.
func WithCommitOrigin(ctx context.Context, origin CommitOrigin) context.Context {
	return context.WithValue(ctx, commitOriginKey{}, origin)
}

// CommitOriginFromContext extracts a CommitOrigin attached by WithCommitOrigin.
func CommitOriginFromContext(ctx context.Context) (CommitOrigin, bool) {
	if ctx == nil {
		return CommitOrigin{}, false
	}
	origin, ok := ctx.Value(commitOriginKey{}).(CommitOrigin)
	return origin, ok
}

type managementSurfaceSpec struct {
	surface    CommitSurface
	name       string
	section    string
	configPath string
}

var managementSurfaces = []managementSurfaceSpec{
	{surface: SurfaceSSH, name: audit.SSH, section: "environment/ssh", configPath: "environment ssh"},
	{surface: SurfaceWeb, name: audit.Web, section: "environment/web", configPath: "environment web"},
	{surface: SurfaceREST, name: audit.REST, section: "environment/api-server/rest", configPath: "environment api-server rest"},
	{surface: SurfaceGRPC, name: audit.GRPC, section: "environment/api-server/grpc", configPath: "environment api-server grpc"},
	{surface: SurfaceGNMI, name: audit.GNMI, section: "environment/gnmi", configPath: "environment gnmi"},
	{surface: SurfaceMCP, name: audit.MCP, section: "environment/mcp", configPath: "environment mcp"},
}

func managementSurfaceSpecFor(surface CommitSurface) (managementSurfaceSpec, bool) {
	for _, spec := range managementSurfaces {
		if spec.surface == surface {
			return spec, true
		}
	}
	return managementSurfaceSpec{}, false
}

// CheckCommitLockout enforces Decision 5 / AC-19 before publication or
// persistence: a plain remote commit whose candidate configuration would refuse
// the committing session's own address is refused with an operator error.
// Confirmed commits (automatic rollback) and positively verified local console
// commits are permitted. Missing or malformed remote identity never bypasses
// the guard when the candidate changes management source access.
//
// A commit that the source lists permit is then judged by each registered
// CommitCheck.
func CheckCommitLockout(origin CommitOrigin, previous, candidate map[string]any) error {
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed && origin.SupportsConfirm {
		return nil
	}
	if err := checkSourceLists(origin, previous, candidate); err != nil {
		return err
	}
	return runCommitChecks(origin, previous, candidate)
}

// checkSourceLists refuses a candidate whose source lists refuse the committing
// session, or change its access while its address is unknown.
func checkSourceLists(origin CommitOrigin, previous, candidate map[string]any) error {
	spec, knownSurface := managementSurfaceSpecFor(origin.Surface)
	if knownSurface {
		if origin.RemoteAddr.IsValid() {
			return checkKnownRemoteSurface(spec, origin.RemoteAddr, origin.SupportsConfirm, candidate)
		}
		changed, err := surfacePolicyChanged(spec, previous, candidate)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		return missingIdentityRefusal(spec, origin.ConfirmFix())
	}

	var changedNames []string
	for _, ms := range managementSurfaces {
		changed, err := surfacePolicyChanged(ms, previous, candidate)
		if err != nil {
			return err
		}
		if changed {
			changedNames = append(changedNames, ms.name)
		}
	}
	if len(changedNames) == 0 {
		return nil
	}
	return unknownSurfaceRefusal(changedNames, origin.ConfirmFix())
}

func checkKnownRemoteSurface(spec managementSurfaceSpec, remote netip.Addr, supportsConfirm bool, candidate map[string]any) error {
	candPolicy, err := buildSurfacePolicy(spec, candidate)
	if err != nil {
		return err
	}
	src := remote.Unmap().WithZone("")
	disp := candPolicy.lookup(src)
	if disp == admitted {
		return nil
	}
	return lockoutRefusal(spec, src, disp == denied, supportsConfirm)
}

func buildSurfacePolicy(spec managementSurfaceSpec, root map[string]any) (*Policy, error) {
	policySec := configvalue.Section("policy", root)
	if policySec == nil {
		policySec = map[string]any{}
	}
	groups := policygroup.FromSection(policySec)
	var allow, deny []string
	if block := configvalue.Section(spec.section, root); block != nil {
		allow = Members(block, "allow-from")
		deny = Members(block, "deny-from")
	}
	return Build(spec.configPath, allow, deny, groups)
}

func surfacePolicyChanged(spec managementSurfaceSpec, previous, candidate map[string]any) (bool, error) {
	prevAllow, prevDeny := rawSurfaceLists(spec, previous)
	candAllow, candDeny := rawSurfaceLists(spec, candidate)
	if prevAllow == nil && prevDeny == nil && candAllow == nil && candDeny == nil {
		return false, nil
	}
	if sameRawSurfaceInputs(previous, candidate, prevAllow, prevDeny, candAllow, candDeny) {
		return false, nil
	}
	candPolicy, candErr := buildSurfacePolicy(spec, candidate)
	if candErr != nil {
		return true, candErr
	}
	return !previousPolicyMatches(spec, previous, candPolicy), nil
}

func sameRawSurfaceInputs(previous, candidate map[string]any, prevAllow, prevDeny, candAllow, candDeny []string) bool {
	if !sameOptionalList(prevAllow, candAllow) {
		return false
	}
	if !sameOptionalList(prevDeny, candDeny) {
		return false
	}
	return reflect.DeepEqual(configvalue.Section("policy", previous), configvalue.Section("policy", candidate))
}

func sameOptionalList(a, b []string) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return slices.Equal(a, b)
}

func previousPolicyMatches(spec managementSurfaceSpec, previous map[string]any, candPolicy *Policy) bool {
	prevPolicy, prevErr := buildSurfacePolicy(spec, previous)
	// refuse-by-default: guards CheckCommitLockout -- an unreadable previous policy does not match and requires confirmation
	if prevErr != nil {
		return false
	}
	prevRegions, prevOK := prevPolicy.Regions()
	// refuse-by-default: guards CheckCommitLockout -- unavailable previous regions do not match and require confirmation
	if !prevOK {
		return false
	}
	candRegions, candOK := candPolicy.Regions()
	// refuse-by-default: guards CheckCommitLockout -- unavailable candidate regions do not match and require confirmation
	if !candOK {
		return false
	}
	return sameEffectiveRegions(prevRegions, candRegions)
}

func rawSurfaceLists(spec managementSurfaceSpec, root map[string]any) (allow, deny []string) {
	block := configvalue.Section(spec.section, root)
	if block == nil {
		return nil, nil
	}
	return Members(block, "allow-from"), Members(block, "deny-from")
}

func sameEffectiveRegions(a, b RegionSet) bool {
	if a.AllowWritten != b.AllowWritten {
		return false
	}
	if !slices.Equal(a.IPv4.Allow, b.IPv4.Allow) {
		return false
	}
	if !slices.Equal(a.IPv4.Deny, b.IPv4.Deny) {
		return false
	}
	if !slices.Equal(a.IPv6.Allow, b.IPv6.Allow) {
		return false
	}
	return slices.Equal(a.IPv6.Deny, b.IPv6.Deny)
}

func lockoutRefusal(spec managementSurfaceSpec, src netip.Addr, isDenied, supportsConfirm bool) error {
	var problem textbuf.Buffer
	problem.Str("this commit would refuse your own address ").Str(src.String()).Str(" on ").Str(spec.name)

	var fix textbuf.Buffer
	if isDenied {
		fix.Str("remove ").Str(src.String()).Str(" from ").Str(spec.configPath).
			Str(" deny-from (or add ").Str(src.String()).Str(" to ").Str(spec.configPath).
			Str(" allow-from if covered by a wider deny prefix)")
	} else {
		fix.Str("add ").Str(src.String()).Str(" to ").Str(spec.configPath).Str(" allow-from")
	}
	if supportsConfirm {
		fix.Str(", or run commit confirmed <seconds> to apply with automatic rollback")
	} else {
		fix.Str(", or apply this change with commit confirmed <seconds> from an SSH or web session")
	}
	return opererr.New(
		problem.String(),
		"this session could not reconnect",
		fix.String(),
	)
}

func missingIdentityRefusal(spec managementSurfaceSpec, fix string) error {
	var problem textbuf.Buffer
	problem.Str("this commit changes ").Str(spec.configPath).
		Str(" source access without a valid remote address for this ").Str(spec.name).Str(" session")

	var why textbuf.Buffer
	why.Str("without your session address Ze cannot verify that this ").Str(spec.name).Str(" session can still reconnect")

	return opererr.New(problem.String(), why.String(), fix)
}

func unknownSurfaceRefusal(changed []string, fix string) error {
	var problem textbuf.Buffer
	problem.Str("this commit changes management source access (").Join(changed, ", ").
		Str(") without a known session surface")

	return opererr.New(
		problem.String(),
		"without the committing surface and remote address Ze cannot verify that this session can still reconnect",
		fix,
	)
}
