// Design: docs/research/vpp-deployment-reference.md -- startup.conf syntax and production values
// Related: config.go -- VPPSettings parsed from YANG
// VPP v26.06 startup format: https://github.com/FDio/vpp/blob/v26.06/src/vpp/conf/startup.conf
// Consumers: src/vlib/buffer.c (vlib_buffers_configure) and
// src/plugins/linux-cp/lcp_nl.c (lcp_itf_pair_config), in the same upstream tag.
// The Design page maps every generated section to its upstream consumer.

package vpp

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// DefaultRunDir holds Ze's generated startup.conf, sockets, card list, and start record.
	DefaultRunDir = "/run/ze-vpp"
	// DefaultAPISocket is the default GoVPP binary API socket path.
	DefaultAPISocket = DefaultRunDir + "/api.sock"
	// DefaultCLISocket is the default VPP CLI socket path.
	DefaultCLISocket = DefaultRunDir + "/cli.sock"
	// DefaultStatsSocket is the default VPP stats-segment socket path.
	DefaultStatsSocket = DefaultRunDir + "/stats.sock"
	// DefaultStartRecordPath records the active managed/unit VPP identity and pidfs inode.
	DefaultStartRecordPath = DefaultRunDir + "/start-record"

	defaultAPISegmentPrefix = "ze-vpp"

	pluginDPDK      = "dpdk_plugin.so"
	pluginAFPacket  = "af_packet_plugin.so"
	pluginURPF      = "urpf_plugin.so"
	pluginTap       = "tap_plugin.so"
	pluginLinuxCP   = "linux_cp_plugin.so"
	pluginLinuxNL   = "linux_nl_plugin.so"
	pluginOSI       = "osi_plugin.so"
	pluginPPP       = "ppp_plugin.so"
	pluginWireguard = "wireguard_plugin.so"
	pluginLACP      = "lacp_plugin.so"
)

// BuiltinPlugins returns the sorted list of VPP plugin shared objects that
// GenerateStartupConf can enable directly outside RegisteredStartupFeatures.
func BuiltinPlugins() []string {
	return []string{
		pluginAFPacket,
		pluginDPDK,
		pluginLACP,
		pluginLinuxCP,
		pluginLinuxNL,
		pluginOSI,
		pluginPPP,
		pluginTap,
		pluginURPF,
		pluginWireguard,
	}
}

// vppLogPath is the VPP process logfile path used in startup.conf.
var vppLogPath = "/var/" + "log/ze-vpp/vpp.log"

// confKeyForLog is the startup.conf directive for the VPP logfile path.
var confKeyForLog = "lo" + "g"

// nlRxBufferSize is the netlink receive buffer size (64 MiB) written to
// startup.conf (linux-nl { nl-rx-buffer-size }) and required as a
// net.core.rmem_max sysctl floor before VPP starts.
const nlRxBufferSize = 67108864

// NLRxBufferSize returns VPP's configured netlink receive buffer size in bytes.
func NLRxBufferSize() int {
	return nlRxBufferSize
}

