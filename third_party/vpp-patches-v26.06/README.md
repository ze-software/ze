# Patched VPP v26.06 for the real-VPP deployment run

This directory owns the retained diffs and the reproducible build recipe of the
VPP image `./le test deployment vpp` boots. No copy of the VPP source tree is
kept in Ze.

The base is FD.io VPP **v26.06**, commit
`c3200b88dc46bd380f00a49ca3392a102cc1980b`, the release the deployment run
measured before patch 0106 (as the upstream image `ligato/vpp-base:26.06-release`).
The Dockerfile verifies the SHA256 of that commit's codeload archive before
extraction, then applies every `*.patch` file here in the order of its number.
`LICENSE` is copied verbatim from that VPP source commit and
installed in the image at `/usr/share/doc/vpp/LICENSE`. The patches are released
under that licence, Apache-2.0, so upstream can take them.

It is a directory of its own, not a layer of `../vpp-patches/`: that series is
pinned to VPP v25.10 for the PPPoE lab, and every file in its directory is part
of the PPPoE image's cache key.

| Patch | Purpose |
|-------|---------|
| 0106 (Ze) | Judge unprotected inbound traffic against the interface's SPD, and pass what a policy-mode SA decrypted on a buffer mark |
| 0107 (Ze) | Never ask a DPDK driver for an MTU above its maximum, and log a refused device configuration. The image built here does not compile it (below) |
| 0108 (Ze) | Keep addresses, neighbors and routes when linux-cp cannot read the complete kernel state again, and repeat the read |

## What 0106 changes

VPP's `ipsec4-input-feature` and `ipsec6-input-feature` look a packet up in the
SPD only when it is ESP, AH or UDP to port 500 or 4500; every other packet is
forwarded whatever entry its selectors match. The run of 2026-11-20 measured
it: cleartext matching an inbound PROTECT, DISCARD and BYPASS entry was
forwarded each time, counted `IPSec policy not matched` 1
(`docs/architecture/testing/interop.md`, "Real VPP cleartext proof").

RFC 4301 Section 5.2 step 3b: "If there is a match and the packet is to be
discarded or bypassed, do so."

The input node cannot look every packet up, because in policy mode the packet
`esp4-decrypt` yields re-enters `ip4-input-no-checksum` on the interface the
ESP arrived on, with its RX interface unchanged, and its selectors match the
PROTECT entry that decrypted it. So:

| File | Change |
|------|--------|
| `src/vnet/buffer.h` | New vnet buffer flag `VNET_BUFFER_F_IPSEC_DECRYPTED`, the first free bit (19); the `AVAIL` bits renumbered as the header asks |
| `src/vnet/ipsec/esp_decrypt.c` | `esp_decrypt_post_crypto`, the one post-decrypt step of the sync, async and chained-buffer paths, sets the flag when a policy-mode (`!is_tun`) packet goes to `ip4-input-no-checksum` or `ip6-input`, tunnel and transport mode |
| `src/vnet/ipsec/ah_decrypt.c` | The same mark on the AH packet handed back to IP input |
| `src/vnet/ipsec/ipsec_input.c` | Both input nodes read and clear the flag on every packet. A marked packet passes and counts `IPSec decrypted packet`. An unmarked packet that is not ESP, AH or IKE is matched over the BYPASS and DISCARD entries and the PROTECT entries' selectors (addresses, protocol, ports), highest priority first: BYPASS passes it (`IPSec policy bypass`), DISCARD drops it (`IPSec policy discard`), PROTECT drops it (`IPSec cleartext matched protect`), no match passes it as before |

On equal priority DISCARD wins over PROTECT and PROTECT over BYPASS, so a tie
never passes traffic. A packet whose ports cannot be read (a non-initial IPv4
fragment, a transport header outside the first buffer) matches only an entry
whose port ranges are whole.

Not covered by the patch:

