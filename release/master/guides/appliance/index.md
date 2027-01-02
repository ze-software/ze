# VM Appliance

Build a bootable VM image with Ze baked in using [gokrazy](https://gokrazy.org/). The default target is x86_64, and `image.arch` in `appliance.json` selects another architecture for `./bin/ze-host appliance build`. At runtime, the appliance is minimal: Linux kernel, gokrazy init, and Ze as the only application, with no package manager, no general shell (except authenticated emergency serial console), no unused distro daemons, and automatic process supervision.

It runs on Intel-based hardware, such as a mini PC, on Proxmox VMs, or in QEMU for testing.
<!-- source: deploy/appliance/ze/config.json -- Packages, KernelPackage, Environment -->

## Prepare the build-host command

Work from the Ze source checkout with Go and Git installed. Build the native
host driver and select the patched Go environment before the image commands:

```bash
./le build host-driver
GOROOT="$(./le go stdpatch goroot)"
export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH"
```

The examples below use `./bin/ze-host`, which runs on the build machine and carries
the appliance and PXE provisioning commands. The ordinary `./ze` launcher builds
the Linux daemon; it does not carry `appliance`. Build kernels and cold-cache
images on a host matching the image architecture. Binaries can be cross-built,
but selecting another `image.arch` does not make a foreign kernel build possible.
<!-- source: internal/le/build/hostdriver/hostdriver.go -- Answer, RuntimeKernelBuild -->
<!-- source: internal/le/build/compile/build.go -- HostTags, HostBinary, hostPlan -->
<!-- source: internal/appliance/cmd_build.go -- requirePatchedTree, buildOne -->
<!-- source: internal/appliance/runtimekernel.go -- ImageRuntimeKernelTree -->

## What's in the image

| Component | Purpose |
|-----------|---------|
| Linux kernel | Boot and hardware drivers |
| [gokrazy](https://gokrazy.org/) init | Starts Ze, supervises it, seeds entropy |
| Ze | BGP daemon with DHCP client and all internal plugins |
| VPP bundle | Ze's pinned self-contained VPP runtime under `/usr/lib/ze/vpp` (selected via `ZE_FOLDER=/usr/lib/ze`), unless the appliance [opts out](#an-image-without-vpp) |
| ze-serial-shell | Authenticated emergency shell on serial console (login required) |

When building an image, `./bin/ze-host appliance build` places Ze's pinned VPP bundle at `/usr/lib/ze/vpp` in the read-only root filesystem and sets `ZE_FOLDER=/usr/lib/ze` so Ze starts VPP directly with no external package. The appliance runs VPP from these files, which Ze checks before each start, and not [from memory](../vpp/index.md#how-vpp-runs-from-memory) as on other Linux hosts. Before writing anything, the builder verifies that the cached bundle exists for the target architecture (refusing a cold cache with `./le build vpp bundle arch <arch>`) and refuses any packed root filesystem that exceeds its GPT partition capacity, naming both measured byte counts.
<!-- source: internal/appliance/instance/bundle.go -- addVPPBundle -->
<!-- source: internal/appliance/vppbundle.go -- CachedVPPBundle -->
<!-- source: internal/component/vpp/bundle.go -- resolveVPPSource, checkVPPFiles -->
<!-- source: internal/appliance/rootsize.go -- CheckApplianceRootSize, ValidateRootSize -->

The image also includes gokrazy's optional `cmd/heartbeat` telemetry client. When passed `-gus_server <address>`, `cmd/heartbeat` posts machine metadata to that server every minute; Ze passes no `-gus_server` flag in `deploy/appliance/ze/config.json`, so `cmd/heartbeat` exits immediately at boot (status 125) without contacting any server or feeding a watchdog. `TestApplianceHeartbeatHasNoServer` guards against adding `-gus_server` to the appliance configuration. <!-- doc-links: ignore (cmd/heartbeat is gokrazy's upstream telemetry package, not a Ze path) -->
<!-- source: deploy/appliance/ze/config.json -- GokrazyPackages, PackageConfig -->
<!-- source: internal/appliance/heartbeat_config_test.go -- TestApplianceHeartbeatHasNoServer, checkHeartbeatHasNoServer -->

Ze owns network configuration in the appliance. The gokrazy default DHCP and
NTP packages are excluded from the image; the shipped Ze seed template enables
interface DHCP auto-discovery with `set interface dhcp-auto true` and leaves Ze
NTP disabled (`set environment ntp enabled false`) until the operator enables it
in Ze config.

The root filesystem is read-only (SquashFS). Persistent data lives on a separate ext4 partition mounted at `/perm`.

## Prerequisites

Install once on the build machine.

macOS:

```bash
brew install e2fsprogs    # ext4 filesystem tools
brew install qemu         # VM runtime (testing only)
```

Linux:

```bash
sudo apt-get install -y e2fsprogs qemu-system-x86   # Debian, Ubuntu
sudo dnf install -y e2fsprogs qemu-system-x86       # Fedora
```

The build requires e2fsprogs 1.43 or later with all four tools (`mkfs.ext4`,
`debugfs`, `tune2fs`, and `e2fsck`), failing and naming any missing tool. The
native builder resolves each tool independently from the Homebrew keg, standard
sbin directories, and `PATH`.
<!-- source: internal/appliance/cmd_build.go -- ResolveE2FSTool, missingE2FSToolsError -->
<!-- source: internal/appliance/diskverify.go -- verifyE2fsck -->

For appliance ISO creation, install `grub-mkstandalone` (or `grub2-mkstandalone`)
with the GRUB EFI modules for the target (`x86_64-efi` or `arm64-efi`), plus
`xorriso`. `./bin/ze-host appliance iso` checks those tools and modules before it
stages an ISO. On macOS, build the ISO on a Linux host: see
[ISO prerequisites](#iso-prerequisites).
<!-- source: internal/appliance/cmd_iso.go -- resolveISOBuilder, checkISOPrerequisites -->
<!-- source: internal/appliance/iso_modules.go -- checkISOGRUBModules -->

The vendored gokrazy command (`github.com/gokrazy/tools/gok`) runs in process.
`./bin/ze-host appliance build` calls it directly. A developer runs it with
`./le build gokrazy <gok args>`, which uses the checked-in module cache, forbids
network module lookups, and builds `overwrite` from a prepared copy of the
instance under `tmp/`. No separate gokrazy installation or
first-party script is required.

The image's ze compiles only against Ze's patched standard library, so the build
runs under the patched GOROOT. `./le build gokrazy` inherits it from le.
`./bin/ze-host appliance build` refuses unless its environment already selects it: `GOROOT`
set to the tree, `GOTOOLCHAIN=local`, and `$GOROOT/bin/go` first on `PATH`. The
refusal ends with the command line that sets all three:

```
GOROOT="$(./le go stdpatch goroot)" && export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH" && ./bin/ze-host appliance build <name>
```
<!-- source: internal/appliance/cmd_build.go -- runGokInProcess -->
<!-- source: internal/le/build/gokrazy/gokrazy.go -- Run -->

## First-time setup

Initialize the named appliance before its first build:

```bash
./bin/ze-host appliance init edge-01
```

If the box has a hardware model, name the model. `init` takes the architecture
from it, and the installer kernel profile is read from the model file. The first
command prints the names. Run both from the top of the Ze source tree, because
the models are files of it:

```bash
./bin/ze-host appliance model list
./bin/ze-host appliance init --model <model> edge-01
```

A config file names a model with `image.model`. An appliance with no model, or
with `generic`, uses the builder's defaults. `init`, `build`, `iso` and `kernel`
refuse an appliance whose `image.arch` is not the architecture of its model.
<!-- source: internal/appliance/cmd_init.go -- runInit, initModel -->
<!-- source: internal/appliance/config.go -- checkArchAgainstModel, installerKernelProfile -->

The build resolves pinned system packages through the Go module graph.
<!-- source: deploy/appliance/ze/builddir/github.com/gokrazy/gokrazy/go.mod -- pinned gokrazy version -->

## Runtime Kernel Requirements

The runtime kernel is pinned by two manifests, `deploy/kernel/runtime/kernel.require`
and `deploy/kernel/runtime/runtime.require`. Each is
checked against the resolved config after the build, and `enforce_required_symbols`
accepts `=y` alone. A Kconfig answer of `m` therefore fails the BUILD rather than
shipping an appliance where a feature Ze accepts in config cannot work. Runtime
images also package the matching module tree; a module from a stock distribution
is not a substitute for that kernel's modules.
<!-- source: internal/appliance/kernelbuilder/worker.go -- copyRuntimeOutputs -->
<!-- source: internal/appliance/instance/kernelpkg.go -- assembleKernelPackage -->

Each symbol has a producer in Ze rather than a test that wanted it.

| Group | Symbols | Producer in Ze |
|-------|---------|----------------|
| Subscriber | `PPP`, `PPPOL2TP`, `PPPOE`, `L2TP`, `L2TP_V3` | The L2TP LNS, and the PPPoE server and client |
| Firewall | `NF_TABLES`, `NF_TABLES_INET`, `NF_TABLES_IPV4`, `NF_TABLES_IPV6`, `NF_CONNTRACK`, `NF_NAT`, `NFT_CT`, `NFT_NAT`, `NFT_MASQ`, `NFT_REDIR`, `NFT_LIMIT`, `NFT_LOG`, `NFT_REJECT`, `NF_FLOW_TABLE`, `NF_FLOW_TABLE_INET`, `NFT_FLOW_OFFLOAD` | The nftables backend, and `translatePolicy` (`internal/plugins/copp/translate.go`), which returns `FamilyInet` unconditionally. Without `NF_TABLES_INET` the kernel answers EOPNOTSUPP, `Apply`'s flush fails, the firewall plugin fails startup, and the daemon exits. The three flowtable symbols carry a table's `flowtable` and a term's `flow-offload` action (`applyFlowtable`); without them the kernel answers ENOENT and refuses the whole table |
| Tunnels | `NET_IPGRE_DEMUX`, `NET_IPGRE`, `IPV6_GRE`, `NET_IPIP`, `IPV6_TUNNEL`, `IPV6_SIT`, `VXLAN` | The nine tunnel kinds `ze-iface-conf.yang` models. Six symbols plus the GRE demux gate. Measured cost: vmlinuz 16352256 to 16450560 bytes, +0.60% |
| SRv6 | `IPV6_SEG6_LWTUNNEL` | The kernel FIB backend's Service SID routes: `buildSEG6Encap` (`internal/plugins/fib/kernel/nexthop_linux.go`) installs each RFC 9252 service route as a seg6 encap-mode lightweight tunnel. Without it the kernel answers EOPNOTSUPP and no SRv6 service route is installed |
| Policy routing | `IP_MULTIPLE_TABLES`, `IPV6_MULTIPLE_TABLES`, `IP_ROUTE_MULTIPATH` | The policy-routing engine. Without `IPV6_MULTIPLE_TABLES` the kernel folds every table id into the main table and says nothing |
| Traffic control | `NET_SCH_HTB`, `TBF`, `FQ_CODEL`, `HFSC`, `FQ`, `SFQ`, `NETEM`, `PRIO`, `INGRESS`, `NET_CLS_U32`, `NET_CLS_FW`, `NET_CLS_MATCHALL`, `NET_ACT_MIRRED`, `NET_ACT_POLICE` | Class of service, rate limiting, and mirroring; subscriber upload rates use the police action through `shaper.applyTC` and `ingressPolicerFilter` |
| Interfaces and VPN | `DUMMY`, `VETH`, `MACVLAN`, `VLAN_8021Q`, `INET_ESP`, `INET6_ESP`, `XFRM_STATISTICS`, `HUGETLBFS`, `BPF_SYSCALL`, `BPF_JIT` | Interface creation, IPsec, VPP hugepages, and the eBPF surfaces |
| IPsec and WireGuard | `XFRM_USER`, `XFRM_INTERFACE`, `XFRM_MIGRATE`, `INET_AH`, `INET6_AH`, `WIREGUARD`, `CRYPTO_CBC`, `CRYPTO_DES`, `CRYPTO_NULL`, `CRYPTO_GCM`, `CRYPTO_CHACHA20POLY1305`, `CRYPTO_SHA1`, `CRYPTO_SHA256`, `CRYPTO_SHA512` | Every SA install (XFRM netlink messages), route-based IPsec, MOBIKE, OSPFv3 authentication, WireGuard links, and one symbol for each ESP transform Ze can install, so every cipher Ze accepts in config is carried by the kernel |
| Container networking | `BRIDGE`, `BRIDGE_NETFILTER`, `VETH`, `NFT_FIB`, `NFT_FIB_IPV4`, `NFT_FIB_IPV6`, `NFT_FIB_INET`, `NF_NAT`, `NFT_NAT`, `NFT_MASQ` | `zcn-NAME` container bridges and `zc-INDEX-SLOT` veth links, outbound masquerading and published-port translation (`ze_container`/`ze_container6`), and `destination-local` FIB address-type matching (`internal/plugins/container/register_network_kernelcap_linux.go`). `BRIDGE` and `BRIDGE_NETFILTER` are pinned in `runtime.require` (shared with the Docker manifest entries; bridged same-network filtering with `bridge-nf-call-iptables=1` and `bridge-nf-call-ip6tables=1` is verified on Linux `7.3.0-ze` by `test/container/container-network-same-network-filter.ci`); `VETH` and `NFT_FIB` are pinned in `runtime.require`; `NFT_FIB_IPV4`, `NFT_FIB_IPV6`, `NFT_FIB_INET`, `NF_NAT`, `NFT_NAT`, and `NFT_MASQ` are pinned in both `kernel.require` and `runtime.require` |
| Persistent storage | `EXT4_FS`, `QUOTA`, `QFMT_V2` | Mounting the `/perm` ext4 partition read-write with project quota support (`internal/appliance/permformat`). `QUOTA` and `QFMT_V2` must be built in (`=y`) because ext4's hidden quota inodes use the vfsv1 format |

`CONFIG_NET_UDP_TUNNEL` and `CONFIG_TUN` are `=y` in the config fragment and
are not pinned in a manifest.
<!-- source: deploy/kernel/runtime/runtime.require -- runtime requirements -->
<!-- source: deploy/kernel/runtime/kernel.require -- base requirements -->
<!-- source: internal/appliance/kernelbuilder/worker.go -- enforceRequiredSymbols -->

## Hardware drivers

The appliance kernel holds some drivers in the kernel itself and loads the
others from the image when the device is present.

| Kind | Where the driver is | Examples |
|------|---------------------|----------|
| Virtual NICs and disks | In the kernel | virtio network and block devices, the Xen guest network and block devices |
| Storage and boot devices | In the kernel | NVMe, SATA/AHCI, SCSI disks, USB storage, the console |
| Every networking feature Ze configures | In the kernel | Routing, firewall, IPsec, WireGuard, MPLS, traffic control, PPP/L2TP, tunnels |
| Physical hardware | Loaded when the device is present | Physical NICs and their PHYs, wireless, sound, Intel graphics, board sensors |

A networking feature never waits for a driver to load. A virtual machine loads
no driver for hardware it does not have.
<!-- source: deploy/kernel/runtime/runtime.config -- CONFIG_VIRTIO_NET, CONFIG_BLK_DEV_NVME, CONFIG_E1000E, CONFIG_CFG80211, CONFIG_SND_HDA_INTEL, CONFIG_DRM_I915, CONFIG_SENSORS_K10TEMP -->

**The load happens one time, when Ze starts.** Ze reads which devices are
present, loads the driver of each one, and only then lists the interfaces. Ze
does not watch for new devices after that:

- A card added while the appliance runs has no driver and no interface. Its
  driver loads the next time Ze starts.
- A device that registers its interface late (a USB NIC, or a driver that waits
  for firmware) can appear after Ze has listed the interfaces. Ze sees the new
  interface, but applies the configuration you wrote for it only at the next
  commit.
<!-- source: internal/plugins/coldplug/coldplug.go -- coldplug -->
<!-- source: internal/plugins/coldplug/register_linux.go -- coldplugOnAppliance -->
<!-- source: cmd/ze/startprep/startprep.go -- Register, Run -->
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass, the skip of an absent ethernet entry -->

**When a driver does not load, the appliance still starts.** Only the device
that needs the driver is missing. Ze writes one warning in its log for each
problem. Every warning has `code=doctor-module-missing`, a `fix` field with the
next step, and, when it is about one driver, a `module` field with the driver
name and a `device` field with the device that asked for it.

| Log message | The `fix` it names |
|-------------|--------------------|
| `a kernel driver module did not load, so the device that needs it has no driver` | `read the module's own reason in the kernel log: show system kernel log \| limit level warning` |
| `a kernel driver module was not loaded because a module it needs did not load` | The same. The `needs` field names the module that failed first |
| `a present device needs a kernel module the module index does not hold, so the device has no driver` | `on the build machine, rebuild the appliance image so its /lib/modules tree is whole and push it: ./bin/ze-host appliance build <name> then ./bin/ze-host appliance push <name>` |
| `the kernel module index cannot be read, so no driver module is loaded for the devices present` | The same rebuild |
| `a kernel driver module is compressed, and Ze loads only uncompressed modules, so its device has no driver` | `on the build machine, build the kernel with CONFIG_MODULE_COMPRESS_NONE=y, then rebuild the appliance image and push it: ./bin/ze-host appliance build <name> then ./bin/ze-host appliance push <name>` |

For the first two, run this on the appliance. The kernel prints why it refused
the module:

```
show system kernel log | limit level warning
```

For the others, rebuild the image on the build machine and push it:

```bash
./bin/ze-host appliance build <name>
./bin/ze-host appliance push <name>
```
<!-- source: internal/plugins/coldplug/coldplug.go -- coldplug, planner.add, runPlan, fixKernelLog, fixRebuild, fixUncompressed -->
<!-- source: internal/plugins/host-cmd/cmd/show_kernel_log.go -- registerKernelLogMetadata, the limit level pipe -->
<!-- source: internal/appliance/register.go -- the appliance root command -->

**A `ze` installed on a distribution Linux loads no driver.** Only the appliance
image carries this step, and it runs only where the image sets
`ze.gokrazy.enabled`. On a distribution, the distribution loads the drivers with
its own tools, normally udev.
<!-- source: cmd/ze/setup_features_appliance.go -- the coldplug blank import, under ze_appliance -->
<!-- source: internal/plugins/coldplug/register_linux.go -- applianceKey, coldplugOnAppliance -->

The design is in
[Hardware kernel profiles](https://github.com/ze-software/ze/blob/main/docs/architecture/appliance/kernel-profiles.md),
"Built in or loadable" and "Loading driver modules on the device".

## VPN Kernel Tests

`./le test qemu vpn-kernel` boots Ze's docker-host image with its own
kernel and base, on the host's native architecture. It uses the shared
Docker lab transport: KVM on Linux or HVF on macOS, never a stock guest or
foreign-architecture emulation. This is a manual kernel test, not a check
of the default appliance image's packaged config.
<!-- source: internal/le/test/qemu/vpnproof.go -- runVPNKernelHere -->
<!-- source: internal/le/test/qemu/dockerlab.go -- runDockerLab -->

The action runs AES-GCM, AES-CBC/SHA256, ChaCha20-Poly1305, 3DES/SHA1 and
NULL/SHA256 against strongSwan. The IPsec checks require installed SAs and
received tunnel traffic. A separate pair of Linux WireGuard peers must
complete a handshake and pass a ping, with received bytes at both ends.
<!-- source: internal/le/test/deployment/vpnproof.go -- runVPNKernelAt -->
<!-- source: internal/le/interoplab/ipsec/vpnproof.go -- checkESPKernel -->
<!-- source: internal/le/interoplab/ipsec/helpers.go -- verifyESPDirectionsToward -->
<!-- source: internal/le/test/deployment/wireguardproof.go -- checkWireGuardProof -->

Before services start, the disposable guest disables module loading,
refuses any preloaded module, and removes its `/sbin/modprobe` helper.
The shipped image and any existing Docker host are unchanged. The host
checks the emitted kernel config against both requirement manifests;
the WireGuard step checks the guest root again, not the container root.
<!-- source: internal/le/test/qemu/vpnproof.go -- vpnGuestPreparation, vpnKernelConfig -->
<!-- source: internal/le/test/qemu/dockerlab.go -- dockerLabGuest.cidataFiles -->
<!-- source: internal/le/test/deployment/wireguardproof.go -- checkWireGuardProof -->

The WireGuard step proves kernel traffic, not Ze's configuration-commit
path. An amd64 run does not replace the required arm64/HVF run, and no
result is implied by the command's presence.
<!-- source: internal/le/test/deployment/vpnproof.go -- vpnKernelReport -->

## L2TP Kernel Support

Ze's L2TP LNS path needs kernel PPPoL2TP support in the appliance runtime
kernel: `CONFIG_PPP`, `CONFIG_PPPOL2TP`, `CONFIG_L2TP`, and
`CONFIG_L2TP_V3`. The shared runtime test kernel also keeps `CONFIG_PPPOE`
built in for PPPoE evidence. The appliance image boots this kernel, so every
image carries these options. To fill the cache before a build, on an amd64
host:

```bash
./bin/ze-host appliance kernel --target runtime --arch amd64
```

A kernel is built only on a host of its own architecture, so the arm64 kernel
is built on an arm64 host (a Mac, for example). Select the QEMU builder there
when Docker is absent:

```bash
./bin/ze-host appliance kernel --target runtime --arch arm64 --builder qemu
```

On a host of the other architecture both commands are refused before anything
starts. To build an image for another architecture, build it on a host of that
architecture, or set `image.arch` to the host's in the appliance's config file;
the refusal names that file and ends with the build command to run.
An appliance with a hardware model keeps the architecture of its model, so its
refusal ends with the commands that export it, import it on the other host and
build it there. `kernel <name>` for the installer target ends with the command
that builds that kernel on the other host.
<!-- source: internal/appliance/cmd_kernel.go -- forModel, forConfig -->
`./le build gokrazy` with `GOARCH` naming another architecture is refused the
same way, and ends with the same command run with `GOARCH` set to the host's.
This is the kernel every appliance image boots, and no other kernel can reach
an image. `./bin/ze-host appliance build` and `./le build gokrazy` resolve it for the
image's architecture themselves: from the cache when an entry is there, else by
building it, so these commands only fill the cache ahead of a build. A cold
cache also builds the kernel before the image. It needs network access to
kernel.org and Docker or QEMU on a host of the image's architecture.
<!-- source: internal/le/build/gokrazy/gokrazy.go -- prepareArgs -->
<!-- source: internal/appliance/runtimekernel.go -- RuntimeKernelTree -->

`image.kernel-profile` selects the installer kernel. When it is empty, the
profile of the appliance's hardware model does, or `qemu`. Appliance images use the
shared `runtime` profile for their architecture. The installer `qemu` fragment
requests virtio drivers and is merged onto Linux `defconfig`, which can enable
additional drivers. The emitted kernel configuration records the complete
driver selection.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel -->
<!-- source: internal/appliance/runtimekernel.go -- RuntimeKernelTree -->
<!-- source: internal/appliance/kernelbuilder/worker.go -- RunWorker -->

`./bin/ze-host appliance kernel --target runtime` calls the Go driver in
`internal/appliance/kernelbuilder`. The driver reads
`internal/appliance/kernel.version`, selects Docker or QEMU, resolves the
tracked config fragments and `.require` manifests, and writes the runtime
kernel tree. The Go worker enforces every required symbol before the artifact
can be used.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- Build -->
<!-- source: internal/appliance/kernelbuilder/worker.go -- RunWorker -->

On a Linux runner with QEMU, `xl2tpd`, `pppd`, `/dev/ppp`, and PPPoL2TP kernel
support, the deployment test target builds an L2TP-enabled appliance image and
drives a real LAC against it:

```bash
./le test deployment gokrazy-l2tp-ppp
```

The test image is built from a temporary gokrazy instance config so the normal
appliance config is left unchanged. It disables IPv6CP in that test image
because the current static L2TP pool is IPv4-only. Set
`ZE_GOKRAZY_SKIP_BUILD=1` to run against an existing `tmp/deploy/appliance/ze.img` that
was already built with the L2TP test template, the test runtime environment,
and an L2TP-capable kernel: skip-build bypasses the test's check of the
runtime kernel cache, and an image whose kernel lacks PPPoL2TP crash-loops at
first boot instead of serving.
<!-- source: deploy/kernel/runtime/runtime.config -- Ze L2TP/PPP kernel config -->
<!-- source: internal/appliance/cmd_kernel.go -- runKernel -->
<!-- source: internal/le/test/deployment/actions.go -- Answer -->

## Build an image

Build the appliance initialized above. If starting here, first run
`./bin/ze-host appliance init edge-01` once:

```bash
./bin/ze-host appliance build edge-01
```

The named appliance keeps its config and secrets between builds. The build
assembles its ZeFS seed artifact, builds the disk image through vendored gokrazy,
formats the persistent partition, injects `database.zefs`, and writes the build
manifest. Seed assembly uses the explicit blob-artifact storage API, so image
building continues to produce the same blob format.

```bash
./bin/ze-host appliance show edge-01
./bin/ze-host appliance config edge-01 --merged
```

<!-- source: internal/appliance/main.go -- applianceCommands -->
<!-- source: internal/appliance/cmd_build.go -- runBuild, buildOne -->

## Test in QEMU

```bash
./bin/ze-host appliance run edge-01
```

The command boots the named image in QEMU. Quit QEMU with **Ctrl-A X**.
<!-- source: internal/appliance/cmd_run.go -- runRun -->

### The gokrazy management UI

Ze's authenticated web UI shows the gokrazy management UI at `/gokrazy/`. The
proxy reads gokrazy's password from its standard password-file locations and
adds it to each request it forwards. gokrazy knows only that one credential, and
it opens every gokrazy handler, the image update included. Ze's own
authorization therefore decides what each web account reaches: the proxy
forwards a gokrazy page only when the account's authorization profile grants
the Ze command that does the same thing on the device. A refused request never
reaches gokrazy and never carries the password.

| gokrazy page | Methods | Granted by the Ze command | Profile section |
|--------------|---------|---------------------------|-----------------|
| `/gokrazy/`, `/gokrazy/status`, `/gokrazy/log`, `/gokrazy/assets/...` | GET, HEAD | `show status` | `run` |
| `/gokrazy/update/...` | any | `update system firmware apply` | `edit` |
| `/gokrazy/reboot` | any | `request reboot` | `edit` |
| `/gokrazy/stop`, `/gokrazy/restart` | any | `request shutdown` | `edit` |
| `/gokrazy/divert`, `/gokrazy/uploadtemp/...` | none | never forwarded | |
| `/gokrazy/poweroff` | none | never forwarded | |

The built-in `read-only` profile therefore sees the status pages and nothing
that changes the device, and `admin` reaches every forwarded page. A page not
in the table, a path that is not clean (`..`, a doubled slash) and a write to a
read-only page are refused too. `divert` and `uploadtemp` start a program
uploaded through the browser, outside the image the appliance was built from,
so no profile grants them: to change the software, push an image with
`./bin/ze-host appliance push <name>`. `poweroff` is refused for every account,
`admin` included, because no Ze command powers off the device, so no profile
entry can grant it. To take the device down, restart it with `request reboot`,
or use the device's own power control. `stop` and `restart` act on a program
gokrazy supervises, and on the appliance that program is Ze. Stopping it is
what `request shutdown` does there, so that one command grants both pages.
A refusal names the Ze command the page needs,
so an administrator knows which entry to allow (see
[authorization.md](../authorization/index.md)).
<!-- source: internal/component/gokrazy/gate.go -- forwardedPages, refusedPages, pageFor -->
<!-- source: internal/component/gokrazy/gokrazy.go -- handlerWithAuth -->
<!-- source: internal/component/web/register_gokrazy.go -- /gokrazy route -->
<!-- source: internal/component/web/rbac.go -- authorizeRequest -->
<!-- source: internal/core/gokrazyutil/gokrazyutil.go -- ReadPassword -->

## Deploy to hardware

Write the image to a USB drive or internal disk of the target machine.

> **Warning: `dd` erases the whole disk you name, without asking.** Every
> partition and operating system on it is lost, a finished Ze install and its
> `/perm` included. Check the device name twice. To reinstall and keep `/perm`,
> use the [installer ISO](#iso-installer-media) or the network install.

Use the exact `.img` path printed by the named build's `image ready:` line.
Named builds write into the selected appliance directory, normally
`~/.config/ze/appliances/edge-01/`; `tmp/deploy/appliance/ze.img` belongs to other build
and test workflows. Set `ZE_IMAGE` to the named image you just built, verify
its accompanying `.sha256` file, and identify the target device before writing.
<!-- source: internal/appliance/cmd_build.go -- buildOne -->
<!-- source: internal/appliance/resolve.go -- ResolveDir, AppliancePath -->

```bash
ZE_IMAGE='/absolute/path/from-image-ready/ze-YYYYMMDD-HHMMSS.img'

# Linux
sudo dd if="$ZE_IMAGE" of=/dev/sdX bs=4M status=progress

# macOS
sudo dd if="$ZE_IMAGE" of=/dev/rdiskN bs=4m
```

Or import into Proxmox:

```bash
qm importdisk <vmid> "$ZE_IMAGE" <storage>
```

The machine boots to a serial console (115200 baud). Writing the raw image
directly leaves the persistent partition at the image's built size even on a
larger disk; see [Persistent storage](#persistent-storage) to grow it online
with `ze request system storage grow`. On first boot Ze explicitly
imports `/perm/ze/database.zefs` into `/perm/ze/database/`, logs the import, and
retires the seed as `database.zefs.replaced-*`. Subsequent starts use the live
tree. Ze gets a DHCP address and loads its active configuration from that tree.
The serial console requires authentication with the local admin credentials
before granting shell access. If the store is missing or unreadable, or the
credentials cannot be read, the login is refused with the error named. When
`admin-enabled: false` is set in the appliance config, the serial console denies
the built-in admin (fail-closed) and prints "local admin login disabled".
<!-- source: cmd/ze/login.go -- loginMain, fail-closed store and credential reads, admin-disabled check -->

## Configuration

### Seed config

The initial Ze config is stored as the seed template in
`deploy/appliance/ze/ze.conf`. `./bin/ze-host appliance assemble` uses it when no base or
per-appliance overlay exists. The seed database holds no active config that can
shadow the template, so the appliance builds its effective config on first
boot.
<!-- source: deploy/appliance/ze/ze.conf -- seed template -->
<!-- source: internal/appliance/cmd_assemble.go -- resolveSeedConfig -->

```ze
set system log level info
set environment web enabled true
set environment web server default ip 0.0.0.0
set environment web server default port 8080
set environment ssh enabled true
set environment ssh server default ip 0.0.0.0
set environment ssh server default port 22
set environment ntp enabled false
set interface dhcp-auto true
```

To change the seed config, edit `deploy/appliance/ze/ze.conf`, or use the structured
workflow's `config-base` and per-appliance `ze.conf` files.

### Runtime config

Once booted, use `ze config edit` over SSH to modify the running configuration.
Changes are stored in `/perm/ze/database/` and persist across reboots and image
updates. The daemon owns the store for its lifetime; offline maintenance must
run as the store owner after the daemon stops.

### Environment variables

Ze's environment is set in `deploy/appliance/ze/config.json` under `PackageConfig`:
<!-- source: deploy/appliance/ze/config.json -- Environment array -->

| Variable | Value | Purpose |
|----------|-------|---------|
| `ze.config.dir` | `/perm/ze` | Configuration folder containing the live `database/` tree |
| `ze.log` | `info` | Log level |
| `ze.system.log.kmsg.enabled` | `true` | Mirror logs to `/dev/kmsg` (serial console) |
| `ze.system.log.stderr.enabled` | `true` | Mirror logs to stderr (gokrazy ring buffers) |
| `ze.gokrazy.enabled` | `true` | Enables appliance auto-init fallback and the `/gokrazy/` management proxy |

The file also sets `ze.bgp.api.socketpath` and `ze.bgp.daemon.drop`. Ze reads neither
one, so they have no effect.
<!-- source: internal/component/config/environment.go -- the registered ze.bgp keys -->

### Kernel crash capture

An appliance that suffers a kernel panic reboots and tells you nothing. Root is
read-only SquashFS, the logs were in memory, and the kernel that faulted is gone.
The emergency shell on the serial console opens only after a login, so it shows
you the system after the reboot, not the crash. Crash capture asks the kernel to write its own panic message and
backtrace into a reserved memory region before it goes down, so the evidence
survives the warm reboot.

Two halves, and both are needed:

| Half | Where | What it does |
|------|-------|--------------|
| The reservation | `image.crash-dump.reserve` in the appliance config | Renders `reserve_mem=<N>M:4096:zecrash` and `ramoops.mem_name=zecrash` onto the built image's kernel command line |
| The intent | `system crash-dump enabled true` in the Ze config | Tells the running daemon to harvest the record at boot and store it as a crash report |

```json
"image": {"arch": "amd64", "size-bytes": 2147483648, "crash-dump": {"reserve": "16mb"}}
```

The reservation is a boot argument, so it takes effect at the next boot of an
image built with it, never at a config commit. `show crashes` reports the two
states separately as `configured` and `armed`, and `ze doctor` raises
`doctor-crash-capture-unarmed` while they disagree.

The reserve is 4mb to 256mb and is taken from RAM on every boot, so it is sized
for a backtrace: 16mb is the default and holds a full one. The build refuses a
value outside that range, and refuses a size that is not a whole number of
megabytes, because a reservation that silently does nothing is hard to diagnose
on the device.

The region is named rather than addressed. Size-named reservation has been in the
kernel since 6.12 and `internal/appliance/kernel.version` pins a kernel above
that floor, so no per-machine physical address is needed. The runtime kernel
carries `CONFIG_PSTORE` and `CONFIG_PSTORE_RAM`, and the build fails if either
stops resolving to `=y`: without them the kernel would accept the reservation,
take the RAM, and expose nothing to read the record back from.

Harvested records land in the crash directory, which on an appliance is
`/perm/ze/crash`. Gokrazy's A/B updates replace the root partition and leave
`/perm`, so a record survives the update that follows a crash. Records share the
`ze.crash.keep` retention count with Go panic reports, so a panic loop cannot
fill `/perm`.
<!-- source: internal/appliance/kernelargs.go -- crashDumpKernelArgs, the cmdline tokens -->
<!-- source: internal/appliance/kernelreq.go -- the pstore floor and the reserve_mem kernel floor -->
<!-- source: internal/core/crashlog/kernel_linux.go -- the pstore reader the harvest reads through -->
<!-- source: deploy/kernel/runtime/runtime.require -- CONFIG_PSTORE, CONFIG_PSTORE_RAM -->

## Updating

Push a rebuilt image to the running appliance over authenticated HTTPS:

```bash
./bin/ze-host appliance build <name>
./bin/ze-host appliance push --testboot <name>
```

Push validates the disk image, sends its root filesystem to the inactive root
slot, updates the shared boot filesystem and boot code, then reboots. It keeps
the device's disk identities and persistent configuration. `--testboot` asks
gokrazy for a temporary boot of the new root, with the previous root selected
for a subsequent reboot. It does not verify routing health. Use `--no-reboot`
to schedule the restart separately.

After `--no-reboot`, the device refuses another push until it reboots, because
the next boot already starts the root slot that push would write. A push whose
switch or testboot step failed has the same effect. You cannot replace a pushed
image before the device has booted it. Reboot the device, wait until it answers,
then push again:

```bash
ssh -p <ssh-port> <username>@<device-address> "request reboot"
```
<!-- source: internal/appliance/cmd_push.go -- runPush, doPushUpdater -->
<!-- source: third_party/gokrazy/patches/signed-update.patch -- rebootFirstRefusal, handleCommit -->
<!-- source: internal/appliance/push_image.go -- readPushImage -->

The two root slots protect the previous root filesystem. The boot filesystem
is shared, so keep installer media and a configuration/secret backup for an
interrupted boot write. A partition-layout change requires reinstalling the
disk image rather than an OTA push.
<!-- source: internal/appliance/push_image.go -- bounded boot/root/MBR payloads -->

Before the update, record the running version and archive the active configuration
using the [lifecycle guide](../lifecycle/index.md). Keep the named appliance's secrets and
the previous image. After reboot, query the appliance through its SSH management
endpoint, using its provisioned address, SSH port and credentials:

```bash
ssh -p <ssh-port> <username>@<device-address> "show version | extensive"
ssh -p <ssh-port> <username>@<device-address> "show doctor"
```
<!-- source: internal/component/ssh/ssh.go -- execMiddleware -->
<!-- source: internal/component/cmd/show/version.go -- handleShowVersion, drawShowVersionExtensive -->
<!-- source: internal/component/doctor/cmd/show.go -- HandleDoctor -->

Compare the returned version with the selected image, then verify the hostname,
committed configuration, peers and routes. A completed upload alone does not
establish that the new runtime is reachable or routing correctly.
<!-- source: internal/appliance/cmd_push.go -- pushOne, doPushUpdater -->
<!-- source: internal/le/test/qemu/install_ota.go -- executeApplianceOTA -->

For a `--testboot` update, a subsequent reboot selects the previous root slot.
Check the version and retained configuration again after recovery.

To keep the tested image, sign it again and push it without `--testboot`. The
second push needs a new signature because the device refuses a statement that is
not newer than the last one it accepted, and the test push used the first one.
Reboot the device first: during the test boot it runs from the slot that the
push would write, so it refuses every update until it reboots. The push then
replaces the tested slot and leaves the previous root in the other one. An image
from before this check does not refuse, and a push during its test boot
overwrites the system that runs. Wait until the device answers before you push:

```bash
ssh -p <ssh-port> <username>@<device-address> "request reboot"
./bin/ze-host appliance sign image <name> ~/.config/ze/appliances/<name>/ze-YYYYMMDD-HHMMSS.img
./bin/ze-host appliance push --image ze-YYYYMMDD-HHMMSS.img <name>
```
<!-- source: third_party/gokrazy/patches/signed-update.patch -- checkIssuedFloor, targetSlotRefusal, runsFromPartition -->
<!-- source: internal/appliance/cmd_sign.go -- runSignImage -->

A `push` without `--testboot` selects the new root persistently. Both modes leave the persistent store
in place; a root-slot recovery does not undo configuration edits. The
[installation guide](../ze-install/index.md#choose-a-deployment-path) states the architecture
and deployment checks completed so far.
<!-- source: internal/appliance/cmd_push.go -- doPushUpdater -->
<!-- source: internal/le/test/qemu/install_ota.go -- executeApplianceOTA -->

## Removing an appliance

Before retiring an appliance, back up its live store using the
[Operations guide](../operations/index.md#offline-data-access) and keep the backup outside
the disk you will remove. Also [export the named appliance directory](#disaster-recovery-exportimport)
to retain its build configuration and secrets. Appliance exports exclude disk
images and ZeFS databases, so keep the live-store backup separately.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataBackup -->
<!-- source: internal/appliance/cmd_export.go -- exportAppliance, tarApplianceInto, shouldExcludeFromExport -->

Use the [graceful stop procedure](../lifecycle/index.md#choose-the-right-action), then
power off the VM or physical device. Wait for shutdown to finish before removing
its storage.
<!-- source: cmd/ze/hub/drain.go -- runStopDrain -->

For a VM, remove its definition through the hypervisor and explicitly choose
whether to retain or delete the associated disks. The QEMU command uses the
selected `.img` file as its writable disk; retaining that file keeps the device's
stored state. For dedicated hardware, boot the replacement system's installer
and identify the appliance disk before overwriting it. Follow the storage
device's erasure procedure before disposing of it or transferring it to another
owner.
<!-- source: internal/appliance/cmd_run.go -- buildQEMUCommand -->

Retained disks, appliance directories, seeded images and installer ISOs contain
configuration and authentication material. Protect any copies kept for recovery,
and revoke credentials that should no longer grant access after retirement.
<!-- source: internal/appliance/cmd_assemble.go -- assembleZeFS -->
<!-- source: internal/appliance/cmd_build.go -- injectZeFS -->
<!-- source: internal/appliance/cmd_iso.go -- stageISO -->

## Architecture notes

### Internal plugins only

The image has no `/bin/sh` and no PATH. Its one shell is the emergency shell that the serial console opens after a login, at `/usr/local/bin/ze-recovery-shell`, and Ze does not use it to start plugins. Ze's external plugin mechanism (which uses `/bin/sh -c` to fork processes) does not work. All Ze plugins (bgp-rib, bgp-gr, bgp-adj-rib-in, etc.) are compiled into the ze binary as internal plugins and run as goroutines. This is the default and covers all standard BGP functionality.
<!-- source: internal/component/plugin/process/process.go -- startExternal uses /bin/sh -->

A config that names an `external` plugin anyway is reported: `ze doctor` raises `doctor-plugin-shell-missing`, naming the absent shell and the plugins that depend on it, and a start that reaches the fork names the shell rather than the plugin.
<!-- source: internal/component/plugin/doctor/check_shell.go -- diagnosePluginShell -->

### Process supervision

Gokrazy's init restarts Ze if it exits with a non-zero status (except 125, which means "don't restart"). Ze handles SIGTERM for graceful shutdown. Logs (stdout/stderr) are captured in ring buffers visible through the gokrazy web UI.

### Persistent storage

The `/perm` partition (ext4) survives image updates. The configuration folder
`/perm/ze`, selected by `ze.config.dir`, contains the live `database/` tree.
Credentials, TLS material and config history are keys in that tree, with 0700
directories and 0600 frame files owned by the daemon user. The retired seed
remains beside it for recovery.

After writing a whole image, both the PXE and ISO installers extend partition 4
to the end of the disk (`gptdisk.Grow` in a five-step synced write order) and
resize its ext4 filesystem online (`ext4fs.Resize`) while it is mounted. If
either growth step fails, the installer logs an error under
`doctor-storage-not-grown`, finishes the install on the image-sized partition,
and the booted device reports the warning in `ze doctor`.
<!-- source: internal/install/disk/run.go -- runHTTP, runISO, growInstalledTable, growInstalledFS, reportStorageNotGrown -->
<!-- source: internal/install/disk/grow_linux.go -- sysGrowPermTable, sysGrowPermFS -->

An ungrown system (for example, a raw image written directly to a larger disk,
a virtual disk enlarged later, or a smaller persistent partition kept across an
in-place reinstall over a finished Ze install) reports `doctor-storage-not-grown`
in `ze doctor` and `growth: "not-grown"` in `ze show host | storage`. Run
`ze request system storage grow` to extend the GPT entry, update the kernel
partition size (`BLKPG_RESIZE_PARTITION`), and grow the mounted ext4 filesystem
online without a reboot. The `project-quota` field in `ze show host | storage`
reports what the running filesystem supports (`enforced`, `not-enforced`,
`no-feature`, or `unknown`); images built by `injectZeFS` derive `/perm` from
`internal/appliance/permformat` (including `metadata_csum` and the stored
`prjquota` mount option), so the mounted partition reports `enforced`.
<!-- source: internal/plugins/host-cmd/cmd/storage_grow_linux.go -- handleStorageGrow -->
<!-- source: internal/plugins/host-cmd/cmd/storage_grown_doctor.go -- checkStorageGrown -->
<!-- source: internal/component/host/storage_linux.go -- DetectPersistentStorage -->
<!-- source: internal/core/projquota/quota.go -- State.String -->
<!-- source: internal/appliance/cmd_build.go -- injectZeFS -->

### Kernel build provenance and audit

Every runtime kernel build writes `kernel-manifest.json` beside `vmlinuz`,
`config`, and `kernel.version`. Image assembly validates that manifest and
embeds it at `/etc/ze/kernel-manifest.json` inside each read-only A/B root slot
beside `/etc/linux-gpl-notice` and `/etc/ze/image-signing.pub` through gokrazy
`ExtraFileContents`. Because the manifest lives in the root slot rather than
shared `/perm`, upgrades and rollbacks each carry their own slot-matched build
provenance.

<!-- source: internal/appliance/kernelbuilder/manifest.go -- KernelManifest, writeKernelManifest, parsePatchHeaders -->
<!-- source: internal/appliance/instance/manifest.go -- readKernelManifest, validateKernelManifest -->
<!-- source: internal/appliance/instance/kernelpkg.go -- addKernelManifest, kernelManifestPath -->

Run `show system kernel` (or `| status`, `| provenance`, `| mitigations`,
`| patches`, `| verification`, and `| json`) on the appliance to compare the
live running kernel against `/etc/ze/kernel-manifest.json` and
`/lib/modules/<release>`. The `provenance.security-backports` list records only
explicit `CVE:`, `Upstream-Commit:`, and `Security-Backport:` patch headers and
never infers vulnerability resolution from a kernel version number. Sensitive
parameters in `/proc/cmdline` are replaced with `<redacted>` in both
`show system kernel` and `show host | kernel`.

During normal operation on gokrazy, `/boot` (partition 1) stays unmounted.
`show system kernel` stays read-only and never opens raw block devices, so
`installed-boot-image` reports `unavailable` when `/boot` is unmounted,
including after `./bin/ze-host appliance push --no-reboot` before a reboot.

`ze doctor` runs the `host-kernel-audit` pre-config check on appliances. It
warns with `doctor-host-kernel-manifest-malformed` (fix:
`show system kernel | provenance`) when `/etc/ze/kernel-manifest.json` is
corrupt or oversized. It warns with `doctor-host-kernel-discrepancy` (fix:
`show system kernel | verification`) when the running kernel differs from the
root-slot manifest or `/lib/modules`.

<!-- source: internal/component/host/kernel_audit_verify.go -- readKernelManifest, verifyKernelAudit -->
<!-- source: internal/plugins/host-cmd/cmd/kernel_audit_doctor.go -- checkKernelAudit, kernelAuditDoctorCheck -->
<!-- source: internal/plugins/host-cmd/cmd/register_doctor_codes.go -- codeDoctorHostKernelManifestMalformed, codeDoctorHostKernelDiscrepancy -->
<!-- source: internal/core/redact/cmdline.go -- KernelCmdline -->

## Repo layout

```
deploy/appliance/
  .gitignore              # excludes *.img
  ze/
    config.json           # gokrazy instance config (what to build, how to start)
    builddir/
      github.com/ze-software/ze/
        go.mod            # ze dependency pins + relative replace directive
        go.sum
      ze.invalid/kernel/
        go.mod            # requires ze's runtime kernel, replaced per build
      github.com/gokrazy/gokrazy/
        go.mod, go.sum    # gokrazy init system version pin
        cmd/dhcp/         # DHCP client
        cmd/ntp/          # NTP client
        cmd/heartbeat/    # optional gokrazy telemetry client (no -gus_server; exits at boot)
        cmd/randomd/      # entropy seeder
cmd/ze-serial-shell/        # serial console login gate (replaces serial-busybox)
  main.go                   # gokrazy wrapper: symlink + DontStartOnBoot
  _gokrazy/                 # renamed busybox extrafiles per arch
internal/le/build/gokrazy/  # `le build gokrazy`: the vendored gokrazy command wrapper
```

The gok source is vendored under `vendor/github.com/gokrazy/`. The small
`builddir/` modules pin the system-package versions.

### Builds never run from this directory

The tree above is the build *input*; no build runs inside it. Every image build
first copies the instance it names (`deploy/appliance/ze` for the appliance,
`deploy/appliance/docker-host` for `./le setup docker host build`) to a fresh directory
under the project `tmp/`, including the whole `builddir`, rewriting each filesystem-path `replace` to an
absolute path so it still resolves from the new depth. gok is then pointed at the
copy, and the copy is deleted afterwards.

<!-- source: internal/appliance/instance/prepare.go -- Prepare, copyBuildDir, absolutizeReplaces -->

`./bin/ze-host appliance build` prepares an isolated copy through
`resolveBuildParentDir`. A build leaves the working tree unchanged, and two
builds in one checkout use separate prepared instances.

<!-- source: internal/appliance/kernelargs.go -- resolveBuildParentDir -->
<!-- source: internal/appliance/instance/prepare.go -- Prepare -->

The image boots ze's own runtime kernel and no other. `config.json` names
`ze.invalid/kernel` as its `KernelPackage`, a path under a reserved domain that
never resolves on its own. Each build resolves the runtime kernel for the image's
architecture (the cache entry, else a native build), assembles a gokrazy kernel
package from that cache entry inside the prepared copy, and replaces the kernel
module's require to point at it. The package carries the kernel, its modules and
a `cmdline.txt` naming `root=/dev/sda2`, which gokrazy rewrites to the image's
root partition UUID before it appends the instance's extra kernel arguments. It
also carries an empty `config.txt`, the Raspberry Pi bootloader file gokrazy
reads from every kernel package and no ze target uses. Preparation with no resolved kernel is refused,
so `gok` never fetches a kernel. No setting selects another kernel package.
<!-- source: internal/le/build/gokrazy/gokrazy.go -- prepareArgs -->
<!-- source: internal/appliance/instance/prepare.go -- Prepare, replaceKernel -->
<!-- source: internal/appliance/instance/kernelpkg.go -- assembleKernelPackage, KernelModule -->


## Build-host command

Appliance build commands (`./bin/ze-host appliance`) and PXE provisioning
(`./bin/ze-host install remote`) use the native driver prepared at the beginning
of this guide. Rebuild it after changing the source:

```bash
./le build host-driver
```
<!-- source: internal/le/build/compile/build.go -- Host, HostTags, HostBinary -->

## Building and installing an appliance (end to end)

### From a JSON config (recommended)

The running appliance's kernel host name comes from `system host` in its Ze
config, which Ze applies at start and on every reload. `identity.hostname` in
`appliance.json` names the image's CA certificate and listings, and the image
boots as `ze` until Ze applies `system host`. Removing the setting on reload
leaves the current kernel name in place (see `docs/guide/configuration.md`,
"System Host Name").
<!-- source: cmd/ze/hub/main_system_hostname.go -- applyKernelHostname, applyKernelHostnameFromMap -->
<!-- source: deploy/appliance/ze/config.json -- Hostname -->

Write an appliance config file (arch, kernel profile, credentials, networking):

```json
{
    "credentials": { "username": "exa", "admin-enabled": true },
    "ssh":   { "host": "0.0.0.0", "port": "2222" },
    "web":   { "enabled": true, "host": "0.0.0.0", "port": "8080" },
    "tls":   { "cert-name": "router.local", "validity-years": 10 },
    "identity": { "hostname": "ze-prod" },
    "device": { "address": "10.12.104.10", "update-port": 443 },
    "image": { "arch": "amd64", "size-bytes": 2147483648, "kernel-profile": "hardware-kms" }
}
```

For SSH key login, add `credentials.ssh-authorized-keys`, an array of complete
plain OpenSSH public-key lines, before initializing the named appliance. These keys
log in as `credentials.username`; password recovery remains available. Supply
unrestricted recovery public keys: assembly refuses SSH certificates and
`authorized_keys` options such as `from=` or `command=` because Ze cannot enforce them.
<!-- source: internal/appliance/cmd_init.go -- runInit -->
<!-- source: internal/appliance/cmd_assemble.go -- assembleZeFS -->
<!-- source: internal/core/authorizedkeys/authorizedkeys.go -- Parse -->

#### An image without VPP

Every image carries Ze's VPP by default, so the build needs the VPP bundle in
the cache of the build host, and `./le build vpp bundle` needs Docker to make
it. To build an image without VPP, set `vpp` to `false` under `image` in the
appliance's build file, `appliance.json`:

```json
"image": {
    "arch": "amd64",
    "size-bytes": 2147483648,
    "vpp": false
}
```

The build then needs neither the bundle nor Docker for VPP. It says that the
image has no VPP, and names the setting and the file.

The build does not check the device configuration, so it does not refuse one
that enables VPP. On the device, Ze then leaves VPP stopped, and `ze doctor`
reports `doctor-vpp-bundle-missing`. To get VPP on that device, remove the
setting, build the image again and push it.
<!-- source: internal/appliance/config.go -- ImageConfig.VPP, ImageConfig.carriesVPP -->
<!-- source: internal/appliance/cmd_build.go -- buildAppliance, missingVPPBundle, noVPPNotice -->

#### Reserving hugepages for VPP

When the appliance runs VPP, reserve hugepages at boot by adding `image.hugepages`
to the config. `./bin/ze-host appliance build` bakes `default_hugepagesz`/`hugepagesz`/`hugepages`
into the boot cmdline (via a derived gokrazy instance config; the checked-in
`deploy/appliance/ze/config.json` is never modified). Declare `image.memory` so the build
rejects a reservation over 50% of target RAM and `./bin/ze-host appliance run` sizes QEMU's
`-m` to match. Sizes are byte-size strings (`10b`, `512mb`, `1gb`, `1tb`;
case-insensitive, 1024-based):

```json
"image": {
    "arch": "amd64",
    "size-bytes": 2147483648,
    "memory": "8gb",
    "hugepages": { "size": "1gb", "page-size": "2mb" }
}
```

`hugepages.size` is the total reservation and `page-size` is `2mb` or `1gb`; the
page count is `size / page-size` (so `size` must be a whole multiple of
`page-size`). On multi-socket systems, replace `size` with `nodes` to reserve
per-NUMA-node hugepage pools (`size` and `nodes` are mutually exclusive):

```json
"image": {
    "arch": "amd64",
    "size-bytes": 2147483648,
    "memory": "8gb",
    "hugepages": {
        "page-size": "2mb",
        "nodes": { "0": "1gb", "1": "1gb" }
    }
}
```

Each `nodes` key is a non-negative base-10 NUMA node ID and each value is a
positive whole multiple of `page-size`. The builder emits
`default_hugepagesz=<sz>`, `hugepagesz=<sz>`, sorted `hugepages=<node>:<count>,...`,
and `numa_balancing=disable` onto the kernel command line. In both modes the
total reservation is bounded to 512 GiB and, when `memory` is set, to 50% of it.
1gb pages need CPU `pdpe1gb` support and `CONFIG_HUGETLBFS` in the kernel profile
(both surfaced by `./bin/ze-host doctor`).
<!-- source: internal/appliance/config.go -- ImageConfig.Hugepages, Hugepages.nodePageCounts, validateImageMemory -->
<!-- source: internal/appliance/kernelargs.go -- hugepageKernelArgs -->

Build the full ISO through the structured appliance actions:

```bash
./bin/ze-host appliance init --config prod.json prod
./bin/ze-host appliance kernel prod
./bin/ze-host appliance initrd
./bin/ze-host appliance build prod
./bin/ze-host appliance iso prod
```

The named appliance retains its config and secrets for subsequent builds.

### Manual steps

Use the same commands individually when you need to inspect an intermediate
artifact:

```bash
# Create the appliance with config and secrets.
./bin/ze-host appliance init --config prod.json prod

# Check and prepare ISO prerequisites.
./bin/ze-host appliance iso --check prod
./bin/ze-host appliance kernel prod
./bin/ze-host appliance initrd

# Build the disk image and installer ISO.
./bin/ze-host appliance build prod
./bin/ze-host appliance iso prod

# Provision the resulting image over the network when needed.
# Supply the two iPXE boot files in ./ipxe-boot.
# A target disk that holds other data is refused; --reformat accept erases it.
# eth0 is the Linux name of the card on the provisioning host.
ZE_IMAGE='/absolute/path/from-image-ready/ze-YYYYMMDD-HHMMSS.img'
sudo ./bin/ze-host install remote \
  --interface eth0 \
  --network 10.0.0.0/24 \
  --image "$ZE_IMAGE" \
  --kernel build/kernel/Image \
  --initrd build/initrd/initrd.img.gz \
  --ipxe-dir ./ipxe-boot \
  --ssh-username admin \
  --ssh-password-stdin
```
<!-- source: internal/plugins/provision/main.go -- parseFlags, Run -->

Prepare the [iPXE boot files](../ze-install/index.md#ipxe-boot-files) before you start
the provisioning server. Enter the [bootstrap password](../ze-install/index.md#ssh-credentials)
at the prompt. For automation, supply one line on standard input.
An image with its own seed database keeps its credentials.
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStaging -->
<!-- source: internal/plugins/provision/password.go -- readPasswordLine -->
<!-- source: internal/install/disk/system.go -- injectDB -->

The `kernel` and `initrd` commands first check the XDG cache. If
`ze.appliance.kernel.url` or `ze.appliance.initrd.url` is set, the matching
command then tries that configured prebuilt-artifact URL; otherwise it builds
locally. Kernel local builds use the shared Docker-or-QEMU builder selection, and
initrd local builds compile and pack `cmd/ze-installer`. Cached artifacts avoid
rebuilding their matching inputs. See "ISO prerequisites" below for details.

## ze appliance (structured workflow)

The `./bin/ze-host appliance` command provides structured appliance management. Each
appliance has its own directory with a JSON config, secrets that are optionally
encrypted at rest, and a TLS certificate.
<!-- source: internal/appliance/resolve.go -- ResolveDir, ConfigPath, SecretsDir -->
<!-- source: internal/appliance/cmd_init.go -- runInit, WriteSecret -->
<!-- source: internal/appliance/crypto.go -- WriteSecret, Encrypt -->

### Quick start

```bash
./bin/ze-host appliance init lab                  # interactive wizard
./bin/ze-host appliance init --model <model> lab  # or: for a hardware model
./bin/ze-host appliance build lab                 # full image
./bin/ze-host appliance kernel lab                # installer kernel
./bin/ze-host appliance initrd                    # installer initrd
./bin/ze-host appliance iso lab                   # bootable installer ISO
./bin/ze-host appliance list                      # show all appliances
./bin/ze-host appliance show lab                  # config summary and cert expiry
```

### Appliance directory

By default, appliances live in `~/.config/ze/appliances/`. Override with `--dir` or `ZE_APPLIANCE_DIR`.

```
~/.config/ze/appliances/
  _shared/
    ze.conf                    # optional base config for all appliances
  lab/
    appliance.json             # config (no credentials)
    ze.conf                    # per-device config overrides
    secrets/                   # 0700 permissions
      .encrypted               # marker (present = secrets encrypted)
      tls/
        cert.pem               # device certificate, then the appliance CA root (plaintext)
        key.pem                # private key (encrypted if passphrase set)
        ca-cert.pem            # appliance CA root certificate (plaintext)
        ca-key.pem             # appliance CA root key (encrypted if passphrase set)
      password.hash            # bcrypt hash (encrypted if passphrase set)
      update.token             # gokrazy OTA token (encrypted if passphrase set)
      image-signing.key        # ECDSA P-384 image signing private key (encrypted; absent for agent keys)
      image-signing.pub        # trusted public key(s) baked into /etc/ze/image-signing.pub
      authorized_keys          # SSH public keys (plaintext)
    last-issued.txt            # UTC timestamp floor of last signed image statement
```

### Image signing keys and SBOMs

Every appliance initialized with `./bin/ze-host appliance init <name>` receives its
own `ecdsa-sha2-nistp384` image signing key pair. A key you supply must be
`ecdsa-sha2-nistp384` or `ssh-mldsa-87`; Ze refuses `ssh-ed25519`. The private key is sealed in
`secrets/image-signing.key` under the appliance passphrase (and re-encrypted by
`./bin/ze-host appliance rekey <name>`), and the public key is stored in
`secrets/image-signing.pub` and baked into every built image at
`/etc/ze/image-signing.pub`.

`./bin/ze-host appliance build <name>` signs every image into `<img>.statement` and
`<img>.statement.sig` (OpenSSH SSHSIG under namespace `ze-image@ze-software.net`)
and emits its SPDX 2.3 SBOM as `<img>.spdx.json`. `./bin/ze-host appliance push`
verifies the statement and every partition digest locally before contacting the
device, then sends `PUT /update/ze-statement` first when the device advertises
`ze-signed`. When pushing to an older field device that does not yet advertise
`ze-signed`, push prints a warning and upgrades it with the existing protocol so
subsequent pushes are verified on the device.

```bash
./bin/ze-host appliance key show lab
./bin/ze-host appliance key generate --rotate lab
./bin/ze-host appliance key generate --agent-key "ecdsa-sha2-nistp384 AAAA..." lab
./bin/ze-host appliance sign image lab ~/.config/ze/appliances/lab/ze-20261202-120000.img
ssh-keygen -t ecdsa -b 384 -N "" -f ./ze-update-key
./bin/ze-host appliance sign binary ./ze version 26.49.31 os linux arch amd64 flavor distro key ./ze-update-key
```
<!-- source: pkg/updatesig/verify.go -- SupportedKeyTypesSummary -->
<!-- source: internal/appliance/statement.go -- parsePrivateKeySigner -->

**Back up your signing keys.** `./bin/ze-host appliance export` carries
`secrets/image-signing.key`, `secrets/image-signing.pub`, and `last-issued.txt`
inside the encrypted archive. If every trusted image signing key for an
appliance is lost, no signed image can be pushed to that device again; recovery
requires reinstalling from installer media.
<!-- source: internal/appliance/statement.go -- writeImageStatement, verifyImageStatement -->
<!-- source: internal/appliance/cmd_key.go -- runKeyGenerate, runKeyShow -->
<!-- source: internal/appliance/cmd_sign.go -- runSignBinary, runSignImage -->

### Encryption

Secrets are encrypted at rest with Argon2id + XChaCha20-Poly1305 when an encryption passphrase is set during `./bin/ze-host appliance init`. The passphrase is never stored on disk. For fleet operations, `./bin/ze-host appliance unlock` starts a passphrase agent (like ssh-agent) that holds the passphrase in memory and gives it to the commands you run. The agent stays in the foreground, so start it in a second terminal. Only your own user can read its socket, and the agent erases the passphrase when it ends.

A command on an encrypted appliance asks the running agent first, then reads `ZE_APPLIANCE_PASSPHRASE`. If the agent does not answer, the command stops and does not try another source. If the passphrase does not open the appliance, the command says so and changes nothing. Run `./bin/ze-host appliance unlock` again to type another passphrase: the new agent replaces the old one.
<!-- source: internal/appliance/crypto.go -- Encrypt, WriteSecret, ResolvePassphrase, resolveAppliancePassphrase -->
<!-- source: internal/appliance/agent.go -- RunAgent, StopAgent -->

```bash
./bin/ze-host appliance unlock                    # start agent
./bin/ze-host appliance unlock --duration 15m     # auto-expire after 15 minutes
./bin/ze-host appliance unlock --stop             # stop agent
```

### Day-2 operations

```bash
./bin/ze-host appliance passwd lab
./bin/ze-host appliance replace-cert lab
./bin/ze-host appliance replace-cert lab --cert ca.pem --key ca.key
./bin/ze-host appliance rekey lab
./bin/ze-host appliance clone lab lab2
```

Without `--cert` and `--key`, `replace-cert` issues a new device certificate
from the appliance's own certificate authority, which `./bin/ze-host appliance init`
generated. The root does not change, so a device you already pushed to stays
reachable: `./bin/ze-host appliance push` trusts the issuer rather than one certificate.

`replace-cert` validates the material before it writes anything. It refuses a
certificate and a key that are not a pair. It refuses a file that holds no PEM
data. It refuses a certificate that is past its not-after date, and the message
gives both validity dates. A certificate whose validity starts in the future is
accepted, because a staged renewal is copied into an image that boots later.
`--cert` and `--key` must be given together.

A refusal leaves `cert.pem` and `key.pem` byte-identical to what the appliance
already held. Both files are written through a temp file and a rename, so an
interrupted run leaves neither file truncated. When the key write fails after
the certificate write, the command puts the previous certificate back and
reports the restore. `./bin/ze-host appliance init` validates and writes the same way.
<!-- source: internal/appliance/cmd_cert.go -- validateTLSPair, writeTLSPair -->
<!-- source: internal/appliance/cmd_init.go -- writeTLSSecrets -->

A `ze` older than this validation could store a certificate and a key that do
not load as a pair. On such an appliance the web listener does not start. Run
`ze doctor` to find it: the stored pair is reported as `doctor-tls-invalid`,
"certificate and key in storage are not a usable pair". `replace-cert` fixes it.
On an appliance that holds no store yet, `ze doctor` does not report the pair
at all: it prints `doctor-storage-unavailable` as a WARNING for the folder and
one more for each feature that needs the store (`web TLS pair: refused, this
doctor run resolved no storage`), and exits 0. A store it cannot read is an
ERROR.
<!-- source: internal/component/web/doctor_material.go -- checkWebTLSPair -->

### Config layering

Set `config-base` in `appliance.json` to share a base config across appliances:

```json
{
  "config-base": "../_shared/ze.conf"
}
```

The base config is read first, then per-appliance `ze.conf` is appended. Later `set` commands override earlier ones; `delete` commands remove settings from the base.
<!-- source: internal/appliance/cmd_assemble.go -- resolveSeedConfig -->

### Commands reference

| Command | Purpose |
|---------|---------|
| `init [--model <model>] [--config <file>] [--managed] [--hub <host:port>] [--system-name-server <servers>] [--cert <file> --key <file>] <name>` | Create appliance with config + secrets (encrypted when a passphrase is set). With `--managed` and a `--hub` written as a hostname, pass `--system-name-server` (for example `"192.0.2.53 source-address auto"`) so the first start can resolve the hub; hostnames as `--system-name-server` are refused |
| `assemble [--keep] [--system-name-server <servers>] <name>` | Build ZeFS database only (auto-deletes; use `--keep` to retain). Stores `--system-name-server` (or the appliance config's `system-name-server`) in `meta/managed/hub/dns-server` for managed first-start lookup |
| `build <name>` | Full image: assemble + gok + ext4 inject + checksum + manifest (carries `system-name-server` into the assembled ZeFS for managed images; gokrazy's packer performs no build-host DNS lookup) |
| `build --all` | Build all appliances |
| `kernel [--target] [--arch] [--profile] [--builder] [--version] [<name>]` | Download or build an installer or runtime kernel; with `<name>`, reads arch from appliance config, and for the installer target the profile it states or its hardware model's |
| `initrd` | Download or build the installer initrd |
| `iso [--image] [--output] [--kernel] [--initrd] [--target] [--reformat accept\|refuse\|ask] [--builder] [<name>]` | Bootable installer ISO from an existing image (default `--reformat ask`, which asks before erasing other data; keeps usable `/perm` on reinstall) |
| `iso --check` | Check ISO prerequisites without building |
| `passwd <name>` | Change SSH password |
| `replace-cert <name>` | Replace TLS cert (reissue from the appliance CA, or `--cert`/`--key` for material from another CA); refuses material that is not a valid pair |
| `rekey <name>` | Change encryption passphrase (re-encrypts `password.hash`, `update.token`, TLS keys, and `image-signing.key`) |
| `key generate [--rotate] [--agent-key <pubkey>] <name>` | Generate, rotate, or configure an SSH-agent image signing key (`ecdsa-sha2-nistp384` or `ssh-mldsa-87`) |
| `key show <name>` | Show trusted image signing public keys and `SHA256:` fingerprints |
| `sign binary <path> version <v> [os\|arch\|flavor\|minimum-version\|key\|agent ...]` | Sign a Ze daemon binary statement and SSHSIG sidecars |
| `sign image <name> <image-path> [version <v>]` | Re-sign an appliance disk image statement and SBOM |
| `clone <src> <dst>` | Copy config, not secrets |
| `list` | List appliances with hostname and arch |
| `model list` | List the hardware models of the Ze source tree, with their architecture and description |
| `model show <name>` | Show every fact of one hardware model |
| `show <name>` | Show config, hardware model, cert expiry, managed status |
| `run <name>` | Boot in QEMU with port forwarding |
| `unlock` | Start passphrase agent |
| `push [--image] [--testboot] [--no-reboot] <name>` | Push image to device via gokrazy OTA update |
| `push --all [--parallel N]` | Push to all appliances with device.address |
| `config <name> --merged` | Show effective config (base + overlay) |
| `config-push --dry-run <name>` | Print the merged configuration without contacting the device |
| `config-push <name>` / `--all [--parallel N]` | Validate and apply the merged configuration through authenticated SSH |
| `init --batch <manifest>` | Batch init from JSON manifest |
| `export <name>` | Export appliance to encrypted archive (.ze.enc) |
| `export --all` | Export all appliances to single encrypted archive |
| `import [--force] [--dir <path>] <archive>` | Import appliance from encrypted archive |


### ISO prerequisites

The ISO build requires an installer kernel, an initrd, `grub-mkstandalone`, its
EFI modules for the target architecture, and `xorriso`. Use
`./bin/ze-host appliance iso --check lab` to check the named appliance's target; omitting
the name checks the host architecture. An installed GRUB executable alone is
insufficient. Debian and Ubuntu supply the modules in `grub-efi-amd64-bin`
or `grub-efi-arm64-bin`, according to the target.

`./bin/ze-host appliance iso` cannot build an ISO on a stock macOS host. Homebrew
has no GRUB package with `arm64-efi` modules. Its `x86_64-elf-grub` builds the
`x86_64-efi` platform, but installs the modules under `lib/x86_64-elf/grub`,
which the ISO build does not search: it looks for `<target>/modinfo.sh` under
`lib/grub`, `lib/grub2`, `lib64/grub`, `lib64/grub2` or `share/grub`, below the
prefix of the builder, `/usr`, `/usr/local` and `/opt/homebrew`. Build the ISO
on a Linux host, or pass `--builder` a `grub-mkstandalone` from a GRUB
installation that has the target's modules in one of those places.
<!-- source: internal/appliance/iso_modules.go -- checkISOGRUBModules -->

The `kernel` and `initrd`
commands handle downloading or building these
artifacts automatically:

    ./bin/ze-host appliance iso --check lab
    ./bin/ze-host appliance kernel lab
    ./bin/ze-host appliance kernel --profile hardware lab
    ./bin/ze-host appliance kernel --builder qemu --arch arm64 lab    # a build needs an arm64 host
    ./bin/ze-host appliance kernel --target runtime
    ./bin/ze-host appliance initrd
    ./bin/ze-host appliance iso lab

A custom `--builder` path must exist and be executable. `--check` applies the
same executable check as a build, even when matching EFI modules are present.
If that check fails, use the printed repair to select a complete GRUB
installation for the same appliance and directory.
<!-- source: internal/appliance/cmd_iso.go -- resolveISOGRUBBuilder, checkISOPrerequisites, resolveISOBuilder -->

The installer searches optical media as well as removable block media for its
matching ISO. Optical devices remain excluded from installation targets. On
completion it powers off; remove the installer media before booting the target
disk.
<!-- source: internal/appliance/cmd_iso.go -- runIso, checkISOPrerequisites -->
<!-- source: internal/appliance/iso_modules.go -- checkISOGRUBModules -->
<!-- source: internal/install/disk/iso.go -- findISOMedia, isISOMediaDisk -->

`./bin/ze-host appliance kernel` defaults to the installer target. `--target runtime`
builds the gokrazy runtime kernel tree and enforces the runtime requirement
floor. The installer target tries the cache, then an optional configured
artifact URL, then the local Go driver. The driver selects Docker when
available and otherwise QEMU; `--builder docker` and `--builder qemu` force one
backend. Resolved artifacts are cached under `$XDG_CACHE_HOME/ze/`.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel, kernelTargetFor -->
<!-- source: internal/appliance/kernelbuilder/driver.go -- Build -->

`./bin/ze-host appliance initrd` uses the same cache, optional configured URL, then local
build pattern for the initrd artifact. The download URL has no built-in release
server default; set `ze.appliance.kernel.url` or `ze.appliance.initrd.url` to use
prebuilt artifacts.
<!-- source: internal/appliance/cmd_initrd.go -- resolveInitrd -->

`./bin/ze-host doctor` includes checks for kernel, initrd, grub, xorriso, and e2fsprogs
availability, reporting warnings with actionable hints when prerequisites are
missing.
<!-- source: internal/appliance/doctor_checks.go -- applianceDoctorChecks -->

### ISO installer media

> **Warning: booting this ISO erases the target disk** unless it already holds a
> usable Ze install, which is updated in place and keeps `/perm`. If the disk
> holds another operating system or other data, the installer names it and asks
> before it writes. Without a console it stops. Build the ISO with
> `--reformat accept` to erase such a disk unattended. See
> [What an Appliance Install Erases](../ze-install/index.md#what-an-appliance-install-erases).
<!-- source: internal/install/disk/content.go -- resolveOtherData -->

Create an installer ISO from an image already produced by `./bin/ze-host appliance
build`. By default the command selects the latest `ze-*.img` in the appliance
directory, verifies its `.sha256` sidecar, and writes `ze-*.iso` next to the
image. Use `--image` to select a specific image filename and `--output` to write
the ISO elsewhere. The output path must not overwrite the selected `.img`, and
the image filename must stay within `[A-Za-z0-9._-]` so the initrd can pass it
on the kernel command line. By default, `./bin/ze-host appliance iso` resolves a matching
installer kernel from the cache, or from `build/kernel/Image` only when its
variant metadata matches the appliance architecture, profile, and version.
Pass `--kernel` to select a specific installer kernel.

The kernel cache key includes target, architecture, profile, config, and
version. Repeating the same request reuses the verified artifact; a different
request gets a separate cache entry.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel -->
<!-- source: internal/appliance/cmd_iso.go -- runIso, resolveISOInput, readRequiredImageChecksum -->

    ./bin/ze-host appliance build lab
    ./bin/ze-host appliance kernel --builder docker --profile hardware lab
    ./bin/ze-host appliance iso lab
    ./bin/ze-host appliance iso --image ze-20260601-120000.img lab
    ./bin/ze-host appliance iso --output /path/to/lab.iso lab
    ./bin/ze-host appliance iso --kernel build/kernel/Image lab
The ISO is an installer envelope around the existing raw gokrazy image. The image
is gzip-compressed inside the ISO to reduce media size (a 2 GiB image with ~100
MiB of content compresses to roughly 100 MiB). The installer initrd decompresses
the image during installation. The ISO does not rebuild the appliance, regenerate
credentials, fetch a separate ZeFS database, or change files inside `/perm`.
The installed disk receives the selected image bytes, including the
`/perm/ze/database.zefs` and `/perm/ze/build.json` manifest that `build` already
injected; after writing the image, the installer extends partition 4 to fill the
disk and mounts `/perm` only to resize its ext4 filesystem online.
<!-- source: internal/appliance/cmd_iso.go -- stageISO -->
<!-- source: internal/install/disk/run.go -- runISO, growInstalledTable, growISOPerm -->
<!-- source: internal/appliance/cmd_build.go -- injectZeFS -->

The ISO boot path accepts an optional explicit target disk. If no target is set,
the installer writes only when exactly one non-removable candidate disk remains
after excluding the ISO source media. The initrd also matches the booted ISO by
a builder-generated `ze.media-id` token before it trusts a mounted installer
volume, so identical image filenames on multiple attached installer media do not
confuse the source selection. With multiple fixed disks, pass a whole disk path
such as `/dev/vda` at ISO creation time:
<!-- source: internal/install/disk/detect.go -- findTargetDisk; internal/install/disk/iso.go -- media-id match -->

    ./bin/ze-host appliance iso --target /dev/vda lab

After the installer writes the disk in ISO mode, it powers off instead of
rebooting. Remove the installer media, then power the target back on so the
firmware boots from the written disk.
<!-- source: internal/install/disk/run.go -- runISO -->

The ISO contains the full provisioned appliance image, including the embedded
ZeFS database. Handle the ISO with the same care as the `.img` file.
<!-- source: internal/appliance/cmd_iso.go -- stageISO -->

**USB write method:** the ISO can be written with `dd`, Etcher, or Rufus in DD
mode. Ventoy is also supported when the installer kernel includes loop device
and FAT, exFAT, or ext4 filesystem support. The `hardware` kernel profile has
this, and the kernel ext4 driver also mounts ext2 and ext3. The initrd detects
the ISO file on the Ventoy data partition, loop-mounts it, and proceeds with
the installation. When using the `qemu` kernel profile, Ventoy is not supported.
<!-- source: internal/install/disk/run.go -- runISO Ventoy fallback -->
<!-- source: internal/install/disk/iso.go -- tryVentoyISO -->
<!-- source: deploy/kernel/installer/hardware.config -- Ventoy-capable profile -->

### Remote operations (push, config-push)

Push a built image to a running gokrazy device via its HTTPS update endpoint:

    ./bin/ze-host appliance push lab
    ./bin/ze-host appliance push --image ze-20260427-143022.img lab
    ./bin/ze-host appliance push --all
    ./bin/ze-host appliance push --all --parallel 4

Push uses the update token (from `secrets/update.token`) for HTTP basic auth, and verifies the device TLS certificate against the stored `cert.pem`. That file holds the device certificate and the appliance CA root that issued it, so the anchor is the ISSUER: a certificate reissued with `./bin/ze-host appliance replace-cert` still verifies, and the device does not have to be pushed again first. No system CA pool is consulted. When push refuses the certificate, it prints the reason and the fix.
<!-- source: internal/appliance/cmd_push.go -- loadDeviceTLS, authTransport, certificateRefusal -->

When `--image` is set, the file name must resolve to a regular file inside the
appliance directory. Path traversal and symlinks escaping that directory are
rejected after the local update token is read, but before TLS setup or any
network request starts.
<!-- source: internal/appliance/cmd_push.go -- resolveImagePath -->

Preview the effective configuration (base + overlay merged) without building:

    ./bin/ze-host appliance config lab --merged

Inspect the merged configuration without contacting the device:

    ./bin/ze-host appliance config-push --dry-run lab

Apply the merged replacement to one device or all addressed devices:

    ./bin/ze-host appliance config-push lab
    ./bin/ze-host appliance config-push --all --parallel 4

The device address, SSH port, and username come from the named appliance configuration.
The command authenticates through the operator's `ssh-agent` and verifies the device
against `~/.ssh/known_hosts`. Verify the device fingerprint through a trusted
channel before adding its key. A missing or changed key refuses the connection.
<!-- source: internal/appliance/cmd_config_push.go -- configPushOne -->
<!-- source: internal/appliance/cmd_config_push.go -- sshExecReal, applianceHostKeyCallback -->

The authenticated account needs configuration commit permission. The daemon
receives the complete replacement, validates it, and applies it through its normal
configuration transaction. A successful push updates both the running configuration
and its selected persistent source. The replacement must retain the device's
credentials and required management listeners. Configuration text can contain
secrets, so protect merged output and any retained copy.
<!-- source: cmd/ze/hub/config_upload_ssh.go -- registerSSHConfigUpload -->
<!-- source: cmd/ze/hub/config_upload.go -- configMutationOwner.Upload, configMutationRuntime.commit -->

A push succeeds only after the daemon returns its acceptance receipt and a zero
SSH exit status. If the connection ends without that receipt, the outcome is
uncertain. Inspect the live configuration through a fresh authenticated connection
before retrying. The error prints the SSH command for that check.
<!-- source: internal/appliance/cmd_config_push.go -- sshExecReal, uncertainConfigUpload, configUploadVerifyCommand -->

Developers can run `./le test qemu appliance-config` to check this command
against a newly built native appliance. It uses an owned SSH agent and a host
key verified from the stopped disk, checks live publication and retained
password/key login after reboot, and checks malformed-input, permission and
host-pin refusals. It requires native KVM or HVF and builds its own image;
unset `ZE_INSTALL_IMAGE`. Use `ZE_INSTALL_KEEP=1` to retain its disk and serial
logs. This action proves configuration publication on a raw image; use the
installer actions for ISO installation evidence.
<!-- source: internal/le/test/qemu/install_config_push.go -- executeApplianceConfigPush -->

### Device-side config behavior

At boot, unmanaged devices resolve the stored configuration through its active
version pointer. The legacy active entry is a fallback only when that pointer
is absent. An unresolved pointer fails rather than selecting the legacy entry.
If the legacy entry is missing, startup creates one from the seed template and
interface discovery, or from discovery alone. The stored instance name selects the
configuration name, with `ze.conf` as the default.
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, bootstrapConfigFromTemplate, bootstrapFromDiscovery -->
<!-- source: internal/component/config/storage/source.go -- ReadConfigSource -->
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfig -->
<!-- source: internal/core/resolve/resolve.go -- DefaultConfig -->

**Boot inbox:** copy a configuration to `/perm/ze/config-pushed.conf` and restart
Ze. Ze gives the file one try. It starts with the file, and the stored
configuration does not change until Ze serves. Then the file is the active
configuration and is removed from the inbox, and the previous configuration is in
the history. A commit made afterwards stays. To go back, use `ze config rollback`:
Ze does not undo a pushed configuration by itself.

Ze judges the file as it judges a commit, and refuses all of it for one fault. A
BGP peer with no remote AS, two services on one port, or a listener that takes a
password off loopback without TLS is such a fault. So is a container on a Ze that
is not root, or a feature that the kernel lacks. Before you copy the file, run
`ze config validate <file>`, which finds the faults that do not depend on the
appliance. One case is different: when an MCP, REST or gRPC listener has no
credential in the file, Ze uses the file, leaves that listener down and reports it.
<!-- source: internal/component/config/infra/store_text.go -- ReadConfigToStore, refuseOpenListeners -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->

When the start does not get that far, Ze runs the configuration it already had
and keeps your file, unchanged, as `/perm/ze/config-pushed.conf.refused`. A bad
file therefore costs one start. So does a valid file whose first start is cut by a
power failure. The console and the log give the reason, and
`ze show doctor` reports the file until Ze restarts. Correct the file, then use
it again:

```bash
ze config validate /perm/ze/config-pushed.conf.refused
mv /perm/ze/config-pushed.conf.refused /perm/ze/config-pushed.conf
ze signal restart
```

If `/perm/ze/config-pushed.conf.taken` stays there, Ze could not remove or rename the
file, and takes no new file from the inbox. `ze show doctor` reports
`doctor-config-push-not-cleared`. Correct the cause that the log gives, then remove
that file.
<!-- source: cmd/ze/pushed_inbox_report.go -- pushedInbox.notCleared -->

A managed appliance does not read the inbox. To change a running appliance, use
`config-push`.
<!-- source: cmd/ze/pushed_inbox.go -- pushedInbox.take -->
<!-- source: cmd/ze/pushed_inbox_report.go -- pushedUseAgain -->
<!-- source: cmd/ze/hub/pushed_try.go -- PushedTry.Record -->

**Last-known-good hash:** at build time, `./bin/ze-host appliance build` writes the SHA-256
of the assembled seed config to `meta/config/last-known-good` in the seed blob.
First boot imports this build-time integrity baseline into the live tree.
<!-- source: internal/appliance/cmd_assemble.go -- assembleZeFS last-known-good -->

### Batch init

Initialize multiple appliances from a JSON manifest:

    ./bin/ze-host appliance init --batch manifest.json

`--batch` refuses every other `init` option and a name, because a manifest entry
has no field for them. Create an appliance that needs a hardware model or managed
mode with its own `init`.
<!-- source: internal/appliance/cmd_init.go -- checkBatchAlone -->

Manifest format (array of entries):

```json
[
  {"name": "edge-01", "hostname": "edge-01.lab", "password": "secret1", "device.address": "10.0.0.1"},
  {"name": "edge-02", "hostname": "edge-02.lab", "password": "generate"}
]
```

Use `"password": "generate"` for per-device random passwords (printed to stdout once, never stored in plaintext). When an encryption passphrase is set, each encrypted secret write receives a fresh random salt and nonce.

### Disaster recovery (export/import)

Export creates an encrypted archive of an appliance directory for offsite backup or bastion migration. Archives include config, secrets, and build metadata, but exclude images and ZeFS databases (both are rebuildable).
<!-- source: internal/appliance/cmd_export.go -- tarApplianceInto, shouldExcludeFromExport -->

Export a single appliance:

    ./bin/ze-host appliance export lab
    # creates lab.ze.enc in the current directory

Export all appliances:

    ./bin/ze-host appliance export --all
    # creates appliances-YYYYMMDD-HHMMSS.ze.enc

Import restores from an archive:

    ./bin/ze-host appliance import lab.ze.enc

Import to a different bastion (migration):

    ./bin/ze-host appliance import lab.ze.enc --dir /path/to/new/bastion

Archives are always encrypted using the same Argon2id + XChaCha20-Poly1305 scheme as secrets at rest. While a passphrase agent runs, `export` seals the archive with the agent's passphrase, and refuses if that passphrase does not open every exported appliance. To give the archive a passphrase of its own, stop the agent and type it at the prompt. `import --force` overwrites files present in the archive, but it does not delete extra files already present in existing appliance directories.
<!-- source: internal/appliance/crypto.go -- Encrypt, Decrypt -->
<!-- source: internal/appliance/cmd_import.go -- importArchive, extractTar -->


## Related tasks

- [Persistent storage](https://ze-software.net/release/master/guides/appliance/#persistent-storage) — Find the files that survive a reboot.
- [Network installation](https://ze-software.net/release/master/guides/ze-install/#remote-provisioning-pxe) — Provision a machine with PXE.
- [Back up the store](https://ze-software.net/release/master/guides/operations/#offline-data-access) — Choose a configuration restore or a full recovery.


## Feature overview

- [Ze Appliance](https://ze-software.net/release/master/features/#feature-appliance) — Run Ze as the management interface on a dedicated appliance.


## Implementation evidence

- [Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation) — This status and test coverage apply to the whole feature.
- [Appliance Host Name](https://ze-software.net/release/master/reference/feature-status/#feature-appliance-hostname) — Check support, known limits and tests.
- [Persistent storage](https://ze-software.net/release/master/reference/feature-status/#feature-persistent-storage) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