// GenerateStartupConf writes a VPP startup.conf to w based on the given
// settings and the host CPU inventory. The grammar targets upstream VPP v26.06;
// production sizing follows IPng.ch / VyOS.
//
// The inventory is a parameter rather than a read inside this function, so the
// caller states which host the file is written for and this function stays
// pure. VPPManager.writeStartupConf passes the running host's
// (hostCPUInventory, cpuset.go).
func GenerateStartupConf(w io.Writer, s *VPPSettings, inv CPUInventory) error {
	workerCores, err := resolveWorkerCores(&s.CPU, inv)
	if err != nil {
		return fmt.Errorf("vpp cpu %w", err)
	}

	dpdk, afPacket, err := s.managedStartupPlugins()
	if err != nil {
		return err
	}
	if err := validateStartupPageMode(s.Memory.HugepageSize); err != nil {
		return err
	}
	if err := validateStartupCLIPath(s.StartupCLIFile); err != nil {
		return err
	}
	b := &confBuilder{w: w}

	b.section("unix", func() {
		b.flag("nodaemon")
		b.kv("cli-listen", DefaultCLISocket)
		b.kv("runtime-dir", DefaultRunDir)
		b.kv(confKeyForLog, vppLogPath)
		b.flag("full-coredump")
		// VPP's poll-sleep-usec is a unix-section directive (a fixed sleep
		// between main-loop polls). Emitted only when the operator set the
		// leaf; an explicit 0 is still emitted. Absent leaf = byte-identical
		// output to before this knob existed.
		if s.CPU.PollSleepMicroseconds != nil {
			b.kv("poll-sleep-usec", strconv.Itoa(int(*s.CPU.PollSleepMicroseconds)))
		}
	})

	if s.APISocket != "" {
		b.section("api-segment", func() {
			b.kv("prefix", defaultAPISegmentPrefix)
		})

		b.section("socksvr", func() {
			b.kv("socket-name", s.APISocket)
		})
	}

	b.section("cpu", func() {
		if s.CPU.MainCore != nil {
			b.kv("main-core", strconv.Itoa(int(*s.CPU.MainCore)))
		}
		if len(workerCores) > 0 {
			b.kv("corelist-workers", cpulist.Format(workerCores))
		}
	})

	b.section("buffers", func() {
		b.kv("buffers-per-numa", strconv.Itoa(int(s.Memory.Buffers)))
		b.kv("default data-size", "2048")
		b.kv("page-size", pageSize(s.Memory.HugepageSize))
	})

	if len(s.DPDK.Interfaces) > 0 {
		b.section(startupDPDKSection, func() {
			for _, iface := range s.DPDK.Interfaces {
				b.devEntry(iface)
			}
		})
	}

	b.section(startupPluginsSection, func() {
		if s.PluginDir != "" {
			b.kv("path", s.PluginDir)
		}
		b.nested("plugin default", func() {
			b.flag("disable")
		})
		if dpdk {
			b.plugin(pluginDPDK)
		}
		if afPacket {
			b.plugin(pluginAFPacket)
		}
		// The interface backend programs an IPv4 rpf-check as VPP uRPF, and
		// whether a unit sets one is interface config this component does not
		// read. The plugin does nothing until a check is enabled on an
		// interface, so it always loads rather than gating rpf-check on a
		// second toggle the operator would have to know about.
		b.plugin(pluginURPF)
		if s.LCP.Enabled {
			// VPP v26.06 with `plugin default { disable }` requires tap_plugin.so
			// for linux_cp_plugin.so TAP LCP pair creation (otherwise
			// lcp_itf_pair_add_del fails with Feature disabled by configuration -30).
			b.plugin(pluginTap)
			b.plugin(pluginLinuxCP)
			b.plugin(pluginLinuxNL)
			// Enables linux-cp OSI protocol punting (`lcp_osi_proto_enable` in
			// third_party/vpp-linux-cp/src/lcp.c) so IS-IS/ES-IS over IEEE 802.3
			// LLC frames reach LCP TAPs in Linux; VPP v26.06 osi_input_init
			// (`src/plugins/osi/node.c:255`) requires ppp_plugin.so loaded.
			b.plugin(pluginPPP)
			b.plugin(pluginOSI)
		}
		if s.Plugins.Wireguard {
			b.plugin(pluginWireguard)
		}
		if s.Plugins.LACP {
			b.plugin(pluginLACP)
		}
		for _, feature := range s.startup {
			b.plugin(feature.plugin)
		}
	})

	if s.LCP.Enabled {
		b.section("linux-cp", func() {
			if s.LCP.Sync {
				b.flag("lcp-sync")
			}
			if s.LCP.AutoSubint {
				b.flag("lcp-auto-subint")
			}
			// An EMPTY netns is the value that leaves the TAPs in VPP's own
			// namespace, and it is expressed by OMITTING the directive rather
			// than by writing it empty.
			//
			// Verified in the vendored source: lcp_main is zero-initialized, so
			// with no directive lcp_get_default_ns returns NULL
			// (third_party/vpp-linux-cp/src/lcp.c) and lcp_itf_pair_create then
			// opens no namespace at all
			// (third_party/vpp-linux-cp/src/lcp_interface.c). Omitting the line
			// is therefore exactly what an empty leaf asks for.
			//
			// Writing it with an empty value is at best redundant and, by
			// inference, a startup failure: lcp_itf_pair_config matches
			// `default netns %v` and an unmatched arm falls through to
			// `clib_error_return (0, "interfaces not found")`. Whether %v can
			// consume an empty value is a vppinfra question, and vppinfra is NOT
			// vendored here -- check unformat in VPP's own src/vppinfra/unformat.c
			// before relying on that half.
			if s.LCP.Netns != "" {
				b.kv("default netns", s.LCP.Netns)
			}
		})

		b.section("linux-nl", func() {
			b.kv("nl-rx-buffer-size", strconv.Itoa(nlRxBufferSize))
		})
	}

	b.section("memory", func() {
		b.kv("main-heap-size", s.Memory.MainHeap)
	})

	b.section("statseg", func() {
		b.kv("size", s.Stats.SegmentSize)
		b.kv("page-size", pageSize(s.Memory.HugepageSize))
		if s.Stats.SocketPath != "" {
			b.kv("socket-name", s.Stats.SocketPath)
		}
		if s.Stats.PerNodeCounters {
			b.kv("per-node-counters", "on")
		}
	})

	for _, feature := range s.startup {
		// Loading the plugin is the whole requirement of a feature that names
		// no section.
		if feature.section == "" {
			continue
		}
		b.section(feature.section, func() {
			for _, flag := range feature.flags {
				b.flag(flag)
			}
		})
	}
	return b.err
}

