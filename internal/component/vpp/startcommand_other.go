//go:build !linux

// Design: docs/research/vpp-deployment-reference.md -- non-Linux pidfd stub for host unit tests.
package vpp

import "errors"

func currentPidfdInode() (uint64, error) {
	return 0, nil
}

var errNoPidfd = errors.New("vpp: only Linux identifies a process by its pidfd")

func pidfdInode(int) (uint64, error) { return 0, errNoPidfd }

func openProcess(int) (*processWitness, error) { return nil, errNoPidfd }
