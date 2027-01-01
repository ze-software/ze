# Dependencies

Ze uses 71 direct Go dependencies. The list and versions come from `go.mod`, and each entry explains how Ze uses that dependency, with references to the code that imports it.

## Terminal, Web & SSH Interfaces (12)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `charm.land/bubbletea/v2` | `v2.1.1` | `MIT` | Charmbracelet, Inc. | The Elm-style TUI framework driving Ze's interactive CLI: config editor, dashboard, monitor, ping and traceroute views, run per SSH session. |
| `charm.land/bubbles/v2` | `v2.2.2` | `MIT` | Charmbracelet, Inc. | Pre-built TUI widgets (text input, viewport) for the CLI's interactive screens. |
| `charm.land/lipgloss/v2` | `v2.1.1` | `MIT` | Charmbracelet, Inc. | Styling and layout for the CLI's colors, borders, and widths. |
| `charm.land/wish/v2` | `v2.0.5` | `MIT` | Charmbracelet, Inc | SSH server middleware that wires each incoming session to run the CLI's Bubbletea program. |
| `charm.land/ssh` | `v0.4.3` | `BSD-3-Clause` | Glider Labs | SSH session and public-key types that the wish server and the CLI's key-based auth build on. |
| `github.com/a-h/templ` | `v0.3.1118` | `MIT` | Adrian Hesketh | Compiles the typed server-rendered components used by Ze's web configuration interface and BGP looking glass into Go. |
| `github.com/charmbracelet/colorprofile` | `v0.4.3` | `MIT` | Charmbracelet, Inc | Forces a deterministic color profile in render tests, so CLI screenshot/layout tests don't depend on the terminal running them. |
| `github.com/charmbracelet/x/ansi` | `v0.11.9` | `MIT` | Charmbracelet, Inc. | Measures how many columns styled text takes, so the CLI's tables fit the screen, and strips terminal escape codes in the CLI editor tests. |
| `github.com/muesli/reflow` | `v0.3.0` | `MIT` | Christian Muehlhaeuser | ANSI-aware text width calculation, so the CLI's prompt and status bar line up correctly despite embedded color codes. |
| `github.com/creack/pty` | `v1.1.24` | `MIT` | Keith Rarick | Opens a pseudo-terminal in a Linux integration test that exercises serial console handling. |
| `github.com/chromedp/chromedp` | `v0.23.1` | `MIT` | Kenneth Shaw | Drives headless Chrome in a test that proves the website fills its published figures from the facts snapshot. |
| `github.com/chromedp/cdproto` | `v0.160.1` | `MIT` | Kenneth Shaw | Chrome DevTools Protocol types that a browser test uses with chromedp to watch the homepage router lab boot. |

## Networking & Protocols (7)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `github.com/miekg/dns` | `v1.1.73` | `BSD-3-Clause` | The Go Authors, Miek Gieben | DNS message parsing and serving underneath Ze's DNS server engine, the AS112 blackhole plugin, and GeoDNS. It's the library underpinning CoreDNS. |
| `github.com/insomniacslk/dhcp` | `v0.0.0-20261014062924-c6bb46ad3f3a` | `BSD-3-Clause` | Andrea Barberio | DHCPv4/DHCPv6 client used for interface lease handling and the installer's disk-provisioning DHCP client. |
| `github.com/beevik/ntp` | `v1.6.0` | `BSD-2-Clause` | Brett Vickers | NTP client queries used by the ntp plugin. |
| `golang.zx2c4.com/wireguard/wgctrl` | `v0.0.0-20241231184526-a9ab2273dd10` | `MIT` | Matt Layher | Creates and configures WireGuard interfaces and peers from the interface kernel backend. |
| `github.com/mdlayher/packet` | `v1.2.0` | `MIT` | Matt Layher | Raw AF_PACKET sockets behind the `diag capture` CLI command. |
| `github.com/packetcap/go-pcap` | `v0.0.0-20260731105150-c86974bbfbcd` | `Apache-2.0` | No copyright holder stated | Only its filter subpackage: parses tcpdump/BPF-style filter expressions for `diag capture`. Packet capture itself goes through mdlayher/packet instead. |
| `github.com/cloudflare/circl` | `v1.6.5` | `BSD-3-Clause` | Cloudflare, The Go Authors | Only its Ed448 package: Ed448 signatures for IKEv2 authentication (RFC 8420). |

## Linux Kernel Interfaces (12)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `github.com/vishvananda/netlink` | `v1.3.1` | `Apache-2.0` | Vishvananda Ishaya, Docker, Inc. | The main library for configuring the Linux network stack: links, addresses, routes, neighbors, bridges, VLANs, tunnels, IPsec, QoS. Used across interfaces, traffic, FIB, OSPF, ISIS, and MPLS. |
| `github.com/vishvananda/netns` | `v0.0.5` | `Apache-2.0` | Vishvananda Ishaya, Docker, Inc. | Linux network-namespace handles, used alongside netlink sockets for namespace-scoped route watching. |
| `github.com/google/nftables` | `v0.3.0` | `Apache-2.0` | Google LLC | Programs the kernel's nftables firewall (tables, chains, rules, sets) over netlink. |
| `github.com/mdlayher/netlink` | `v1.11.2` | `MIT` | Matt Layher | Low-level generic netlink sockets, used to flush conntrack flow entries for flow export. |
| `github.com/mdlayher/genetlink` | `v1.4.0` | `MIT` | Matt Layher | Generic netlink family dialing, used to attach to the kernel's psample subsystem for sampled flow export. |
| `github.com/cilium/ebpf` | `v0.22.0` | `MIT` | Nathan Sweet, Cloudflare, Authors of Cilium | Assembles and attaches eBPF programs in pure Go, no clang or libbpf needed, to count traffic for the trafficusage plugin. |
| `filippo.io/mlockexe` | `v1.0.0` | `CC0-1.0 OR 0BSD` | No copyright holder stated | Locks the running ze executable's own file-backed pages in memory with mlock2(2) and MLOCK_ONFAULT, so the kernel cannot evict the daemon's text under memory pressure. A router short of memory reclaims page cache, and the running daemon IS page cache: without the lock it waits on the disk holding its own binary at the moment it must keep sessions alive. |
| `github.com/opencontainers/runc` | `v1.5.3` | `Apache-2.0` | Docker, Inc. | Provides the libcontainer runtime library used by the Linux container plugin, including its container init sequence. |
| `github.com/opencontainers/cgroups` | `v0.1.0` | `Apache-2.0` | The containerd Authors | Describes and manages the Linux control groups used by the container plugin for resource limits and cleanup. |
| `github.com/opencontainers/runtime-spec` | `v1.3.0` | `Apache-2.0` | The Linux Foundation | Provides OCI seccomp action definitions used by the container plugin's system-call filter tests. |
| `github.com/cyphar/filepath-securejoin` | `v0.7.0` | `BSD-3-Clause AND MPL-2.0` | Docker Inc & Go Authors, SUSE LLC | Resolves each path inside a container image layer without letting a symbolic link or '..' escape the image's root, when the container image store unpacks a layer on Linux. |
| `github.com/klauspost/compress` | `v1.20.5` | `BSD-3-Clause AND Apache-2.0 AND MIT` | The Go Authors, Klaus Post, The New York Times Company, The Snappy-Go Authors, The filepathx Authors | Decodes zstd-compressed container image layers in the container image store, with one decoder thread and a bounded window. |

