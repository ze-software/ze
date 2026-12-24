// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS admin authenticator
// Overview: config.go -- ExtractedConfig this authenticator consumes
// Related: aaa.go -- backend Build that constructs this authenticator
// RFC: standards/rfc/short/rfc2865.md -- Access-Request/Accept/Reject, User-Password (5.2)

// radiusAuthenticator bridges the RADIUS client to aaa.Authenticator for
// operator/admin login (SSH, web, gNMI, looking glass). It is entirely distinct from the L2TP
// subscriber RADIUS path and shares only the transport-level radius.Client.
package radius

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// serviceTypeLogin is RFC 2865 Section 5.6 Login-User: the Service-Type an
	// operator logging in to a device advertises. Defined here rather than in
	// the shared dict.go (used by the L2TP subscriber path) so the admin
	// backend's changes stay self-contained.
	serviceTypeLogin = 1

	minAuthBudget = 5 * time.Second
	maxAuthBudget = 2 * time.Minute
)

// The chain finds AuthenticateWith by a type assertion. Without this line, a
// changed signature would still compile, and every login would ask servers that
// are down.
var _ aaa.ServerAuthenticator = (*radiusAuthenticator)(nil)

// radiusAuthenticator implements aaa.ServerAuthenticator using a RADIUS client.
type radiusAuthenticator struct {
	client          *Client
	nasID           string
	profileAttr     uint8
	defaultProfiles []string
	loginSet        string
	method          AuthMethod
	budget          time.Duration
	logger          *slog.Logger
	// random supplies the CHAP challenge and identifier. It is always
	// crypto/rand.Reader outside tests, which set it to force the
	// generation failure the credential branch must fail closed on.
	random io.Reader
}

// newRadiusAuthenticator builds an authenticator from the extracted config.
// nasID identifies this device to the RADIUS server (RFC 2865 Section 4.1).
func newRadiusAuthenticator(client *Client, cfg ExtractedConfig, nasID string, logger *slog.Logger) *radiusAuthenticator {
	if logger == nil {
		logger = slog.Default()
	}
	profileAttr := cfg.ProfileAttr
	if profileAttr == 0 {
		profileAttr = AttrFilterID
	}
	return &radiusAuthenticator{
		client:          client,
		nasID:           nasID,
		profileAttr:     profileAttr,
		defaultProfiles: cfg.DefaultProfiles,
		loginSet:        cfg.LoginSet,
		method:          cfg.AuthMethod,
		budget:          authBudget(cfg),
		logger:          logger,
		random:          rand.Reader,
	}
}

// authBudget bounds the total time one login spends talking to RADIUS before
// the AAA chain falls through to the next backend (local). For a normal config
// it is large enough to let the client exhaust its configured retransmits
// against every server, but always capped so a slow or unreachable server can
// never hang a login (R-5): an exceeded budget surfaces as an infra error,
// never a rejection. Edge case: retries=0 (valid per YANG) yields the 5s floor
// here while NewClient coerces Retries 0->3 (client.go), so the context may
// cancel mid-retransmit -- still fail-safe (faster fallthrough to local).
func authBudget(cfg ExtractedConfig) time.Duration {
	perServer := cfg.Timeout << uint(cfg.Retries) // upper-bounds the backoff sum
	servers := max(len(cfg.Servers), 1)
	budget := perServer*time.Duration(servers) + time.Second
	if budget < minAuthBudget {
		return minAuthBudget
	}
	if budget > maxAuthBudget {
		return maxAuthBudget
	}
	return budget
}

// Authenticate authenticates against the configured RADIUS servers with the
// credential the auth-method leaf selects: PAP (RFC 2865 User-Password,
// Section 5.2), CHAP (CHAP-Password and CHAP-Challenge, Sections 5.3 and 5.40),
// or EAP inside EAP-Message attributes (RFC 3579 Section 3.1), where ze answers
// as the EAP peer with the password the operator typed.
//
// Returns:
//   - (success, nil) on Access-Accept, Profiles mapped from the reply
//   - (zero, ErrAuthRejected) on Access-Reject so the chain stops
//   - (zero, ErrAuthRejected) on an Access-Accept that resolves to no profile
//     names: the reply carried none, or reserved ones only, and no default is
//     configured
//   - (zero, ErrAuthRejected) on an Access-Accept, or an Access-Challenge of an
//     EAP login, with an attribute whose length its RFC does not allow
//   - (zero, ErrAuthRejected) on a PAP password longer than MaxUserPasswordLen,
//     with no request sent
//   - (zero, other error) on timeout/socket/unexpected-code, on a CHAP
//     challenge that could not be generated, or on an EAP conversation that hit
//     its round cap or could not be continued, so the chain tries the next
//     backend (local fallback)
func (a *radiusAuthenticator) Authenticate(request aaa.AuthRequest) (aaa.AuthResult, error) {
	return a.AuthenticateWith(request, aaa.AnyServer)
}

