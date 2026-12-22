# Flow Export: Packet Sampling, Conntrack and Flow Records

Per-flow export: traffic-control packet sampling read over psample, conntrack dumps, BGP
enrichment, and the per-protocol flow encoders. Cross-cutting decisions are in
[the umbrella page](flow-export-0-umbrella.md).

## Flow encoders are interfaces in `flowexport`, registered by factory

<!-- source: internal/plugins/flowexport/flowtypes.go -- FlowSample, ConntrackFlow, FlowSampleEncoder, FlowRecordEncoder -->
<!-- source: internal/plugins/flowexport/encoder_registry.go -- RegisterFlowSampleEncoderFactory, RegisterFlowRecordEncoderFactory -->

The import graph forces this shape. `sflow`, `netflow9` and `ipfix` import
`flowexport`, so `flowexport` cannot import them. `FlowSampleEncoder` and
`FlowRecordEncoder` are declared in `flowtypes.go`; each protocol package holds an
adapter that implements them and registers a factory.

`FlowSample` and `ConntrackFlow` are neutral value types. They carry an owned
header copy and absolute Unix-millisecond timestamps. Each adapter converts to its
own record type and time base: NetFlow v9 wants milliseconds relative to
sysUpTime, IPFIX wants absolute milliseconds. The dispatch path in `flowexport`
therefore holds no sampling, conntrack or protocol internals.

## The export epoch is the host's boot

<!-- source: internal/plugins/flowexport/exporter.go -- exportEpoch, newExporter -->
<!-- source: internal/plugins/flowexport/boottime_linux.go -- hostBootClock -->

`newExporter` sets `startTime`, the epoch every NetFlow v9 and sFlow v5
encoder counts from, to the current time less the Linux `CLOCK_BOOTTIME`
reading (`exportEpoch`). RFC 3954 Section 5.1 defines `sysUpTime` as the
time "since this device was first booted", and sFlow v5 Section 5 the
datagram uptime as the time "since device last booted"; the device is the
router, so neither a config reload, which `configure` answers with a new
exporter, nor a daemon restart restarts the count. `FIRST_SWITCHED` and
`LAST_SWITCHED` are relative to the same epoch. The epoch is read, never
carried: each exporter asks the kernel, so nothing survives from the exporter
it replaces. The host's `/proc/stat` `btime`, which `internal/component/host`
reads, is whole seconds of wall-clock time and would put every `sysUpTime` up
to 999 ms off. Off Linux `hostBootClock` refuses, and the exporter keeps its
own start under the warning `doctor-flowexport-boot-clock-unread`. The
post-config doctor check `flow-export-boot-clock` declares that code: for a
config with a collector it reads the clock through the same
`readHostBootClock`, and reports the warning with the fix for the platform
(`checkBootClock`). The clock is the host's, so the operator's process and the
daemon read the same answer, which is why a config phase holds it.
<!-- source: internal/plugins/flowexport/doctor.go -- bootClockDoctorCheck, checkBootClock -->
<!-- test: internal/plugins/flowexport/doctor_test.go TestCheckBootClockWarnsWhenUnread -->

## Workers are platform-independent

<!-- source: internal/plugins/flowexport/sampling_worker.go -- sampling worker loop -->
<!-- source: internal/plugins/flowexport/conntrack_worker.go -- conntrack dump loop -->
<!-- source: internal/plugins/flowexport/sampling/psample_other.go -- non-Linux stubs -->

`samplingWorker` and `conntrackWorker` live in `flowexport` and call
`sampling.SetupSampling`, `sampling.NewPsampleReader` and `conntrack.NewReader`
without a build tag. The OS split lives in the `sampling` and `conntrack`
packages. The `_other.go` stubs return an error and the worker degrades to a
logged no-op.

The result is that the whole `flowexport` package compiles and unit-tests on
darwin, while the kernel netlink API paths run on Linux.

The Linux sampler installs `MatchAll` / `ETH_P_ALL` at ingress with a per-link
sample action. `TestSampleFilterKernelLifecycle` installs the production filter
in a private network namespace and reads it back from Linux. It checks the
configured rate, group and truncation, absence of an egress filter, and that
replacing or removing one sampler leaves the other unchanged. The test requires
`integration` and a kernel with `cls_matchall` and `act_sample`; it is not evidence
of statistical convergence or independence of the kernel's random draws.
<!-- source: internal/plugins/flowexport/sampling/tc_linux.go -- buildSampleFilter -->
<!-- source: internal/plugins/flowexport/sampling/tc_sflow_v5_linux_test.go -- TestSampleFilterKernelLifecycle -->