## Routing & Dataplane (2)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `github.com/gaissmai/bart` | `v0.30.0` | `MIT` | Karl Gaissmaier | Balanced Routing Table, built on Knuth's Allotment Routing Table (ART): the longest-prefix-match structure underneath Ze's RIB store. |
| `go.fd.io/govpp` | `v0.13.0` | `Apache-2.0` | Cisco and/or its affiliates | Binary-API client for FD.io VPP, used by the optional VPP dataplane backends for interfaces, firewall, traffic, FIB, and IKE. |

## Config, RPC & Telemetry (5)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `github.com/openconfig/goyang` | `v1.6.4-0.20251113201521-a80f2799d7b9` | `Apache-2.0` | Google Inc. | Parses and validates the YANG module definitions behind Ze's config schema, CLI completion, and validation engine. |
| `github.com/openconfig/gnmi` | `v0.14.1` | `Apache-2.0` | Google Inc. | Generated gNMI protobuf/gRPC types that Ze's gNMI server implements for Get/Set/Subscribe/Capabilities. |
| `google.golang.org/grpc` | `v1.85.1` | `Apache-2.0` | gRPC authors | Backs Ze's gRPC servers: gNMI and Ze's own management API. |
| `google.golang.org/protobuf` | `v1.36.12` | `BSD-3-Clause` | The Go Authors | Runtime support for the generated protobuf message types behind Ze's gRPC API. |
| `google.golang.org/grpc/cmd/protoc-gen-go-grpc` | `v1.6.2` | `Apache-2.0` | gRPC authors | Build-time only: the protoc plugin used to regenerate the gRPC API's Go bindings from ze.proto. |

## Observability (5)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `github.com/prometheus/client_golang` | `v1.25.0` | `Apache-2.0` | The Prometheus Authors | Ze's internal metrics backend: counters, gauges, and histograms against a private registry. |
| `github.com/prometheus/client_model` | `v0.6.3` | `Apache-2.0` | The Prometheus Authors | The metric sample types the L2TP subscriber tests and the BGP interop lab read a gauge's current value through. |
| `github.com/prometheus/common` | `v0.74.0` | `Apache-2.0` | The Prometheus Authors | Reads the Prometheus text exposition format back: the IPsec interop test parses Ze's own metrics answer and compares the gauges against the kernel. |
| `github.com/prometheus/procfs` | `v0.23.0` | `Apache-2.0` | The Prometheus Authors | Parses Linux /proc for the telemetry collector: CPU, memory, network device and socket stats, conntrack, softnet. |
| `github.com/sirupsen/logrus` | `v1.10.2` | `MIT` | Simon Eskildsen | Only to satisfy GoVPP's logging interface, bridged into Ze's own slog logger via a hook. Not used as Ze's own logger. |

## AI Assistant (1)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `charm.land/fantasy` | `v0.48.6` | `Apache-2.0` | Charmbracelet, Inc. | LLM agent loop and OpenAI-compatible, OpenAI, and Anthropic providers (ze_ai, compile-out-able) running over the engineer's reverse SSH channel. |

## Standard Library Extensions (golang.org/x) (9)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `golang.org/x/crypto` | `v0.61.0` | `BSD-3-Clause` | The Go Authors | SSH protocol primitives and certificate signing for the SSH server, plus password hashing. |
| `golang.org/x/mod` | `v0.43.0` | `BSD-3-Clause` | The Go Authors | Parses and rewrites go.mod files when the appliance build prepares an isolated instance of the tree, so an image is never built from the tracked working copy. |
| `golang.org/x/net` | `v0.65.0` | `BSD-3-Clause` | The Go Authors | Raw ICMP packet connections for the traceroute plugin, and hostname normalization for MCP's auth. |
| `golang.org/x/sync` | `v0.25.0` | `BSD-3-Clause` | The Go Authors | errgroup, which the plugin manager uses to drain every plugin's event queue concurrently and return the first failure. |
| `golang.org/x/sys` | `v0.51.0` | `BSD-3-Clause` | The Go Authors | Low-level Linux syscalls: disk sync and reboot in the installer, used throughout the Linux-specific components. |
| `golang.org/x/term` | `v0.49.0` | `BSD-3-Clause` | The Go Authors | Reads passwords without echo and detects an interactive terminal during CLI login. |
| `golang.org/x/text` | `v0.45.0` | `BSD-3-Clause` | The Go Authors | Prepares TACACS+ usernames with the PRECIS UsernameCasePreserved profile that RFC 8907 Section 3.7 requires. |
| `golang.org/x/tools` | `v0.53.0` | `BSD-3-Clause` | The Go Authors | Build-time only: goimports, pinned via a tools.go tracking file, never compiled into Ze's binaries. |
| `golang.org/x/vuln` | `v1.9.0` | `BSD-3-Clause` | The Go Authors | Build-time only: govulncheck, pinned through the tools.go tracking file, which reports known vulnerabilities in the modules Ze vendors. |

