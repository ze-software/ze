//go:build !linux

// Design: docs/architecture/container/network.md -- non-Linux forwarding doctor fix export for schema guard test

package network

import "github.com/ze-software/ze/pkg/plugin/rpc"

func forwardingDoctorFixesForTest() []rpc.DoctorCheckDiagnostic {
	return nil
}