### The filter across a reload and a reconnect

Linux knows a filter by its interface and priority, not by the worker that
installed it. `exporterRun.activate` therefore stops the old exporter before it
starts the workers of the new one. In the other order the old worker deleted the
filter the new one had just installed, and Linux sampled nothing. The stop removes
each filter, so an interface that left the configuration keeps none, and a changed
rate or group needs no case of its own. A configuration that cannot start, because
a collector socket does not open, is refused by `newExporter` before `activate`
runs, and the old exporter keeps running. The packets that arrive between the stop
and the start are not sampled.

The rejected design let the old worker skip an interface the new one holds. It
needs the two workers to know each other, and a new worker that failed to install
its filter would leave the interface sampled at the old rate.

When another plugin refuses the commit, flow export goes back to the configuration it
ran before, also when the commit removed the section. `sdk.ConfigTx` keeps that
configuration and installs it again, as a new exporter
([rollback](../config/transaction-protocol.md#phase-3-rollback-conditional)).
<!-- source: internal/plugins/flowexport/register.go -- exporterRun.activate, exporterRun.serve -->
<!-- test: internal/plugins/flowexport/config_rollback_test.go TestRollbackPutsThePreviousConfigurationBack -->
<!-- test: internal/plugins/flowexport/sampling_reload_test.go TestReloadKeepsTheSamplingFiltersOfTheNewConfiguration -->
<!-- test: internal/plugins/flowexport/sampling_lifecycle_integration_linux_test.go TestSamplingSurvivesAReload -->

Linux deletes the filter with its interface, and an interface that is created again
under the same name has another index. A PPP interface does so at each reconnect.
The worker subscribes to the link events of each configured name
(`iface.Subscribe`, [interface management](../iface/management.md)), with one
goroutine for each. When the name no longer resolves, `linkChanged` drops the old
index, which Linux can give to another interface, and removes the filter. When the
name resolves to another index, it installs the filter there. An interface that does
not exist at the start is sampled when it appears. The subscription is a call inside
the daemon's process, which flow export already needs (`RunsInProcessOnly`).

The worker removes a filter by the index it installed it on, not by name. The device
can still be there when its name is not: it was renamed, a selector now matches
another device, or a lookup failed. "No such device" is success, because Linux
deleted the filter with the device. The worker tries again at its stop to remove a
filter that Linux did not remove. When two sampled interfaces swap names, each
installs its filter over the other's, so the worker records one owner for each index
and makes one change at a time (`setFilter`). Without that, one interface would
remove the new filter of the other.
<!-- source: internal/plugins/flowexport/sampling_worker.go -- samplingWorker.linkChanged, samplingWorker.forget, samplingWorker.removeFilter -->
<!-- source: internal/plugins/flowexport/sampling/tc_linux.go -- RemoveSampleFilter -->
<!-- test: internal/plugins/flowexport/sampling_reload_test.go TestSamplingFilterFollowsTheDeviceAndNotTheName -->
<!-- test: internal/plugins/flowexport/sampling_reload_test.go TestSamplingFilterRemovalIsTriedAgainAtTheStop -->

An interface Ze cannot sample is told once for each cause, under
`doctor-flowexport-sampling-setup-failed` in the log and on the report bus.
<!-- source: internal/plugins/flowexport/sampling_worker.go -- samplingWorker.follow, samplingWorker.install, samplingWorker.tellSetupFailure -->
<!-- test: internal/plugins/flowexport/sampling_reload_test.go TestSamplingFollowsAnInterfaceCreatedAgain -->
<!-- test: internal/plugins/flowexport/sampling_lifecycle_integration_linux_test.go TestSamplingFollowsAnInterfaceThatIsCreatedAgain -->

### What Ze reads of a sample

Ze reads nine attributes of a psample message. Linux numbers them from zero in
`include/uapi/linux/psample.h`, and `psample_sample_packet` sets their widths:

| Attribute | Number | Width |
|-----------|--------|-------|
| `PSAMPLE_ATTR_IIFINDEX` | 0 | 2 octets, absent when Linux knows no ingress interface |
| `PSAMPLE_ATTR_OIFINDEX` | 1 | 2 octets, present when Linux knows the egress interface: a tc filter gives it for a packet sampled as it left, and a switch driver (`mlxsw_sp_psample_md_init`) also for one sampled as it arrived |
| `PSAMPLE_ATTR_ORIGSIZE` | 2 | 4 octets |
| `PSAMPLE_ATTR_SAMPLE_GROUP` | 3 | 4 octets |
| `PSAMPLE_ATTR_GROUP_SEQ` | 4 | 4 octets |
| `PSAMPLE_ATTR_SAMPLE_RATE` | 5 | 4 octets |
| `PSAMPLE_ATTR_DATA` | 6 | the sampled octets, at most `trunc-size` |
| `PSAMPLE_ATTR_PROTO` | 14 | 2 octets, the packet's EtherType |
| `PSAMPLE_ATTR_SAMPLE_PROBABILITY` | 16 | none: its presence marks the rate as a probability |

The parser tests build their messages from these numbers and not from Ze's
constants, so a wrong constant fails them.

Open vSwitch gives the rate as a probability scaled to 2^32-1. A tc filter never does.
`rateOfProbability` turns it into the nearest 1-in-N rate, the only form sFlow has.
<!-- source: internal/plugins/flowexport/sampling/psample.go -- rateOfProbability -->

### The interface of a sample

Linux gives only the low 16 bits of an index. The worker knows the whole index and
the group of each interface it samples. A sample is Ze's when its group is the one Ze
gave the interface and its ingress index matches (`ownLink`). Two interfaces of one
group that match are an error: a sample under the wrong interface is worse than none.
An egress index does not make the sample another program's, because a switch driver
can name both interfaces of a packet it sampled as it arrived. The egress interface
is then the output of the sample, or 0 when Ze cannot tell it (`otherEnd`).

Any other sample came from another program. It is exported too, and its interface is
looked up among all interfaces of the host (`foreignLink`), where an index that two
of them share is an error. Without the group, a sample another program took on
interface 65543 would be exported under interface 7 whenever Ze samples interface 7.

A packet that another program samples as it leaves starts as the egress interface
sends it. That interface is then the data source and the output, and its link type
decides the header. The input is the ingress interface, or 0 when Linux names none
(the host sent the packet) or Ze cannot tell it: sFlow v5 Section 5 gives "0 if
interface is not known". A sample that names neither interface is refused.

Linux lists every interface to answer for one, and the goroutine that reads the
samples asks. `hostLinks` therefore lists them at most once a second, a list that
failed included. It holds at most one entry for each value of the 16 bits. A sample
of an interface created since the last list is refused until the next one.
`decodeIfIndex` also accepts an index of four octets, for a kernel that widens it.
<!-- source: internal/plugins/flowexport/sampling_source.go -- samplingWorker.ownLink, samplingWorker.foreignLink, samplingWorker.otherEnd -->
<!-- source: internal/plugins/flowexport/sampling_host.go -- hostLinks -->
<!-- source: internal/plugins/flowexport/sampling/link_linux.go -- ResolveLink, ListLinks -->
<!-- test: internal/plugins/flowexport/sampling_lifecycle_integration_linux_test.go TestSamplingExportsAnotherProgramsEgressSample -->

The interface's link type decides what a sample starts with (`linkOf`):

| Link type | A sample starts at | `header_protocol` | FCS octets added |
|-----------|--------------------|-------------------|------------------|
| Ethernet, loopback | the Ethernet header | 1 | 4 |
| none (WireGuard, tun), PPP, IPIP, IPv6 tunnel, SIT, GRE | the IP header | 11 or 12, by `PSAMPLE_ATTR_PROTO` | 0 |
| any other | not known to Ze | the worker refuses the interface by name | |

A packet on a link without an Ethernet header that is neither IPv4 nor IPv6 (MPLS
over GRE, for example) is refused with an error that names the interface.
<!-- source: internal/plugins/flowexport/sampling/link_linux.go -- linkOf -->
<!-- source: internal/plugins/flowexport/sflow/flow_adapter.go -- headerProtocol -->

### Lost samples

`PSAMPLE_ATTR_GROUP_SEQ` numbers the messages of one group, so a gap counts the
samples Linux took and Ze did not receive. It does not say which interface lost
them. `groupSequence` therefore gives a gap to an interface only while that
interface is the only one that samples into the group. In a group that several
configured interfaces share, `drops` stays 0, which sFlow v5 Section 5 prescribes
for an agent that cannot detect drops. When another program samples into the group
of one interface, Ze can no longer tell from its first sample on. `drops` then keeps
the value it had until the next reload: a counter that went back to 0 would read as
a wrap. A sample of an interface that is gone does not count as another program's,
because Ze's own filter can have taken it just before.

`drops` and `sample_pool` agree: `EncodeFlowSample` adds the rate to the pool once
for the sample and once for each lost one. Two CPUs can number their samples in one
order and queue them in the other, so a sample can arrive up to 64 behind the newest
one. It takes back the loss that its gap counted. When an exported sample has told
that loss already, the next loss pays for it, because `drops` never goes back. Until
then `drops` is one too high.

Further behind, the group was created again and started from zero, which is no loss.
A group that starts again with 64 samples or fewer behind it looks like late samples.
`groupSequence` therefore keeps which of the last 64 numbers it received, as an
anti-replay window does: a late sample brings a number not yet received, and a group
that started again repeats numbers already received, which change nothing. A number
that was lost before such a restart is taken back when the new group reaches it. The
numbers behind the first sample of a worker count as received, because no gap counted
them: the losses before it are unknown. A sample Ze received and refused is not a loss.

Two designs were rejected. One group's drops reported under each of its interfaces
counts a loss several times. A separate group for each interface, chosen by Ze,
contradicts the `group` leaf.
<!-- source: internal/plugins/flowexport/sampling_source.go -- groupSequence, samplingWorker.flowSample -->

### What Linux changed before the sample

`act_sample` runs at the ingress hook, which `__netif_receive_skb_core` calls after
two changes that Ze cannot undo. `skb_vlan_untag` has moved a VLAN tag out of the
frame, and psample has no attribute for it. Generic receive offload has merged the
frames of one flow, because `napi_gro_receive` runs before that function. The
sampled length is then the length of the merged packet.
<!-- test: internal/plugins/flowexport/sampling_worker_integration_linux_test.go TestSamplingWorkerExportsAVLANFrameWithoutItsTag -->

`PsampleReader.Read` refuses a sample with no sampling rate or no original packet
size. Linux writes both in every sample and neither is ever zero, so a zero means
Ze did not find the attribute, and a collector would compute wrong traffic from
it. A refused sample, like a message that does not parse, costs only itself:
`Read` returns the cause, and the next call returns the message after it.
<!-- source: internal/plugins/flowexport/sampling/psample_linux.go -- PsampleReader.Read -->

`samplingWorker` warns of the first failed read under
`doctor-flowexport-sample-read-failed`, and raises the same code as an error event
on the report bus (`ze show errors`). It counts the failures after that and tells
them, with the last cause, in one warning a minute later at the earliest. It looks
for a warning that is due after each read that returns, failed or not, and it
tells what is left when it stops. A burst followed by no sample at all is
therefore told whole only at the next read or at the stop. After ten failed reads in
a row the worker waits 100 ms before each further read. A sample that was read and
then refused is told the same way, but never makes the worker wait. The fix follows
the last cause: for a sample another program took (`foreignSampleError`) it names no
Ze setting, because none stops that sample.
<!-- source: internal/plugins/flowexport/sampling_worker.go -- samplingWorker.run, readFailures -->
<!-- test: internal/plugins/flowexport/sampling_worker_read_test.go TestSamplingWorkerTellsABurstAfterASuccessfulRead -->
<!-- test: internal/plugins/flowexport/sampling_worker_read_test.go TestSamplingWorkerTellsTheRestWhenItStops -->

`TestSampledHeaderHoldsTheFrameAndNothingAfterIt`
runs from the filter to the datagram in a namespace: it samples a frame on a veth
link, reads it with `PsampleReader`, encodes it, and compares the exported header
with the frame that was sent. `sampling_worker_integration_linux_test.go` runs the
whole path through `samplingWorker` to a UDP collector: an interface whose index is
above 65535, a frame longer than `trunc-size`, a VLAN-tagged frame and a tun
interface. No test shows a
NIC removing the frame check sequence: a veth pair carries none, so the four
octets Ze adds for it rest on the NIC driver removing them before Linux samples
the frame.
<!-- source: internal/plugins/flowexport/sampling/psample.go -- parsePsampleMessage, decodeIfIndex -->
<!-- source: internal/plugins/flowexport/sampling/stripped_integration_linux_test.go -- TestSampledHeaderHoldsTheFrameAndNothingAfterIt -->

## BGP enrichment reads the typed best-change event

<!-- source: internal/plugins/flowexport/enrichbgp.go -- bgpEnrichBuilder, applyBatch -->
<!-- source: internal/plugins/flowexport/enrich/radix.go -- immutable radix tree -->

Enrichment subscribes to `ribevents.BestChange` through the typed handle, not
through a raw `bus.Subscribe` (`ai/rules/plugins.md`). The in-process EventBus
arrives through `Registration.ConfigureEventBus`.

`bgpEnrichBuilder` folds best-change batches into a `map[Prefix]ASEntry`. When
the map has changed, a worker rebuilds an immutable radix tree at most once per
`enrichRebuildInterval` (five seconds) and swaps it atomically into the
`enrich.Enricher`. Per-flow readers therefore never observe a partially built
tree. `BestChangeEntry` carries `OriginAS` and `ASPath`, so `ExportFlows` fills
IPFIX IE 16 and IE 17 (`bgpSourceAsNumber`, `bgpDestinationAsNumber`).

The publisher is `bgp-rib`, so flow export declares it as an optional
dependency with a config need on `enrichment bgp` set to `true`. The need
decides the pull: with enrichment on, the resolver starts `bgp-rib` and orders
it before flow export; with enrichment off or absent, flow export does not
start the RIB. A build without `ze_bgp` still runs flow export, and a config
that turns enrichment on there is refused at load, validate and commit, naming
the leaf and the tag (`docs/architecture/plugin/feature-gates.md`, "Refusing a
setting whose provider is compiled out").

<!-- source: internal/plugins/flowexport/register.go -- OptionalDependencies, ConfigNeeds, bgpRIBPlugin -->

## Worker teardown runs outside the exporter mutex

<!-- source: internal/plugins/flowexport/exporter.go -- exporter.stop, exporter.addStopper -->

A worker `Stop()` waits for its goroutine, and that goroutine calls
`exportFlowSample` or `exportFlows`, which take `e.mu`. `exporter.stop()`
therefore sets `stopped`, closes `stopCh`, copies and clears the stopper list,
releases `e.mu`, and only then runs the stoppers. Holding the mutex across
teardown deadlocks a config reload.

## Export limits and counter sources

Conntrack export combines periodic dumps with destroy events. The destroy
listener exports a flow's residual counters when the kernel reports teardown.
If the listener cannot start, the worker logs the error and uses periodic dumps.
<!-- source: internal/plugins/flowexport/conntrack_worker.go -- conntrackWorker.Start, conntrackWorker.runDestroy -->

At boot, Stage 2 validates the configuration, opens the collector sockets and
installs any BGP enrichment subscription. The exporter stays private until
the engine acknowledges `ready`. The SDK's `OnStarted` callback then starts
the sampling and conntrack workers. From that point the conntrack worker can
report a failed destroy subscription to `show warnings` while continuing to
dump the table. If startup ends before readiness, flow export closes the
prepared sockets and subscription. A configuration applied to a running
instance activates its replacement in the same callback.
<!-- source: internal/plugins/flowexport/register.go -- exporterRun, runEngine, startFlowSubsystems -->
<!-- source: internal/plugins/flowexport/startup_test.go -- TestFlowExportStartupReportsAfterReady -->

The collector's `max-datagram-size` bounds every datagram. NetFlow v9 and IPFIX
split flow batches by address family and then by record capacity, including
padding. A failed UDP send returns an error. IPFIX sequences advance only for
records sent, as required by RFC 7011 Section 10.3.2.
Both protocols report records sent before a later datagram fails.
<!-- source: internal/plugins/flowexport/ipfix/flow_adapter.go -- FlowEncoder.EncodeFlows, FlowEncoder.sendDataMessage -->
<!-- source: internal/plugins/flowexport/netflow9/flow_adapter.go -- FlowEncoder.sendDataPacket -->

IPFIX retains the Export Time of each successfully sent flow Template message.
Subsequent flow Template and Data messages use that value as a minimum, so a
backward wall-clock adjustment cannot place data before its template.
This implements the Export Time ordering in RFC 7011 Section 8.2.
Flow record start and end timestamps are unchanged.
<!-- source: internal/plugins/flowexport/ipfix/flow_adapter.go -- FlowEncoder.sendTemplateMessage, FlowEncoder.sendDataMessage -->

All sFlow sources use expanded counter and flow samples (formats 4 and 3).
Linux permits interface indexes above the compact encoding's limit, and the
sFlow specification forbids mixing compact and expanded encodings in one
agent. The source, input and output indexes retain all 32 bits. A counter
sample occupies 120 bytes; the expanded flow sample header occupies 52 bytes.
<!-- source: internal/plugins/flowexport/sflow/counter.go -- writeCounterSample, counterSampleSize -->
<!-- source: internal/plugins/flowexport/sflow/flow.go -- writeFlowSample, flowSampleHeaderSize -->

sFlow caps each captured header to the configured bound minus its overhead.
`trunc-size` accepts up to 1500 bytes, but the exported header can be shorter.
The Ethernet sample adds four FCS bytes to both `frame_length` and `stripped`,
because the kernel packet length excludes the FCS. A sample that starts at the IP
header adds none.

Each data source keeps its `sequence_number`, `sample_pool` and `drops` together in
one per-`ifIndex` struct. They are created and reset together. `sample_pool`
accumulates the `Rate` of each sample, the lost ones included ("Lost samples"
above), in unsigned 32-bit arithmetic modulo `2^32`. It
never saturates at `0xFFFFFFFF`, which sFlow v5 Section 5 reserves for an
unavailable counter.
<!-- source: internal/plugins/flowexport/sflow/flow_adapter.go -- FlowEncoder.EncodeFlowSample, ethernetFCSOctets, sourceState -->

sFlow counters include interface type, promiscuous mode and inbound multicast.
Speed and duplex come from sysfs and are zero or unknown when unavailable.
Broadcast, outbound multicast and unknown-protocol counts carry `0xFFFFFFFF`,
the unavailable-counter value, on every poll. IPFIX packet totals use separate
64-bit kernel totals and never add the sFlow sentinel values.
<!-- source: internal/plugins/flowexport/register.go -- notifyFromRateTracker, interfaceCountersFrom -->
<!-- source: internal/plugins/flowexport/ipfix/data.go -- writeCounterRecord -->

## Independent flow interpretation

<!-- source: internal/plugins/flowexport/collectors_docker_test.go -- TestFlowExportNFDumpInterop, TestFlowExportSFlowToolInterop, TestFlowExportSFlowToolSamplePoolInterop -->

The [collector carrier](flow-export-1-counter-export.md#independent-collector-tests)
checks the records independent implementations decode from production encoder
output. NetFlow v9 and IPFIX each export one IPv4 and one IPv6 flow alongside
the counter record. The assertions require exact addresses, ports, protocol,
64-bit byte counts, packet counts and 32-bit source/destination ASNs, with no
duplicate or missing records.

For sFlow, the fixture contains an Ethernet frame carrying IPv4/UDP. `sflowtool`
must decode its MAC and IP addresses, EtherType and UDP ports, as well as the
expanded sample's source/input/output indexes. The expected 64-byte wire length,
four stripped FCS bytes and 60-byte captured header check the kernel-to-sFlow
length conversion. `TestFlowExportSFlowToolInterop` also requires one counter
sample and one flow sample with the shared sender's datagram sequence.

Sibling `TestFlowExportSFlowToolSamplePoolInterop` sends three samples per
source across two interfaces. It verifies that `sflowtool` decodes per-source
`samplePool` values (`64`, `128`, `192`) and rollover past `2^32` (`2147483648`,
`0`, `2147483648`) and never emits `4294967295`. Neither test exercises psample
or conntrack ingestion. Those producers retain their own tests.

## Facts

What other exporters and the kernel give a NetFlow v9 `sysUpTime`, which RFC 3954
Section 5.1 defines as the time "since this device was first booted".

| Fact | Source | Status | Date |
|------|--------|--------|------|
| pmacct 1.7.9's NetFlow v9 probe counts sysUpTime from its own start: nfprobe_plugin records the time of day at which the plugin starts as its system boot time, and send_netflow_v9 writes each header's uptime as the milliseconds elapsed since then. | https://github.com/pmacct/pmacct v1.7.9 src/nfprobe_plugin/nfprobe_plugin.c nfprobe_plugin, https://github.com/pmacct/pmacct v1.7.9 src/nfprobe_plugin/netflow9.c send_netflow_v9 | verified: read the gettimeofday call on flowtrack.system_boot_time in nfprobe_plugin and the uptime_ms assignment in send_netflow_v9 at tag v1.7.9 | 2026-11-29 |
| On Linux, CLOCK_BOOTTIME is a clock that cannot be set and counts from the system's boot, including any time the system spent suspended, where CLOCK_MONOTONIC leaves suspended time out; Linux 2.6.39 added it. | https://man7.org/linux/man-pages/man2/clock_gettime.2.html man-pages-current clock_gettime.2 | verified: read the CLOCK_MONOTONIC and CLOCK_BOOTTIME entries on 2026-11-29 | 2026-11-29 |