## Testing & Build Tooling (18)

| Module | Version | Licence | Copyright | Why we use it |
| --- | --- | --- | --- | --- |
| `github.com/google/rpmpack` | `v0.7.1` | `Apache-2.0` | Google LLC | Builds reproducible RPM packages for Ze releases. |
| `github.com/cavaliergopher/cpio` | `v1.0.1` | `BSD-3-Clause` | Ryan Armstrong | Reads the payload of the RPM packages Ze builds, in the test that checks what they install. |
| `github.com/gofrs/flock` | `v0.13.2` | `BSD-3-Clause` | The Gofrs, Tim Heckman | Locks pending RFC approval records while development tools update them, so concurrent writers preserve each other's approvals. |
| `github.com/moby/sys/user` | `v0.5.0` | `Apache-2.0` | No copyright holder stated | Parses container account files through the runtime library; regression tests check valid groups and rejection of oversized group lines. |
| `github.com/moby/patternmatcher` | `v0.6.1` | `Apache-2.0` | Docker, Inc. | Applies .dockerignore patterns when preparing the files sent to Docker for lab image builds. |
| `mvdan.cc/sh/v3` | `v3.14.1` | `BSD-3-Clause` | Daniel Martí | Parses Bash commands so the agent safety checks can inspect the commands a session is about to run. |
| `github.com/stretchr/testify` | `v1.12.1` | `MIT` | Mat Ryer, Tyler Bunnell and contributors | Assertion and require helpers used across the Go unit test suite. |
| `github.com/pelletier/go-toml/v2` | `v2.4.3` | `MIT` | Thomas Pelletier | Parses kl2tpd TOML configuration in the L2TP scale-input tests. |
| `github.com/gokrazy/gokapi` | `v0.0.0-20251205165548-0927bab199d4` | `BSD-3-Clause` | the gokrazy authors | Exercises the gokrazy on-device API's remote connection setup in appliance updater tests, proving reserved password bytes survive URL construction and invalid-port errors omit credentials. |
| `github.com/gokrazy/tools` | `v0.0.0-20261026191944-942a8faaca93` | `BSD-3-Clause` | the gokrazy authors | Drives gokrazy appliance image builds from Ze's appliance build tooling. |
| `github.com/gokrazy/updater` | `v0.0.0-20260620140544-0a84d8ab3878` | `BSD-3-Clause` | the gokrazy authors | Referenced only in a regression test against Ze's own vendored update-push logic, written locally after a bug was found upstream. Not used in production. |
| `github.com/sivchari/gomu` | `v0.3.0` | `MIT` | sivchari | Mutation-testing tool, run as a native Go command to advisory-score how well the test suite exercises the code. Not a build or CI gate. |
| `github.com/ulikunitz/xz` | `v0.5.18` | `BSD-3-Clause` | Ulrich Kunitz | Unpacks the zig compiler that `./le setup install` downloads, which is published as a .tar.xz archive. It is part of the development tools, not of Ze. |
| `gopkg.in/yaml.v3` | `v3.0.1` | `MIT AND Apache-2.0` | Kirill Simonov, Canonical Ltd | Parses GitHub Actions workflow YAML in verification tests so aliases, duplicate keys, and malformed trigger structures fail closed. |
| `github.com/golangci/golangci-lint/v2` | `v2.15.0` | `GPL-3.0` | No copyright holder stated | The linter behind `./le go lint run`, pinned through the tools.go tracking file so every machine and every CI job lints with one version. |
| `honnef.co/go/tools` | `v0.8.2` | `MIT` | Dominik Honnef | Staticcheck, run beside golangci-lint from the same tools.go pin, for the analyses golangci-lint does not carry. |
| `github.com/yuin/goldmark` | `v1.8.7` | `MIT` | Yusuke Inuzuka | Renders the Markdown of `docs/` and the website into the published HTML pages, in the Go site build that replaced the retired Python renderers. |
| `github.com/anmitsu/go-shlex` | `v0.0.0-20200514113438-38f4b401e2be` | `MIT` | anmitsu <anmitsu.s@gmail.com> | Splits an operator-typed command line into words for the stress-reproduction runner, so a quoted argument survives. |

## Also in the shipped binary

The shipped `ze` binary also carries these works: the Go modules the direct dependencies bring in, Go itself, the web interface assets, and code copied or ported into Ze. None of them is a direct dependency, so the count above leaves them out. Module versions come from `go.mod`; the others are the versions of the copies Ze carries. `ze thanks` lists the works one binary carries, and `ze thanks licence` prints their licence texts.