// AuthenticateWith implements aaa.ServerAuthenticator: it is Authenticate for
// the servers choice allows. The two rounds of one login share one budget.
func (a *radiusAuthenticator) AuthenticateWith(request aaa.AuthRequest, choice aaa.ServerChoice) (aaa.AuthResult, error) {
	started := time.Now()
	defer func() { choice.NoteSpent(time.Since(started)) }()
	ctx, cancel := context.WithTimeout(context.Background(), choice.Remaining(a.budget))
	defer cancel()

	if _, isEAP := a.method.EAPType(); isEAP {
		return a.authenticateEAPWith(ctx, request, choice)
	}

	// RFC 2865 Section 5.2: "The String field is between 16 and 128 octets long, inclusive."
	//
	// A longer password cannot be asked about, and it is not an infrastructure
	// error: that would send the login to the next backend, so typing a long
	// password would be a way around RADIUS. CHAP and EAP send a digest, which
	// has no such limit.
	if a.method == AuthMethodPAP {
		if len(request.Password) > MaxUserPasswordLen {
			a.logger.Info("RADIUS admin auth rejected: the password is longer than User-Password can carry, "+
				"so no server was asked; use a shorter password",
				"username", slogutil.BoundText(request.Username), "max-octets", MaxUserPasswordLen)
			return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
		}
	}

	credential, err := a.credential(request.Password)
	if err != nil {
		return aaa.AuthResult{}, err
	}

	// RFC 3579 Section 3
	resp, _, err := a.request(ctx, request.Username, request.Service, credential, choice, "")
	if err != nil {
		return aaa.AuthResult{}, err
	}
	return a.result(resp, request.Username)
}

// request sends one Access-Request carrying credential beside the attributes
// every admin login owes, to the servers choice allows. It returns the reply and
// the address of the server that gave it. port names the access channel the
// login arrived on (AuthRequest.Service: "ssh", "web"), and is empty when the
// caller names none. issuer is the address the reply before returned, for a
// credential that carries that reply's State, and empty otherwise.
//
// The Request Authenticator is drawn here and overwritten by Client.askChosen,
// which draws its own per server. RFC 2865 Section 4.1 requires a new one with
// each new Identifier, and failover assigns both.
func (a *radiusAuthenticator) request(ctx context.Context, username, port string, credential []Attr, choice aaa.ServerChoice, issuer string) (*Packet, string, error) {
	auth, err := RandomAuthenticator()
	if err != nil {
		return nil, "", err
	}

	attrs := make([]Attr, 0, len(credential)+5)
	attrs = append(attrs, credential...)
	attrs = append(attrs, Attr{Type: AttrServiceType, Value: AttrUint32(serviceTypeLogin)})
	// RFC 3579 Section 3: "either NAS-Identifier, NAS-IP-Address or
	// NAS-IPv6-Address attributes MUST be included." RFC 2865 Section 4.1
	// states the same for every Access-Request. Per-server NAS-IP-Address is
	// attached by Client.exchange when a server has a concrete IPv4 source;
	// under auto only NAS-Identifier is sent.
	if a.nasID == "" && !a.hasConcreteIPv4Server() {
		return nil, "", errors.New("radius: no NAS identity: neither a NAS-Identifier nor a source address")
	}
	attrs = AppendTextAttr(attrs, AttrNASIdentifier, a.nasID)
	// RFC 2865 Section 5: "Text of length zero (0) MUST NOT be sent; omit the
	// entire attribute instead." A login carrying no name would otherwise put a
	// zero-length User-Name on the wire. Section 4.1 makes User-Name a SHOULD,
	// and NAS-Identifier above already meets the MUST that Section 4.1 states,
	// so omitting it leaves the request conformant.
	attrs = AppendTextAttr(attrs, AttrUserName, username)
	// RFC 3579 Section 3: "The NAS-Port or NAS-Port-Id attributes SHOULD be
	// included by the NAS in Access-Request packets". An admin login has no
	// numbered port, and RFC 2869 Section 5.17 says NAS-Port-Id "is intended
	// for use by NASes which cannot conveniently number their ports", so the
	// port is named by the access channel. A caller that names no channel gets
	// no attribute, because RFC 2865 Section 5 forbids zero-length text.
	attrs = AppendTextAttr(attrs, AttrNASPortID, port)

	pkt := &Packet{
		Code:          CodeAccessRequest,
		Authenticator: auth,
		Attrs:         attrs,
	}

	resp, server, err := a.client.sendLogin(ctx, pkt, choice, issuer)
	if err != nil {
		// Infra failure (timeout / all servers unreachable): let the chain try
		// the next backend rather than lock the operator out (R-4).
		return nil, "", err
	}
	return resp, server, nil
}