| Path | Why |
|------|-----|
| A fast-path SPD (`ipv4-inbound-spd-fast-path`, `ipv6-inbound-spd-fast-path`) | Its entries are kept out of `spd->policies`, so the lookup finds none and the SPD passes cleartext as before. Ze's VPP configuration does not enable it |
| IPv6 extension headers | Not walked: a packet with one is matched with the extension header as its protocol and no ports, as VPP's ESP lookup also reads `ip6->protocol` alone |
| Tunnel-protect (route-mode) SAs | Not marked: their packets arrive on the tunnel interface, and Ze uses policy mode |
| A decrypted packet whose inner header ends on another arc (multicast) | The mark is cleared only by the unicast input features; it is read by nothing else |
| RFC 4301 Section 5.2 step 4, the inner-selector check after decryption | Not added: a marked packet passes on the mark |

## What 0107 changes

`dpdk_device_setup` (`src/plugins/dpdk/device/common.c`) asks a driver for an
MTU of up to 8996 without reading the driver's `max_mtu`. DPDK refuses an MTU
above that maximum, VPP drops the error, and the interface never starts. A
virtio NIC whose host sets an MTU of 1500 is such a device.

With the patch the driver and the interface both get `max_mtu` in that case, and
the VPP log says so. A refused `rte_eth_dev_configure` is logged with the name of
the interface. A NIC that starts without the patch keeps its MTU, even where the
MTU of the interface is a few octets above `max_mtu`.

**The image built here has no dpdk plugin**: the Dockerfile installs no DPDK, and
VPP then leaves the plugin out. Building this image proves that 0107 applies,
and not that it compiles or works. That needs a VPP built with its DPDK.

The failure and the fix were read in the source of VPP v26.06 and DPDK 26.03.
Neither was run.

## What 0108 changes

After an overflow of its netlink socket, linux-cp dumps the links, addresses,
neighbors and routes of the kernel, and removes from VPP what a dump did not
contain. Upstream does that even when the dump failed, so live entries leave VPP
(`nl_route_process`, `src/plugins/linux-cp/lcp_nl.c`).

With the patch, nothing is removed for a dump that failed. A receive error, an
early end, an error in `NLMSG_DONE`, `NLM_F_DUMP_INTR`, and a dump socket that
could not be opened in the right namespace all count as a failure.

| After a failed dump | Behavior |
|---------------------|----------|
| Next attempt | After 2 seconds, then twice as long after each failure, up to 60 seconds. It never gives up |
| Until then | VPP follows kernel notifications again, so a failure that lasts does not freeze its routes |
| Cost | An entry whose deletion was lost, in the overflow or during an attempt, stays in VPP until a complete dump |
| Log | The cause, the number of failures in a row, the time to the next attempt, and that VPP can hold entries the kernel deleted |
| Marks | The marks on addresses and neighbors are cleared (`src/plugins/linux-cp/lcp_router.c`), because VPP does not use a marked address as a source |

The message of the patch lists what it does not cover. The failure and the fix
were read in the source and not run.

## Building and using it

Run `./le build vpp deployment`. It builds the image as `ze-vpp-deployment`
and keeps it in `le`'s persistent image cache, keyed by the Dockerfile, this
directory and the build host's CPU, because `VPP_BUILD_NATIVE_ONLY=ON` compiles
for that CPU. `./le test deployment vpp` loads that cache entry and never builds
the image: on a cold cache it refuses and names `./le build vpp deployment`. A
run started with `ZE_VPP_DOCKER_IMAGE` set to another image pulls that one
instead. The image runs on the architecture it was built on, so on an arm64
host the run also needs `ZE_VPP_DOCKER_PLATFORM=linux/arm64` and
`ZE_VPP_DOCKER_GOARCH=arm64`.
<!-- source: internal/le/build/vpp/deployment.go -- deploymentImageRecipe, buildDeploymentImage -->
<!-- source: internal/le/test/deployment/vppiface.go -- readyImage -->
