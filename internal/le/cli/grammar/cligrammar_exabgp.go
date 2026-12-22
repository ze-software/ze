// Design: docs/architecture/cli/root-namespace-grammar.md -- ExaBGP migration shape declarations for the grammar gate
// Related: cligrammar.go -- grammar gate entry point

//go:build ze_bgp && ze_exabgp

package cligrammar

import (
	// Import ExaBGP's CLI owner so its show exabgp migration shape declarations
	// participate in Gate 1 when ExaBGP is linked: ze_exabgp, beside the ze_bgp
	// feature-gates.txt declares it requires.
	_ "github.com/ze-software/ze/internal/plugins/exabgp"
)