func (a *radiusAuthenticator) hasConcreteIPv4Server() bool {
	if a.client == nil {
		return false
	}
	for _, srv := range a.client.config.Servers {
		if srv.SourceErr == nil && srv.SourceAddress.IsAddr() && srv.SourceAddress.Addr().Unmap().Is4() {
			return true
		}
	}
	return false
}

// result turns a server's reply into the login's verdict. It is the whole
// answer for PAP and CHAP, and the concluding answer for EAP.
//
// RFC 3579 Section 2.6.3: "The NAS MUST make its access control decision based
// solely on the RADIUS Packet Type (Access-Accept/Access-Reject)", and "The
// access control decision MUST NOT be based on the contents of the EAP packet
// encapsulated in one or more EAP-Message attributes, if present." This
// function therefore never reads the packet inside an EAP-Message: the EAP peer
// has already seen it by the time the caller gets here, and what the peer made of
// it changes nothing decided below. The length of the attribute is judged like
// that of any other (RFC 2865 Section 5).
//
// username is only logged here. The client chose it, so its length in a line is
// bounded.
func (a *radiusAuthenticator) result(resp *Packet, username string) (aaa.AuthResult, error) {
	username = slogutil.BoundText(username)
	switch resp.Code {
	case CodeAccessAccept:
		// An Accept that resolves to no profile names is a denial, not a
		// successful login with nothing attached. The server accepting is not the
		// question: what matters is whether the login names a profile.
		//
		// This shape needs no misconfiguration. RFC 2865 does not require a
		// Filter-Id in an Access-Accept, and default-profile is an optional
		// leaf-list, so ExtractConfig assigns GetSlice("default-profile")
		// unconditionally (config.go:103) and Tree.GetSlice returns nil both when
		// the leaf-list is absent -- the out-of-the-box config -- and when every
		// member is deactivated (tree.go:183-185).
		//
		// Returning success with an empty set would escalate rather than restrict.
		// The result-scoped authorizer fails closed when no profile resolves. This
		// primary guard rejects the login before authorization runs. Historically,
		// this branch fell through to the built-in admin profile, so a server that
		// omitted Filter-Id handed every user admin.
		//
		// This is NOT the R-4 case above. There, SendToServers produced no answer at
		// all, so asking the next backend is right and locking the operator out on an
		// infra blip would be wrong. Here a reachable server answered: the profile set
		// resolving to zero is the CONTENT of that answer, not the absence of one.
		// Falling through would let a local account shadow the server's verdict, so
		// this rejects like Access-Reject does -- the chain stops.
		// RFC 2865 Section 5.6: "A NAS is not required to implement all of these
		// service types, and MUST treat unknown or unsupported Service-Types as
		// though an Access-Reject had been received instead."
		// RFC 2865 Section 1.1: "A NAS MUST treat a RADIUS access-accept
		// authorizing an unavailable service as an access-reject instead."
		//
		// Admin login is the one service this path provides, and its
		// Access-Request asks for Login-User. An Accept naming anything else
		// authorizes a service ze cannot give the operator, so it is a rejection
		// and the chain stops, exactly as for the empty profile set below.
		if !AcceptedServiceType(resp, serviceTypeLogin) {
			a.logger.Warn("RADIUS admin auth rejected: Access-Accept names an unsupported Service-Type",
				"username", username)
			return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
		}

		// RFC 2865 Section 5. A wrong length beside a valid instance refuses the
		// login too, and so does an empty profile attribute where default-profile
		// is set.
		if a.refusesAttributeLength(resp, username) {
			return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
		}

		profiles := a.mapProfiles(resp)
		if len(profiles) == 0 {
			a.logger.Warn("RADIUS admin auth rejected: no profiles resolved",
				"username", username)
			return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
		}

		if aaa.IsReservedName(a.loginSet) {
			return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
		}

		a.logger.Info("RADIUS admin auth accepted",
			"username", username, "profiles", profiles)
		return aaa.AuthResult{
			Authenticated: true,
			Profiles:      profiles,
			LoginSet:      a.loginSet,
			Source:        aaaName,
		}, nil
	case CodeAccessReject:
		a.logger.Info("RADIUS admin auth rejected", "username", username)
		return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
	case CodeAccessChallenge:
		// RFC 2865 Section 4.4: "If the NAS does not support challenge/response,
		// it MUST treat an Access-Challenge as though it had received an
		// Access-Reject instead."
		//
		// PAP and CHAP send one Access-Request and have no path back to the
		// operator for a second one, so ze does not support challenge/response
		// for them. Returning a plain error would leave the challenge looking like
		// an infrastructure failure, and the chain would try TACACS+ and local
		// next.
		//
		// The two EAP methods DO support it, and authenticateEAPWith consumes
		// every challenge before it calls this function, so a challenge reaching
		// here is always a login that cannot answer one.
		a.logger.Info("RADIUS admin auth rejected: Access-Challenge and no challenge/response support",
			"username", username, "method", a.method.String())
		return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
	default:
		return aaa.AuthResult{}, fmt.Errorf("radius: unexpected response code %d", resp.Code)
	}
}

