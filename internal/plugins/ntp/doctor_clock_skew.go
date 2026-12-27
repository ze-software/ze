// Design: docs/architecture/doctor-and-health-checks.md -- the clock-skew readiness check
// Overview: doctor.go -- the table that registers this check
// Related: reply.go -- acceptReply, which decides whether the reply is usable
// Related: query.go -- queryWithinFrom, which bounds the wait and binds the configured source
//
// The check compares the system clock with the NTP servers configured under
// environment/ntp/server, in order, whether or not the NTP client is enabled.
// With no configured server (or none with a usable source-address), it contacts
// nobody and returns no finding. It lives here so that it refuses the replies
// the client refuses, through the same function.

package ntp

import (
	"context"
	"time"

	"github.com/beevik/ntp"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeClockSkew names a system clock that a usable reply shows to be wrong.
const codeClockSkew = "doctor-clock-skew"

const (
	clockSkewThreshold    = 5 * time.Minute
	clockSkewProbeTimeout = 3 * time.Second
)

// clockSkewQuery sends one NTP query bound to the entry's configured source.
// It is a variable so unit tests can stand in deterministic servers; nothing
// else assigns it.
var (
	clockSkewQuery         = queryWithinFrom
	clockSkewQueryInDevice = func(address string, src network.SourceAddress, instance string, partTimeout time.Duration) (*ntp.Response, error) {
		return queryWithinFromContext(context.Background(), address, src, instance, partTimeout)
	}
)

// checkClockSkew warns when the system clock is more than clockSkewThreshold
// from the time of a configured environment ntp server.
//
// It asks configured servers in order, whether or not the NTP client is
// enabled, skipping entries without a usable source-address, and stops at the
// first reply acceptReply accepts. With no configured server, no usable source,
// no reply, or only replies acceptReply refuses, it contacts no unconfigured
// server and gives no finding: the ntp-client check reports disabled or
// unreachable clock synchronization.
func checkClockSkew(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards ntpDoctorChecks -- without a parsed config tree, no NTP server is configured to query
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	ntpContainer := tree.GetContainerPath(configRootEnvironment + "/ntp")
	if ntpContainer == nil {
		return nil
	}

	timeout := diagnostic.DoctorProbeTimeout(clockSkewProbeTimeout)
	for _, s := range ntpContainer.GetListOrdered("server") {
		if s.Value == nil {
			continue
		}
		addr, hasAddr := s.Value.Get("address")
		if !hasAddr {
			continue
		}
		if addr == "" {
			continue
		}
		name := ntpContainer.ListEntryKey("server", s.Key)
		rawSrc, _ := s.Value.Get("source-address")
		src, srcErr := parseNTPServerSource(name, addr, rawSrc)
		if srcErr != nil {
			continue
		}

		inst, _ := s.Value.Get("network-instance")
		var (
			resp *ntp.Response
			err  error
		)
		if network.NormalizeDevice(inst) == "" {
			resp, err = clockSkewQuery(addr, src, timeout)
		} else {
			resp, err = clockSkewQueryInDevice(addr, src, inst, timeout)
		}
		if err != nil {
			continue
		}
		if acceptReply(resp) != nil {
			continue
		}

		skew := absDuration(resp.ClockOffset)
		if skew <= clockSkewThreshold {
			return nil
		}
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeClockSkew,
			Fix:      "set environment ntp enabled true",
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("system clock skewed by ").Int(int64(skew / time.Second)).Str("s (threshold ").Int(int64(clockSkewThreshold / time.Second)).Str("s)").String(),
		}}
	}

	// refuse-by-default: guards ntpDoctorChecks -- no configured server gave an acceptable reply, so nothing is known about the clock
	return nil
}
