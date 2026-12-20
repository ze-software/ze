//go:build linux

// Design: docs/architecture/container/network.md -- Linux forwarding doctor fix export for schema guard test

package network

import "github.com/ze-software/ze/pkg/plugin/rpc"

func forwardingDoctorFixesForTest() []rpc.DoctorCheckDiagnostic {
	prevRead := readProcFile
	defer func() { readProcFile = prevRead }()
	readProcFile = func(string) ([]byte, error) {
		return []byte("0\n"), nil
	}
	return probeForwardingDisabled(forwardingClaims{true, true})
}
