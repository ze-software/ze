//go:build !linux

// Design: docs/architecture/container/network.md -- non-Linux forwarding sysctl doctor stub
// Related: doctor.go -- defines codeForwardingDisabled and calls probeForwardingDisabled

package network

import "github.com/ze-software/ze/pkg/plugin/rpc"

func probeForwardingDisabled(forwardingClaims) []rpc.DoctorCheckDiagnostic {
	return nil
}
