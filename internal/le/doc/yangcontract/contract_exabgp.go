// Design: docs/architecture/core-design.md -- the YANG/handler contract gate.
// Related: contract.go -- the gate these registrations are read by.
//
// The product dispatch root links ExaBGP's CLI owner separately from the bridge
// plugin. Import the same owner so its supplied migration handlers and schema
// participate in the gate, while builds without ExaBGP retain neither. ExaBGP
// is linked only beside ze_bgp, which feature-gates.txt declares ze_exabgp
// requires, so this file carries both tags as the dispatch root does.

//go:build ze_bgp && ze_exabgp

package docyangcontract

import (
	_ "github.com/ze-software/ze/internal/plugins/exabgp"
)
