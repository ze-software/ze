// Design: docs/architecture/cli/root-namespace-grammar.md -- ExaBGP migration shape declarations for the grammar gate
// Related: cligrammar.go -- grammar gate entry point

//go:build ze_exabgp

package cligrammar

import (
	// Import ExaBGP's CLI owner so its show exabgp migration shape declarations
	// participate in Gate 1 when ze_exabgp is enabled.
	_ "github.com/ze-software/ze/internal/plugins/exabgp"
)