### Terminal, Web & SSH Interfaces (16)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`charm.land/log/v2`](https://github.com/charmbracelet/log) | `v2.0.1` | `MIT` | Charmbracelet, Inc | Leveled logger that wish, the SSH server middleware, writes through. |
| [`github.com/atotto/clipboard`](https://github.com/atotto/clipboard) | `v0.1.4` | `BSD-3-Clause` | Ato Araki | Copy and paste for the text inputs of the Bubbles widgets. |
| [`github.com/charmbracelet/keygen`](https://github.com/charmbracelet/keygen) | `v0.5.4` | `MIT` | Charmbracelet, Inc | Generates SSH key pairs for wish, the SSH server middleware. |
| [`github.com/charmbracelet/ultraviolet`](https://github.com/charmbracelet/ultraviolet) | `v0.0.0-20261023060817-a45b7c86333f` | `MIT` | Charmbracelet, Inc | Cell-based screen rendering and keyboard input underneath Bubble Tea and Lip Gloss. |
| [`github.com/charmbracelet/x/term`](https://github.com/charmbracelet/x) | `v0.2.2` | `MIT` | Charmbracelet, Inc. | Reads and sets terminal modes for Bubble Tea and Lip Gloss. |
| [`github.com/charmbracelet/x/termios`](https://github.com/charmbracelet/x) | `v0.1.1` | `MIT` | Charmbracelet, Inc. | Reads and sets Unix terminal attributes for the SSH server and the screen renderer. |
| [`github.com/charmbracelet/x/windows`](https://github.com/charmbracelet/x) | `v0.2.2` | `MIT` | Charmbracelet, Inc. | Windows console calls for the screen renderer. Unused on Linux. |
| [`github.com/clipperhouse/displaywidth`](https://github.com/clipperhouse/displaywidth) | `v0.11.0` | `MIT` | Matt Sherman | Measures how many terminal columns a string takes, for the CLI's layout. |
| [`github.com/clipperhouse/uax29/v2`](https://github.com/clipperhouse/uax29) | `v2.7.0` | `MIT` | Matt Sherman | Splits text into user-visible characters by the Unicode rules, for the terminal width calculations. |
| [`github.com/go-logfmt/logfmt`](https://github.com/go-logfmt/logfmt) | `v0.6.1` | `MIT` | go-logfmt | Encodes the key=value log format for the SSH middleware's logger. |
| [`github.com/lucasb-eyer/go-colorful`](https://github.com/lucasb-eyer/go-colorful) | `v1.4.1` | `MIT` | Lucas Beyer | Color conversion for the terminal styling libraries. |
| [`github.com/mattn/go-runewidth`](https://github.com/mattn/go-runewidth) | `v0.0.31` | `MIT` | Yasuhiro Matsumoto | Measures character widths for the terminal widgets and text layout. |
| [`github.com/muesli/cancelreader`](https://github.com/muesli/cancelreader) | `v0.2.2` | `MIT` | Erik Geiser and Christian Muehlhaeuser | Lets Bubble Tea stop waiting for keyboard input when a program ends. |
| [`github.com/pires/go-proxyproto`](https://github.com/pires/go-proxyproto) | `v0.16.0` | `Apache-2.0` | Paulo Pires | Reads the PROXY protocol header, which carries a client's original address, for the SSH server library. |
| [`github.com/rivo/uniseg`](https://github.com/rivo/uniseg) | `v0.4.8-0.20261110175422-3a370411ca06` | `MIT` | Oliver Kuederle | Splits text into characters and lines by the Unicode rules, for the terminal widgets. |
| [`github.com/xo/terminfo`](https://github.com/xo/terminfo) | `v1.3.1` | `MIT` | Anmol Sethi | Reads the terminfo database, which says what each terminal can do, for color detection and screen rendering. |

### Networking & Protocols (2)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`github.com/pierrec/lz4/v4`](https://github.com/pierrec/lz4) | `v4.1.33` | `BSD-3-Clause` | Pierre Curto | LZ4 compression, brought in by the uio helpers of the DHCP library. |
| [`github.com/u-root/uio`](https://github.com/u-root/uio) | `v0.0.0-20240224005618-d2acac8f3701` | `BSD-3-Clause` | u-root Authors | Binary buffer reading and random numbers for the DHCP library. |

### Linux Kernel Interfaces (9)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`github.com/containerd/console`](https://github.com/containerd/console) | `v1.0.5` | `Apache-2.0` | The containerd Authors | Handles container consoles for runc's container runtime library. |
| [`github.com/coreos/go-systemd/v22`](https://github.com/coreos/go-systemd) | `v22.7.0` | `Apache-2.0` | CoreOS, Inc | Talks to systemd over D-Bus for the control-group library. |
| [`github.com/godbus/dbus/v5`](https://github.com/godbus/dbus) | `v5.2.4` | `BSD-2-Clause` | Georg Reinke (<guelfey at gmail dot com>), Google | D-Bus client underneath the systemd bindings. |
| [`github.com/mdlayher/socket`](https://github.com/mdlayher/socket) | `v0.8.0` | `MIT` | Matt Layher | Low-level sockets underneath the packet capture and netlink libraries. |
| [`github.com/moby/sys/capability`](https://github.com/moby/sys) | `v0.5.0` | `BSD-2-Clause` | The Capability Authors, Suryandaru Triandana <syndtr@gmail.com> | Reads and sets Linux process capabilities for runc's container runtime library. |
| [`github.com/moby/sys/mountinfo`](https://github.com/moby/sys) | `v0.7.3` | `Apache-2.0` | No copyright holder stated | Reads the kernel's mount table for the container and control-group libraries. |
| [`github.com/moby/sys/userns`](https://github.com/moby/sys) | `v0.2.1` | `Apache-2.0` | No copyright holder stated | Detects a Linux user namespace for the container and control-group libraries. |
| [`github.com/mrunalp/fileutils`](https://github.com/mrunalp/fileutils) | `v0.5.1` | `Apache-2.0` | Docker, Inc. | File copying helpers for runc's container runtime library. |
| [`github.com/opencontainers/selinux`](https://github.com/opencontainers/selinux) | `v1.15.1` | `Apache-2.0` | No copyright holder stated | SELinux labels for runc's container runtime library. |

### Routing & Dataplane (3)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`github.com/fsnotify/fsnotify`](https://github.com/fsnotify/fsnotify) | `v1.10.1` | `BSD-3-Clause` | The Go Authors, fsnotify Authors | File change notifications: GoVPP waits for VPP's API socket with it. |
| [`github.com/ftrvxmtrx/fd`](https://github.com/ftrvxmtrx/fd) | `v0.0.0-20150925145434-c6d800382fff` | `MIT` | Serge Zirukin | Receives a file descriptor from another process: GoVPP opens VPP's statistics memory with it. |
| [`github.com/lunixbochs/struc`](https://github.com/lunixbochs/struc) | `v0.0.0-20241101090106-8d528fa2c543` | `MIT` | Ryan Hileman | Packs and unpacks C-style structures for GoVPP's binary messages. |

### Config, RPC & Telemetry (2)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`github.com/google/go-cmp`](https://github.com/google/go-cmp) | `v0.7.0` | `BSD-3-Clause` | The Go Authors | Compares Go values, for goyang's YANG handling. |
| [`google.golang.org/genproto/googleapis/rpc`](https://google.golang.org/genproto/googleapis/rpc) | `v0.0.0-20261208174415-ec42e8b014cb` | `Apache-2.0` | Google LLC | Generated types for the status and error details gRPC returns. |

### Observability (4)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`github.com/beorn7/perks`](https://github.com/beorn7/perks) | `v1.0.1` | `MIT` | Blake Mizerany | Computes streaming quantiles for the Prometheus client's summaries. |
| [`github.com/cespare/xxhash/v2`](https://github.com/cespare/xxhash) | `v2.3.0` | `MIT` | Caleb Spare | Fast 64-bit hash that the Prometheus and OpenTelemetry clients use. |
| [`github.com/munnerz/goautoneg`](https://github.com/munnerz/goautoneg) | `v0.0.0-20191010083416-a7dc8b61c822` | `BSD-3-Clause` | Open Knowledge Foundation Ltd | Reads HTTP Accept headers, so a scraper gets the Prometheus format it asked for. |
| [`github.com/pandatix/go-abnf`](https://github.com/pandatix/go-abnf) | `v0.5.5` | `MIT` | Lucas TESSON - PandatiX <lucastesson@protonmail.com> | Parses grammars written in ABNF, for the OpenMetrics parser of the Prometheus common library. |

### AI Assistant (53)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`cloud.google.com/go/auth`](https://github.com/googleapis/google-cloud-go) | `v0.24.5` | `Apache-2.0` | Google LLC | Obtains Google Cloud credentials when the AI assistant reaches a model hosted on Google Cloud. |
| [`cloud.google.com/go/auth/oauth2adapt`](https://github.com/googleapis/google-cloud-go) | `v0.3.1` | `Apache-2.0` | Google LLC | Converts between Google's two credential types, golang.org/x/oauth2 and cloud.google.com/go/auth, for the Google API transport. |
| [`cloud.google.com/go/compute/metadata`](https://github.com/googleapis/google-cloud-go) | `v0.10.0` | `Apache-2.0` | Google LLC | Queries the Google Cloud metadata service, one of the places the Google credential code looks for an identity. |
| [`github.com/anthropics/anthropic-sdk-go`](https://github.com/anthropics/anthropic-sdk-go) | `v1.84.0` | `MIT` (the files under internal/encoding/json are copied from Go's library, and their headers name a BSD-style licence whose text the module does not carry) | Anthropic, PBC, The Go Authors | Client for Anthropic's Claude API, behind the AI assistant's Anthropic provider. |
| [`github.com/aws/aws-sdk-go-v2`](https://github.com/aws/aws-sdk-go-v2) | `v1.49.1` | `Apache-2.0 AND BSD-3-Clause` | Amazon.com, Inc. or its affiliates, Stripe, Inc., The Go Authors | Core of the AWS SDK: shared types, request signing and retries for reaching Claude models hosted on Amazon Bedrock. |
| [`github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream`](https://github.com/aws/aws-sdk-go-v2) | `v1.7.30` | `Apache-2.0` | No copyright holder stated | Decodes the AWS event-stream framing that Amazon Bedrock streams model answers in. |
| [`github.com/aws/aws-sdk-go-v2/config`](https://github.com/aws/aws-sdk-go-v2) | `v1.33.29` | `Apache-2.0` | No copyright holder stated | Loads AWS settings from the environment and the shared configuration files, for the Bedrock provider. |
| [`github.com/aws/aws-sdk-go-v2/credentials`](https://github.com/aws/aws-sdk-go-v2) | `v1.21.10` | `Apache-2.0` | No copyright holder stated | Retrieves AWS credentials from each source the AWS SDK supports, for the Bedrock provider. |
| [`github.com/aws/aws-sdk-go-v2/feature/ec2/imds`](https://github.com/aws/aws-sdk-go-v2) | `v1.20.13` | `Apache-2.0` | No copyright holder stated | Client for the EC2 instance metadata service, one of the AWS SDK's credential sources. |
| [`github.com/aws/aws-sdk-go-v2/internal/configsources`](https://github.com/aws/aws-sdk-go-v2) | `v1.5.16` | `Apache-2.0` | No copyright holder stated | Internal AWS SDK part: resolves configuration values for the AWS sign-in and token clients. |
| [`github.com/aws/aws-sdk-go-v2/internal/endpoints/v2`](https://github.com/aws/aws-sdk-go-v2) | `v2.8.16` | `Apache-2.0` | No copyright holder stated | Internal AWS SDK part: resolves the service endpoints of the AWS sign-in and token clients. |
| [`github.com/aws/aws-sdk-go-v2/internal/v4a`](https://github.com/aws/aws-sdk-go-v2) | `v1.5.16` | `Apache-2.0` | No copyright holder stated | Internal AWS SDK part: Signature Version 4A request signing, used by the token service client. |
| [`github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding`](https://github.com/aws/aws-sdk-go-v2) | `v1.13.28` | `Apache-2.0` | No copyright holder stated | Internal AWS SDK part: handles the Accept-Encoding header for the token service client. |
| [`github.com/aws/aws-sdk-go-v2/service/internal/presigned-url`](https://github.com/aws/aws-sdk-go-v2) | `v1.14.16` | `Apache-2.0` | No copyright holder stated | Internal AWS SDK part: fills presigned URLs into requests for the token service client. |
| [`github.com/aws/aws-sdk-go-v2/service/signin`](https://github.com/aws/aws-sdk-go-v2) | `v1.15.0` | `Apache-2.0` | No copyright holder stated | Client for the AWS Sign-In service, one of the AWS SDK's credential sources. |
| [`github.com/aws/aws-sdk-go-v2/service/sso`](https://github.com/aws/aws-sdk-go-v2) | `v1.40.0` | `Apache-2.0` | No copyright holder stated | Client for AWS single sign-on, one of the AWS SDK's credential sources. |
| [`github.com/aws/aws-sdk-go-v2/service/ssooidc`](https://github.com/aws/aws-sdk-go-v2) | `v1.45.0` | `Apache-2.0` | No copyright holder stated | Client for the OpenID Connect side of AWS single sign-on, which issues its tokens. |
| [`github.com/aws/aws-sdk-go-v2/service/sts`](https://github.com/aws/aws-sdk-go-v2) | `v1.56.0` | `Apache-2.0` | No copyright holder stated | Client for the AWS Security Token Service, which issues temporary credentials. |
| [`github.com/aws/smithy-go`](https://github.com/aws/smithy-go) | `v1.29.0` | `Apache-2.0 AND BSD-3-Clause` | Amazon.com, Inc. or its affiliates, The Go Authors | Runtime that the generated AWS SDK clients are built on. |
| [`github.com/bahlo/generic-list-go`](https://github.com/bahlo/generic-list-go) | `v0.2.0` | `BSD-3-Clause` | The Go Authors | Generic linked list underneath the ordered map used for JSON Schemas. |
| [`github.com/buger/jsonparser`](https://github.com/buger/jsonparser) | `v1.6.1` | `MIT` | Leonid Bugaev | Parses JSON without decoding it whole, for the ordered map used for JSON Schemas. |
| [`github.com/charmbracelet/openai-go`](https://github.com/charmbracelet/openai-go) | `v0.0.0-20260921175203-216db9e71b83` | `Apache-2.0` (the files under internal/encoding/json are copied from Go's library, and their headers name a BSD-style licence whose text the module does not carry) | OpenAI, The Go Authors | Client for the OpenAI API, behind the AI assistant's OpenAI and OpenAI-compatible providers. |
| [`github.com/charmbracelet/x/exp/slice`](https://github.com/charmbracelet/x) | `v0.1.0` | `MIT` | Charmbracelet, Inc. | Slice helpers for fantasy, the library that runs the AI assistant's agent loop. |
| [`github.com/coder/websocket`](https://github.com/coder/websocket) | `v1.8.15` | `ISC` | Coder | WebSocket connections for the OpenAI client. |
| [`github.com/felixge/httpsnoop`](https://github.com/felixge/httpsnoop) | `v1.1.0` | `MIT` | Felix Geisendörfer (felix@debuggable.com) | Captures HTTP response sizes and status codes for the OpenTelemetry HTTP instrumentation. |
| [`github.com/go-logr/logr`](https://github.com/go-logr/logr) | `v1.4.4` | `Apache-2.0` | The logr Authors | Logging interface that OpenTelemetry reports its own messages through. |
| [`github.com/go-logr/stdr`](https://github.com/go-logr/stdr) | `v1.2.2` | `Apache-2.0` | The logr Authors | Connects that logging interface to Go's standard logger, for OpenTelemetry. |
| [`github.com/go-viper/mapstructure/v2`](https://github.com/go-viper/mapstructure) | `v2.5.0` | `MIT` | Mitchell Hashimoto | Decodes generic maps into Go structures for fantasy, the library that runs the AI assistant's agent loop. |
| [`github.com/goccy/go-yaml`](https://github.com/goccy/go-yaml) | `v1.19.2` | `MIT` (stdlib_quote.go is copied from Go's strconv package, and its header names a BSD-style licence whose text the module does not carry) | Masaaki Goshima, The Go Authors | YAML support for the JSON Schema validator. |
| [`github.com/google/s2a-go`](https://github.com/google/s2a-go) | `v0.1.11` | `Apache-2.0` | Google LLC | Client for Google's Secure Session Agent, which can hold TLS keys for the Google Cloud connections. |
| [`github.com/google/uuid`](https://github.com/google/uuid) | `v1.6.0` | `BSD-3-Clause` | Google Inc. | Generates unique identifiers for fantasy, the library that runs the AI assistant's agent loop. |
| [`github.com/googleapis/enterprise-certificate-proxy`](https://github.com/googleapis/enterprise-certificate-proxy) | `v0.3.26` | `Apache-2.0` | Google LLC | Client for Google's external certificate signer, for Google Cloud connections that need a client certificate. |
| [`github.com/googleapis/gax-go/v2`](https://github.com/googleapis/gax-go) | `v2.27.1` | `BSD-3-Clause` | Google Inc. | Shared helpers for Google API clients, used by the Google credential code. |
| [`github.com/invopop/jsonschema`](https://github.com/invopop/jsonschema) | `v0.14.0` | `MIT` | Alec Thomas | Generates JSON Schemas from Go types for the Anthropic client. |
| [`github.com/kaptinlin/jsonpointer`](https://github.com/kaptinlin/jsonpointer) | `v0.4.28` | `MIT` | kaptinlin | Resolves JSON Pointers (RFC 6901) for the JSON Schema validator. |
| [`github.com/kaptinlin/jsonschema`](https://github.com/kaptinlin/jsonschema) | `v0.9.10` | `MIT` | kaptinlin | Validates JSON against a JSON Schema for fantasy, the library that runs the AI assistant's agent loop. |
| [`github.com/molecule-man/go-brrr`](https://github.com/molecule-man/go-brrr) | `v1.3.1` | `MIT` | Andrii Berezhynskyi, Brotli Authors, Arm Limited | Brotli compression (RFC 7932) that the AI assistant's OpenAI provider can apply to its requests. |
| [`github.com/pb33f/go-yaml`](https://github.com/pb33f/go-yaml) | `v0.1.1` | `Apache-2.0 AND MIT` | Kirill Simonov, Canonical Ltd, The go-yaml Project Contributors | YAML support for the ordered map used for JSON Schemas. |
| [`github.com/pb33f/ordered-map/v2`](https://github.com/pb33f/ordered-map) | `v2.3.2` | `Apache-2.0` | No copyright holder stated | Map that keeps its keys in order, for the JSON Schemas the Anthropic client sends. |
| [`github.com/standard-webhooks/standard-webhooks/libraries`](https://github.com/standard-webhooks/standard-webhooks) | `v0.0.1` | `MIT` | Svix | Verifies webhook signatures for the Anthropic client. |
| [`github.com/tidwall/gjson`](https://github.com/tidwall/gjson) | `v1.20.0` | `MIT` | Josh Baker | Reads single values out of JSON for the Anthropic and OpenAI clients. |
| [`github.com/tidwall/match`](https://github.com/tidwall/match) | `v1.2.0` | `MIT` | Josh Baker | Wildcard matching for gjson's JSON queries. |
| [`github.com/tidwall/pretty`](https://github.com/tidwall/pretty) | `v1.2.2` | `MIT` | Josh Baker | Formats JSON for gjson. |
| [`github.com/tidwall/sjson`](https://github.com/tidwall/sjson) | `v1.2.5` | `MIT` | Josh Baker | Sets single values in JSON for the Anthropic and OpenAI clients. |
| [`github.com/yosida95/uritemplate/v3`](https://github.com/yosida95/uritemplate) | `v3.0.2` | `BSD-3-Clause` | Kohei YOSHIDA | URI templates (RFC 6570) for the JSON Schema validator. |
| [`go.opentelemetry.io/auto/sdk`](https://pkg.go.dev/go.opentelemetry.io/auto/sdk) | `v1.2.2` | `Apache-2.0` | The OpenTelemetry Authors | Lets an external agent collect OpenTelemetry traces. Part of the OpenTelemetry API the AI client libraries bring in. |
| [`go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc`](https://github.com/open-telemetry/opentelemetry-go-contrib) | `v0.73.0` | `Apache-2.0 AND BSD-3-Clause` | The OpenTelemetry Authors, The Go Authors | OpenTelemetry instrumentation of gRPC calls, brought in by the Google API transport. |
| [`go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp`](https://github.com/open-telemetry/opentelemetry-go-contrib) | `v0.73.0` | `Apache-2.0 AND BSD-3-Clause` | The OpenTelemetry Authors, The Go Authors | OpenTelemetry instrumentation of HTTP calls, brought in by the Google API transport. |
| [`go.opentelemetry.io/otel`](https://github.com/open-telemetry/opentelemetry-go) | `v1.48.0` | `Apache-2.0 AND BSD-3-Clause` | The OpenTelemetry Authors, The Go Authors | OpenTelemetry API that the Anthropic and Google client libraries report their activity through. |
| [`go.opentelemetry.io/otel/log`](https://github.com/open-telemetry/opentelemetry-go) | `v1.48.0` | `Apache-2.0 AND BSD-3-Clause` | The OpenTelemetry Authors, The Go Authors | Logging part of the OpenTelemetry API. |
| [`go.opentelemetry.io/otel/metric`](https://github.com/open-telemetry/opentelemetry-go) | `v1.48.0` | `Apache-2.0 AND BSD-3-Clause` | The OpenTelemetry Authors, The Go Authors | Metrics part of the OpenTelemetry API, used by the Google client libraries. |
| [`go.opentelemetry.io/otel/trace`](https://github.com/open-telemetry/opentelemetry-go) | `v1.48.0` | `Apache-2.0 AND BSD-3-Clause` | The OpenTelemetry Authors, The Go Authors | Tracing part of the OpenTelemetry API, used by the Anthropic and Google client libraries. |
| [`google.golang.org/api`](https://github.com/googleapis/google-api-go-client) | `v0.317.0` | `BSD-3-Clause` | Google Inc., LightStep Inc., Joshua Tacoma, The Go Authors | Transport and options for Google APIs, used by the Anthropic client to reach models on Google Cloud. |

### Standard Library Extensions (golang.org/x) (2)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`golang.org/x/oauth2`](https://golang.org/x/oauth2) | `v0.38.0` | `BSD-3-Clause` | The Go Authors | OAuth 2.0 tokens for gRPC's credential support and the AI assistant's cloud providers. |
| [`golang.org/x/time`](https://golang.org/x/time) | `v0.16.0` | `BSD-3-Clause` | The Go Authors | Rate limiter used by Google's credential code and API transport. |

### Testing & Build Tooling (8)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`github.com/antihax/optional`](https://github.com/antihax/optional) | `v1.0.0` | `MIT` | Adam Hintz | Optional-parameter types for gokapi's gokrazy on-device API client. |
| [`github.com/donovanhide/eventsource`](https://github.com/donovanhide/eventsource) | `v0.0.0-20210830082556-c59027999da0` | `Apache-2.0` | eventsource authors | Reads server-sent events: the gokrazy tools stream an appliance's logs with it. |
| [`github.com/gokrazy/internal`](https://github.com/gokrazy/internal) | `v0.0.0-20260625065634-6994f9152c44` | `BSD-3-Clause` | the gokrazy authors | Helpers shared by the gokrazy build tools and their on-device API client. |
| [`github.com/google/renameio/v2`](https://github.com/google/renameio) | `v2.0.2` | `Apache-2.0` | Google Inc. | Writes files atomically for the gokrazy build tools. |
| [`github.com/mattn/go-isatty`](https://github.com/mattn/go-isatty) | `v0.0.24` | `MIT` | Yasuhiro MATSUMOTO <mattn.jp@gmail.com> | Tells whether output goes to a terminal, for the gokrazy build tools' progress display. |
| [`github.com/spf13/cobra`](https://github.com/spf13/cobra) | `v1.10.2` | `Apache-2.0` | The Cobra Authors | Command-line parser of the gokrazy build tool. |
| [`github.com/spf13/pflag`](https://github.com/spf13/pflag) | `v1.1.0` | `BSD-3-Clause` | Alex Ogier, The Go Authors | Command-line flags for the gokrazy build tool. |
| [`golang.org/x/crypto/x509roots/fallback`](https://golang.org/x/crypto/x509roots/fallback) | `v0.0.0-20261020153306-9f2b28d4331a` | `BSD-3-Clause` | The Go Authors | Mozilla's root certificates, which the gokrazy build tools put in an appliance image. |

### Go Toolchain (1)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`Go standard library and runtime`](https://github.com/golang/go) | `go1.27.5` | `BSD-3-Clause` | The Go Authors | The language runtime and standard library that every Ze binary is compiled with and links. |

### Web Interface Assets (2)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`htmx`](https://unpkg.com/htmx.org@4.0.0/) | `4.0.0` | `0BSD` | No copyright holder stated | Drives the partial page updates of the web interface and the looking glass, including the live views fed by server-sent events. |
| [`uPlot`](https://unpkg.com/uplot@1.6.32/) | `1.6.32` | `MIT` | Leon Sorokin | Draws the time-series charts of the web interface and the looking glass. |

### REST API Explorer (15)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`swagger-ui`](https://unpkg.com/swagger-ui-dist@5.32.2/) | `5.32.2` | `Apache-2.0` | SmartBear Software Inc. | Renders the interactive explorer the REST API serves for its OpenAPI description. |
| [`normalize.css`](https://github.com/necolas/normalize.css) | `7.0.0` | `MIT` | Nicolas Gallagher and Jonathan Neal | Evens out browser default styles inside the swagger-ui stylesheet the REST API explorer loads. |
| [`classnames`](https://github.com/JedWatson/classnames) | `2.5.1` | `MIT` | Jed Watson | Builds CSS class lists inside the swagger-ui script the REST API explorer loads. |
| [`deep-extend`](https://github.com/unclechu/node-deep-extend) | `0.6.0` | `MIT` | Viacheslav Lotsmanov | Merges nested objects inside the swagger-ui script the REST API explorer loads. |
| [`buffer`](https://github.com/feross/buffer) | `6.0.3` | `MIT` | Feross Aboukhadijeh | The buffer module from node.js for the browser, bundled inside the swagger-ui script the REST API explorer loads. |
| [`fast-json-patch`](https://github.com/Starcounter-Jack/JSON-Patch) | `3.1.1` | `MIT` | Joachim Wester | Applies JSON patches inside the swagger-ui script the REST API explorer loads. |
| [`repeat-string`](https://github.com/jonschlinkert/repeat-string) | `1.6.1` | `MIT` | Jon Schlinkert | Repeats strings inside the swagger-ui script the REST API explorer loads. |
| [`dompurify`](https://github.com/cure53/DOMPurify) | `3.3.2` | `Apache-2.0 OR MPL-2.0` | Dr.-Ing. Mario Heiderich, Cure53 | Sanitises the HTML that the swagger-ui script of the REST API explorer renders from API descriptions. |
| [`ieee754`](https://github.com/feross/ieee754) | `1.2.1` | `BSD-3-Clause` | Fair Oaks Labs, Inc. | Reads and writes IEEE 754 numbers in binary buffers inside the swagger-ui script the REST API explorer loads. |
| [`js-yaml`](https://github.com/nodeca/js-yaml) | `4.1.1` | `MIT` | Vitaly Puzrin | Parses YAML API descriptions inside the swagger-ui script the REST API explorer loads. |
| [`safe-buffer`](https://github.com/feross/safe-buffer) | `5.2.1` | `MIT` | Feross Aboukhadijeh | Provides a safe buffer interface inside the swagger-ui script the REST API explorer loads. |
| [`react`](https://github.com/facebook/react) | `18.3.1` | `MIT` | Facebook, Inc. and its affiliates | The component library the swagger-ui script of the REST API explorer is built with. |
| [`react-dom`](https://github.com/facebook/react) | `18.3.1` | `MIT` | Facebook, Inc. and its affiliates | Renders the React components of the swagger-ui script the REST API explorer loads into the page. |
| [`scheduler`](https://github.com/facebook/react) | `0.23.2` | `MIT` | Facebook, Inc. and its affiliates | Schedules React's rendering work inside the swagger-ui script the REST API explorer loads. |
| [`use-sync-external-store`](https://github.com/facebook/react) | `1.4.0` | `MIT` | Meta Platforms, Inc. and affiliates | Connects React components to shared state inside the swagger-ui script the REST API explorer loads. |

### Copied and Ported Source (2)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`gokrazy FAT writer`](https://github.com/gokrazy/internal) | not versioned | `BSD-3-Clause` | the gokrazy authors | Writes the FAT16B file system images of the appliance ISO installer, copied from gokrazy's internal package because Go does not allow importing it. |
| [`ExaBGP`](https://github.com/Exa-Networks/exabgp) | `f9bfb853b924e97deba646b0bd50693ab07c4f3e` | `BSD-3-Clause` | Exa Networks Limited, Thomas Mangin, Nikita Shirokov, Orange, Alcatel-Lucent, Job Snijders, Evelio Vila, Hiroki Shirokura | The source of the API text and JSON formats and the tables the ExaBGP bridge ports, so scripts written for ExaBGP run against Ze. |

### Registry and Profile Data (2)

| Name | Version | Licence | Copyright | Why it is there |
| --- | --- | --- | --- | --- |
| [`Moby default seccomp profile`](https://github.com/moby/profiles) | `f862455628f78f84c937e967e4a03902fb1dee11` | `Apache-2.0` | No copyright holder stated | The default system-call filter of a container, which Ze's container runtime derives its own seccomp profile from. |
| [`IANA protocol registries`](https://www.iana.org/protocols) | `2025-10-09` | `CC0-1.0` | No copyright holder stated | The IPv4 and IPv6 special-purpose address registries Ze embeds to recognise special-purpose addresses. |
