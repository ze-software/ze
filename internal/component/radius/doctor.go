// Design: ai/rules/repo-maintenance.md -- RADIUS admin reachability readiness check
// Overview: config.go -- system/authentication/radius config this check reads
// Related: aaa.go -- the admin backend whose dependency this check guards
// Related: register.go -- registers this check via diagnostic.RegisterDoctorCheck
// RFC: standards/rfc/short/rfc2865.md -- Access-Request probe

// The radius component owns the system/authentication/radius dependency, so it
// owns this doctor check (ai/rules/repo-maintenance.md "Components that are not
// plugins"). It is distinct from the L2TP subscriber path's own
// doctor-radius-unreachable check.
package radius

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// doctorCodeAdminUnreachable names the one diagnostic this check emits: RADIUS
// admin authentication is not usable, whether because no server answers or
// because the configuration cannot produce a usable client.
const doctorCodeAdminUnreachable = "doctor-radius-admin-unreachable"

// doctorCodeAdminUnsignedResponse names the diagnostic for a server that
// answers, but only without a Message-Authenticator, which Ze discards while
// the server's require-message-authenticator is true.
const doctorCodeAdminUnsignedResponse = "doctor-radius-admin-unsigned-response"
const codeDoctorServiceNotStarted = "doctor-service-not-started"

// radiusAdminDoctorCheck is the readiness check registered from register.go.
var radiusAdminDoctorCheck = diagnostic.DoctorCheck{
	Name:         "radius-admin-unreachable",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        720,
	Component:    "radius",
	Dependencies: []string{"radius-server"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{doctorCodeAdminUnreachable, doctorCodeAdminUnsignedResponse},
	Check:        checkRadiusAdminServers,
}

// radiusAdminProbe is a test seam over radiusAdminReachable.
var radiusAdminProbe = radiusAdminReachable

// checkRadiusAdminServers warns when system/authentication/radius has servers
// but none answers a probe Access-Request, so an operator sees the lockout
// risk (R-4) via `ze doctor` before the daemon starts rather than only when a
// login falls through to local at runtime. It is a no-op when RADIUS admin
// auth is not configured.
func checkRadiusAdminServers(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	cfg, err := ExtractConfig(tree)
	if err != nil {
		// An unusable configuration reaches the operator the same way an
		// unanswering server does: RADIUS admin auth is not available and login
		// falls through to local. Saying nothing here would hide the one case
		// the operator can fix from the config file.
		return []diagnostic.Diagnostic{{
			Code:     doctorCodeAdminUnreachable,
			Severity: diagnostic.SeverityWarning,
			Message:  "RADIUS admin authentication is misconfigured: " + err.Error(),
		}}
	}
	if !cfg.HasServers() {
		return nil
	}
	var missing []diagnostic.Diagnostic
	var unsigned []diagnostic.Diagnostic
	reachable := false
	for _, srv := range cfg.Servers {
		if srv.SourceErr != nil {
			missing = append(missing, diagnostic.Diagnostic{
				Code:     doctorCodeAdminUnreachable,
				Severity: diagnostic.SeverityWarning,
				Message:  "RADIUS admin server " + srv.Address + " was not probed: " + srv.SourceErr.Error(),
				Fix:      "set " + srv.ConfigPath + " source-address auto",
			})
			continue
		}
		err := radiusAdminProbe(srv, cfg.Timeout)
		if err == nil {
			reachable = true
			continue
		}
		if errors.Is(err, ErrUnsignedResponse) {
			unsigned = append(unsigned, diagnostic.Diagnostic{
				Code:     doctorCodeAdminUnsignedResponse,
				Severity: diagnostic.SeverityWarning,
				Message: "RADIUS admin server " + srv.Address + " answers without a Message-Authenticator, " +
					"which Ze discards (BlastRADIUS, CVE-2024-3596); configure it to sign its answers, " +
					"or accept it with 'set " + srv.ConfigPath + " require-message-authenticator false'",
			})
		}
	}
	if reachable {
		return missing
	}
	if len(unsigned) > 0 {
		return append(missing, unsigned...)
	}
	if len(missing) == len(cfg.Servers) {
		return missing
	}
	return append(missing, diagnostic.Diagnostic{
		Code:     doctorCodeAdminUnreachable,
		Severity: diagnostic.SeverityWarning,
		Message:  "none of the configured RADIUS admin servers are reachable",
		Fix:      "check routes, shared secrets, and UDP port 1812 reachability to the configured system authentication radius server entries",
	})
}

// radiusAdminReachable sends a probe Access-Request from srv's configured
// source address and answers nil when the server returned a verifiable
// response. A missing or unusable source returns its error without opening a
// socket. A missing shared key or an unbound port is an error: a verifiable
// response requires the correct shared secret, so a wrong key also reads as
// unreachable. An error wrapping ErrUnsignedResponse says the server answered,
// but only unsigned.
func radiusAdminReachable(srv Server, timeout time.Duration) error {
	if srv.SourceErr != nil {
		return srv.SourceErr
	}
	if !srv.SourceAddress.IsStated() {
		return errors.New("radius: source-address is not set for " + srv.Address)
	}
	if len(srv.SharedKey) == 0 {
		return errors.New("radius: no shared secret")
	}
	client, err := NewClient(ClientConfig{Servers: []Server{srv}, Timeout: timeout, Retries: 1, NASIdentifier: "ze-doctor"})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	auth, err := RandomAuthenticator()
	if err != nil {
		return err
	}
	pkt := &Packet{
		Code:          CodeAccessRequest,
		Identifier:    client.NextID(),
		Authenticator: auth,
		Attrs: []Attr{
			{Type: AttrUserName, Value: AttrString("ze-doctor")},
			{Type: AttrUserPassword, Value: []byte("ze-doctor")},
			{Type: AttrNASIdentifier, Value: AttrString("ze-doctor")},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err = client.Exchange(ctx, pkt, srv)
	return err
}
