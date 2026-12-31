//go:build !zone_scoped || zone_ze

// Design: docs/architecture/core-design.md -- the development-tool composition root
//
// The repository splits into shared plus named zones (today: le and ze; future
// zones add their own register_<zone>.go gated on !zone_scoped || zone_<zone>).
// Under zone_scoped, the default le build (bin/builds/) links only shared + le.
// This file registers the 51 bridge packages under internal/le/ that import the
// ze zone (plugin/all, bgp/reactor, l2tp, vpp, firewall, internal/test/fixture);
// they link only into unscoped builds or zone_scoped,zone_ze builds
// (bin/builds-ze/).
package le

import (
	_ "github.com/ze-software/ze/internal/le/arch/enumeration"
	_ "github.com/ze-software/ze/internal/le/chaos/fuzz"
	_ "github.com/ze-software/ze/internal/le/chaos/run"
	_ "github.com/ze-software/ze/internal/le/cli/catalog"
	_ "github.com/ze-software/ze/internal/le/cli/dispatch"
	_ "github.com/ze-software/ze/internal/le/cli/grammar"
	_ "github.com/ze-software/ze/internal/le/cli/list"
	_ "github.com/ze-software/ze/internal/le/config/claims"
	_ "github.com/ze-software/ze/internal/le/config/ports"
	_ "github.com/ze-software/ze/internal/le/doc/check"
	_ "github.com/ze-software/ze/internal/le/doc/coverage"
	_ "github.com/ze-software/ze/internal/le/doc/wiring"
	_ "github.com/ze-software/ze/internal/le/doc/yangcontract"
	_ "github.com/ze-software/ze/internal/le/feature"
	_ "github.com/ze-software/ze/internal/le/mock/enginesteps"
	_ "github.com/ze-software/ze/internal/le/mock/httpd"
	_ "github.com/ze-software/ze/internal/le/mock/lg"
	_ "github.com/ze-software/ze/internal/le/mock/pluginexternal"
	_ "github.com/ze-software/ze/internal/le/mock/recordplugin"
	_ "github.com/ze-software/ze/internal/le/mock/syslog"
	_ "github.com/ze-software/ze/internal/le/mock/textplugin"
	_ "github.com/ze-software/ze/internal/le/setup/docker/kernel"
	_ "github.com/ze-software/ze/internal/le/site"
	_ "github.com/ze-software/ze/internal/le/site/binary"
	_ "github.com/ze-software/ze/internal/le/site/facts"
	_ "github.com/ze-software/ze/internal/le/site/fleetdemo"
	_ "github.com/ze-software/ze/internal/le/site/history"
	_ "github.com/ze-software/ze/internal/le/site/lgreplay/recordcmd"
	_ "github.com/ze-software/ze/internal/le/site/release"
	_ "github.com/ze-software/ze/internal/le/site/terminaldemo"
	_ "github.com/ze-software/ze/internal/le/site/wiki"
	_ "github.com/ze-software/ze/internal/le/test/bgp"
	_ "github.com/ze-software/ze/internal/le/test/deployment"
	_ "github.com/ze-software/ze/internal/le/test/deployment/vpplifecycle"
	_ "github.com/ze-software/ze/internal/le/test/deployment/vpppppoe"
	_ "github.com/ze-software/ze/internal/le/test/editor"
	_ "github.com/ze-software/ze/internal/le/test/exabgp"
	_ "github.com/ze-software/ze/internal/le/test/fixture"
	_ "github.com/ze-software/ze/internal/le/test/httpget"
	_ "github.com/ze-software/ze/internal/le/test/integration"
	_ "github.com/ze-software/ze/internal/le/test/interopbgp"
	_ "github.com/ze-software/ze/internal/le/test/jsonipbytes"
	_ "github.com/ze-software/ze/internal/le/test/localdatacoverage"
	_ "github.com/ze-software/ze/internal/le/test/mcp"
	_ "github.com/ze-software/ze/internal/le/test/peer"
	_ "github.com/ze-software/ze/internal/le/test/qemu"
	_ "github.com/ze-software/ze/internal/le/test/redwalk"
	_ "github.com/ze-software/ze/internal/le/test/replay"
	_ "github.com/ze-software/ze/internal/le/test/scale"
	_ "github.com/ze-software/ze/internal/le/test/smoke"
	_ "github.com/ze-software/ze/internal/le/test/stressrepro"
	_ "github.com/ze-software/ze/internal/le/test/vpp"
	_ "github.com/ze-software/ze/internal/le/test/web"
)