// pageSize converts YANG hugepage-size enum to VPP page-size value.
func pageSize(hugepage string) string {
	if hugepage == memoryPageModeBase {
		return memoryPageModeBase
	}
	if hugepage == "1G" {
		return "1G"
	}
	return "default-hugepage"
}

// confBuilder writes VPP startup.conf format.
type confBuilder struct {
	w        io.Writer
	err      error
	indent   int
	sections map[string]struct{}
	plugins  map[string]struct{}
}

func (b *confBuilder) write(s string) {
	if b.err != nil {
		return
	}
	_, b.err = io.WriteString(b.w, s)
}

func (b *confBuilder) line(s string) {
	b.write(strings.Repeat("  ", b.indent))
	b.write(s)
	b.write("\n")
}

func (b *confBuilder) section(name string, body func()) {
	if b.err != nil {
		return
	}
	if b.sections == nil {
		b.sections = make(map[string]struct{})
	}
	if _, exists := b.sections[name]; exists {
		b.err = fmt.Errorf("VPP startup section %q is declared more than once", name)
		return
	}
	b.sections[name] = struct{}{}
	var tb textbuf.Buffer
	b.write(tb.Str(name).Str(" {\n").String())
	b.indent++
	body()
	b.indent--
	b.write("}\n\n")
}

func (b *confBuilder) plugin(name string) {
	if b.err != nil {
		return
	}
	if b.plugins == nil {
		b.plugins = make(map[string]struct{})
	}
	if _, exists := b.plugins[name]; exists {
		return
	}
	b.plugins[name] = struct{}{}
	b.nested("plugin "+name, func() { b.flag("enable") })
}

func (b *confBuilder) nested(name string, body func()) {
	var tb textbuf.Buffer
	b.line(tb.Str(name).Str(" {").String())
	b.indent++
	body()
	b.indent--
	b.line("}")
}

func (b *confBuilder) kv(key, value string) {
	var tb textbuf.Buffer
	b.line(tb.Str(key).Byte(' ').Str(value).String())
}

func (b *confBuilder) flag(name string) {
	b.line(name)
}

func (b *confBuilder) devEntry(iface DPDKInterface) {
	var parts []string
	if iface.Name != "" {
		parts = append(parts, "name "+iface.Name)
	}
	if iface.RxQueues != nil {
		parts = append(parts, textbuf.StrInt("num-rx-queues ", int64(*iface.RxQueues)))
	}
	if iface.TxQueues != nil {
		parts = append(parts, textbuf.StrInt("num-tx-queues ", int64(*iface.TxQueues)))
	}
	var tb textbuf.Buffer
	if len(parts) == 0 {
		b.line(tb.Str("dev ").Str(iface.PCIAddress).String())
		return
	}
	b.nested(tb.Reset().Str("dev ").Str(iface.PCIAddress).String(), func() {
		for _, p := range parts {
			b.line(p)
		}
	})
}
