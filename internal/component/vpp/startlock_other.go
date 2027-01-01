//go:build !linux && !darwin

// Design: docs/architecture/vpp-direct-start.md -- the start lock where VPP does not run.
package vpp

import "errors"

var errNoStartLock = errors.New("vpp: only Linux runs VPP under Ze")

func takeStartLock(string) (startLock, error) { return startLock{}, errNoStartLock }

func (startLock) release() error { return nil }

func startLockHolder(string) (int, error) { return 0, errNoStartLock }
