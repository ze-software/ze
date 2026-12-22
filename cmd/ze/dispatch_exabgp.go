// Design: ai/rules/plugins.md -- ze_exabgp dispatch-root CLI gating
//
// ExaBGP bridge CLI command registration (`ze exabgp ...`) for the ze dispatch
// composition root, gated on ze_exabgp and on ze_bgp, which feature-gates.txt
// declares ze_exabgp requires: migration builds routes through BGP's NLRI
// codecs, which only the ze_bgp root registers. The other root is the generated
// internal/component/plugin/all/all_ze_exabgp.go (the in-process bridge plugin
// + its schema), which carries the same two tags. Both must drop the exabgp
// blank imports when either tag is off, or the package stays linked through
// the surviving root. The always-on `ze config migrate` path is untouched: it
// lives in component/config and imports no internal/exabgp package.

//go:build ze_core && ze_bgp && ze_exabgp

package main

import (
	_ "github.com/ze-software/ze/internal/plugins/exabgp"
)
