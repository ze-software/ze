// Design: docs/features/ai-first.md -- RADIUS server reachability doctor check
// Related: register.go -- doctor check registration (l2tp-auth-radius-servers)
// Related: config.go -- l2tp.auth.radius config shape this check walks

package l2tpauthradius

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// udpReachable is a test seam over udpServerReachable.
var udpReachable = udpServerReachable

// checkRADIUSServers probes every server under l2tp.auth.radius with a RADIUS
// Access-Request and emits doctor-radius-unreachable when none responds,
// doctor-radius-unsigned-response when one answers only unsigned, and
// doctor-radius-invalid when a server row holds a value the probe cannot use.
// This plugin owns the l2tp.auth.radius config block, so it owns the
// readiness check (see ai/rules/repo-maintenance.md "Where to Register Checks").
func checkRADIUSServers(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	radiusCfg := radiusAuthContainer(tree)
	if radiusCfg == nil {
		return nil
	}

	timeout := doctorTimeout(radiusCfg, "timeout", 3)
	nasID := doctorValueOrDefault(radiusCfg, "nas-identifier", "ze-doctor")
	listeners := l2tpListenerCandidatesFromTree(tree)
	checked := 0
	reachable := false
	var issues []rpc.DoctorCheckDiagnostic
	var unsigned []rpc.DoctorCheckDiagnostic
	for _, s := range radiusCfg.GetListOrdered("server") {
		address, ok := s.Value.Get("address")
		if !ok || address == "" {
			continue
		}
		checked++
		row := "l2tp auth radius server " + s.Key
		require, err := radius.ParseRequireMessageAuthenticator(s.Value.Get("require-message-authenticator"))
		if err != nil {
			// The server was never probed, so "unreachable" would send the
			// operator to the network. The fault is the leaf, and so is the fix.
			return []rpc.DoctorCheckDiagnostic{{
				Code:     codeDoctorRADIUSInvalid,
				Fix:      "set " + row + " require-message-authenticator true",
				Severity: string(diagnostic.SeverityWarning),
				Message: "RADIUS server " + s.Key + " was not probed: " + err.Error() +
					"; set it with 'set " + row + " require-message-authenticator true', " +
					"or false only for a server that cannot sign its answers",
			}}
		}
		sourceRaw, _ := s.Value.Get("source-address")
		sourceListener, _ := s.Value.Get("source-listener")
		src, srcErr := config.ResolveListenerSource(row, sourceRaw, sourceListener, address, l2tpListenerSourceSpec, listeners)
		if srcErr != nil {
			fix := "set " + row + " source-address auto"
			if oe, ok := errors.AsType[*opererr.Error](srcErr); ok && oe.Fix() != "" {
				fix = oe.Fix()
			}
			issues = append(issues, rpc.DoctorCheckDiagnostic{
				Code:     codeDoctorRADIUSInvalid,
				Fix:      fix,
				Severity: string(diagnostic.SeverityWarning),
				Message:  "RADIUS server " + s.Key + " was not probed: " + srcErr.Error(),
			})
			continue
		}
		srv := radius.Server{
			Address:               net.JoinHostPort(address, doctorValueOrDefault(s.Value, "port", "1812")),
			SharedKey:             []byte(doctorValueOrDefault(s.Value, "key", "")),
			SourceAddress:         src,
			AllowUnsignedResponse: !require,
			ConfigPath:            row,
		}
		probeErr := udpReachable(srv, nasID, timeout)
		if probeErr == nil {
			reachable = true
			continue
		}
		if errors.Is(probeErr, radius.ErrUnsignedResponse) {
			unsigned = append(unsigned, rpc.DoctorCheckDiagnostic{
				Code:     codeDoctorRADIUSUnsignedResponse,
				Fix:      "set " + srv.ConfigPath + " require-message-authenticator false",
				Severity: string(diagnostic.SeverityWarning),
				Message: "RADIUS server " + srv.Address + " answers without a Message-Authenticator, " +
					"which Ze discards (BlastRADIUS, CVE-2024-3596); configure it to sign its answers, " +
					"or accept it with 'set " + srv.ConfigPath + " require-message-authenticator false'",
			})
		}
	}
	if checked == 0 {
		return nil
	}
	if reachable {
		return issues
	}
	if len(unsigned) > 0 {
		return append(issues, unsigned...)
	}
	if len(issues) == checked {
		return issues
	}
	return append(issues, rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorRADIUSUnreachable,
		Fix:      "ze show diagnostic doctor-radius-unreachable",
		Severity: string(diagnostic.SeverityWarning),
		Message:  "none of the configured RADIUS servers are reachable",
	})
}

// udpServerReachable sends an authenticated Access-Request from srv's
// configured source address and answers nil when the server returned a
// verifiable response. A missing or unusable source returns its error without
// opening a socket. Dial success alone is not enough: an unbound UDP port or a
// wrong shared key is an error. An error wrapping radius.ErrUnsignedResponse
// says the server answered, but only unsigned.
func udpServerReachable(srv radius.Server, nasID string, timeout time.Duration) error {
	if srv.SourceErr != nil {
		return srv.SourceErr
	}
	if !srv.SourceAddress.IsStated() {
		return errors.New("radius: source-address is not set for " + srv.Address)
	}
	if len(srv.SharedKey) == 0 {
		return errors.New("radius: no shared secret")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client, err := radius.NewClient(radius.ClientConfig{
		Servers:       []radius.Server{srv},
		Timeout:       timeout,
		Retries:       1,
		NASIdentifier: nasID,
	})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	auth, err := radius.RandomAuthenticator()
	if err != nil {
		return err
	}
	attrs := []radius.Attr{
		{Type: radius.AttrUserName, Value: radius.AttrString("ze-doctor")},
		{Type: radius.AttrUserPassword, Value: radius.AttrString("ze-doctor")},
	}
	if nasID != "" {
		attrs = append(attrs, radius.Attr{Type: radius.AttrNASIdentifier, Value: radius.AttrString(nasID)})
	}
	pkt := &radius.Packet{
		Code:          radius.CodeAccessRequest,
		Identifier:    byte(time.Now().UnixNano()),
		Authenticator: auth,
		Attrs:         attrs,
	}
	_, err = client.Exchange(ctx, pkt, srv)
	return err
}

// radiusAuthContainer walks l2tp > auth > radius, returning nil when any
// level of the block is absent.
func radiusAuthContainer(tree *config.Tree) *config.Tree {
	cur := tree
	for _, name := range []string{configRootL2TP, l2tpKeyAuth, l2tpKeyRadius} {
		if cur == nil {
			return nil
		}
		cur = cur.GetContainer(name)
	}
	return cur
}

// doctorTimeout reads a positive integer leaf as seconds, falling back to def.
func doctorTimeout(tree *config.Tree, leaf string, def int) time.Duration {
	if v, ok := tree.Get(leaf); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return time.Duration(def) * time.Second
}

// doctorValueOrDefault reads a leaf value, falling back to def when absent or empty.
func doctorValueOrDefault(tree *config.Tree, name, def string) string {
	if tree == nil {
		return def
	}
	if v, ok := tree.Get(name); ok && v != "" {
		return v
	}
	return def
}
