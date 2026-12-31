//go:build zetest && ze_core

// Design: docs/functional-tests.md -- the boot inbox of the DUT
// Related: pushed_config.go -- pushedConfigPath, the inbox of a shipped build.

package main

import "github.com/ze-software/ze/internal/core/env"

// testPushedPathKey names the boot inbox of a functional-test DUT, which cannot
// write /perm. Only this file, built under the zetest tag that no shipped build
// carries, reads it.
const testPushedPathKey = "ze.test.config.pushed.path"

func init() {
	_ = env.MustRegister(env.EnvEntry{
		Key:         testPushedPathKey,
		Type:        typeNameString,
		Description: "Test DUT builds only: the path of the boot inbox file, in place of /perm/ze/config-pushed.conf (test infrastructure)",
		Private:     true,
	})
	if path := env.Get(testPushedPathKey); path != "" {
		pushedConfigPath = path
	}
}