// credential builds the one credential attribute set the Access-Request
// carries. RFC 2865 Section 4.1: "An Access-Request MUST contain either a
// User-Password or a CHAP-Password or a State.  An Access-Request MUST NOT
// contain both a User-Password and a CHAP-Password." This selects; it never
// appends, so no path can emit both.
//
// PAP puts the password here in cleartext, and the client XOR-hides it
// per-server (Section 5.2) inside Exchange, so it never reaches the wire in the
// clear. CHAP hashes it here and the password never leaves this process.
//
// EAP credentials belong to authenticateEAPWith and remain unsupported here.
// ExtractConfig normalizes the method before construction, so an unnamed
// method is an internal defect, never a reason to invent a credential.
func (a *radiusAuthenticator) credential(password string) ([]Attr, error) {
	switch a.method {
	case AuthMethodPAP:
		return []Attr{{Type: AttrUserPassword, Value: []byte(password)}}, nil
	case AuthMethodCHAP:
		return chapCredential(a.random, password)
	case AuthMethodEAPMD5, AuthMethodEAPMSCHAPv2:
		return nil, fmt.Errorf("radius: unknown auth method %d", uint8(a.method))
	default:
		panic("BUG: unknown RADIUS authentication method")
	}
}

// mapProfiles reads the configured reply attribute (default Filter-Id) as ze
// authorization profile names, one profile per attribute instance. When the
// Access-Accept carries none, the configured default profiles apply (AC-6).
//
// May return an empty set: the reply named no profiles and no default is
// configured. That is a legal config and a legal reply, so this stays a pure
// mapping and leaves the meaning to result, which rejects the login. The caller
// MUST have refused a reply whose attribute has no value
// (refusesAttributeLength).
func (a *radiusAuthenticator) mapProfiles(resp *Packet) []string {
	var profiles []string
	for _, v := range resp.FindAllAttr(a.profileAttr) {
		s := string(v)
		// Fail closed: the reply attribute is untrusted server input and can never
		// name a reserved identity. Dropping it stops a hostile or compromised
		// RADIUS server from spoofing the break-glass recovery profile (or any
		// reserved name) over the wire, which authz.Store.Authorize would otherwise
		// grant as allow-all admin. The only legitimate source of a reserved
		// profile is the code-controlled local backend (usersFromZefsDB).
		if aaa.IsReservedName(s) {
			a.logger.Warn("RADIUS reply named a reserved profile; dropping",
				"attr", a.profileAttr)
			continue
		}
		profiles = append(profiles, s)
	}
	if len(profiles) == 0 {
		return a.defaultProfiles
	}
	return profiles
}
