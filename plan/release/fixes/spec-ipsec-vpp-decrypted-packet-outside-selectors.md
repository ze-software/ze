# Spec: ipsec-vpp-decrypted-packet-outside-selectors

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | VPP is a dataplane of the first release. As read, a peer with a tunnel to a Ze on VPP can send packets with any inner source and destination through it, and nothing compares them with what the tunnel negotiated |
| RFC gaps | RFC4301-5.2-2, RFC4301-5.2-11, RFC4301-6.2-5 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect, as read.** Ze on VPP decrypts a packet that came in on a tunnel, and passes it on without comparing its addresses, protocol and ports with the selectors of that tunnel. Nobody has run it. The first phase of this spec is the proof.

**An example.** The head office runs Ze with `vpn ipsec backend vpp`. Its WAN interface is `uplink`, and its LAN is `10.0.0.0/16`. It has a tunnel to each of two branches. Another network, `10.9.0.0/16`, is behind the head office and in no tunnel.

| Tunnel | Local side | Remote side |
|--------|------------|-------------|
| `leeds` | 10.0.0.0/16 | 10.1.0.0/16 |
| `york` | 10.0.0.0/16 | 10.2.0.0/16 |

| What the router in Leeds puts into its own tunnel | RFC 4301 | Ze on VPP, as read |
|---------------------------------------------------|----------|--------------------|
| From 10.1.0.5 to 10.0.0.20 | Pass | Passes |
| From 10.2.0.5, a host of York, to 10.0.0.20 | Drop | Passes. The server takes it for York |
| From 10.1.0.5 to 10.9.0.20, a network that the head office never offered | Drop | Passes, when VPP has a route to it |

The head office loses two things that the selectors promise: that a source belongs to the tunnel it came from, and that a branch reaches only the networks it was given. The answer to a forged source goes to York and not to Leeds. So Leeds can send, but it sees no answer, and that is enough for a protocol that needs none.

**Who can do this.** Somebody who holds the keys of a tunnel: the operator of the branch router, or an attacker who took that router over.

**Who cannot.**

| Who | Why |
|-----|-----|
| Somebody on the WAN without keys | VPP drops ESP that it cannot authenticate. A packet in the clear is judged by the SPD (patch `0106`) |
| A host behind an honest branch router | That router puts only what its own selectors name into the tunnel |

**The cause** (read on 2 January 2027):
1. `esp_decrypt_post_crypto` in VPP marks each packet that a policy-mode SA decrypted, and so does the AH node. `ipsec4-input-feature` and `ipsec6-input-feature` pass a marked packet before any lookup, and count `IPSec decrypted packet`. The mark is one bit. It does not say which SA decrypted the packet (patches `0106` and `0109`).
2. `installChildDataplane` (`internal/component/ike/engine/child.go`) gives an inbound tunnel SA its selectors only when the backend declares that it can hold them. The VPP backend declares neither `SAStateScopeSupported` nor `InboundStateSelectorSupported`, and `vppUnsupportedSA` (`internal/component/ike/dataplane/vpp.go`) refuses both, because the SAD entry of VPP has no field for a selector.
3. VPP finds the PROTECT entry of an ESP packet by the SPI and the outer addresses (Facts of `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`). So the selectors in that entry decide nothing about what is inside.

**This was written down when the patch was made, and was lost after that.** `third_party/vpp-patches-v26.06/README.md`, "What 0106 changes", lists under "Not covered by the patch": "RFC 4301 Section 5.2 step 4, the inner-selector check after decryption | Not added: a marked packet passes on the mark". No spec was found that owns it, and two of the three annotations do not name it.

**What Thomas ruled.** On 2026-11-20 he was asked how VPP should judge packets that arrive in the clear. He was shown options, and answered "B": decryption marks the packet, and IPsec input judges unmarked cleartext against the SPD (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, Decisions). The question and the option say nothing about a decrypted packet that its SA does not name. No record was found that he was asked about it.

**Goal:** on VPP, a decrypted packet goes on only when the selectors of the SA that brought it name it. Any other is dropped, and the operator can see that it was. Of the three RFC gaps in the header, this spec owns the VPP part only.

### What is known, and what is not

| Statement | How sure |
|-----------|----------|
| A marked packet passes before any lookup, and the SA has no selector | Read in both patches, in `child.go` and in `vpp.go` |
| A packet inside the selectors passes | Run on a real VPP: `probe-esp-decrypted` and four others of `docs/architecture/testing/interop.md` |
| A packet outside them passes | **Not proven.** No test sends one. VPP itself can hold a check in the decrypt nodes that the patches do not show (question R-1) |
| Linux drops it | Row 4 of `TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought` asks the kernel, and expects `XfrmInStateMismatch` |
| An ICMP error that misses the selectors passes too | Read. The annotation of RFC4301-6.2-5 says so |

## The proof, before any design

**Where.** The scenario `ipsec` of `./le test deployment vpp` can carry it. `decryptedProbePacket` (`internal/le/test/deployment/vppevidencecleartext.go`) already builds ESP with the key of the SA around an IPv4 echo with a chosen source and destination. `TestVPPRealCleartextProbe` already installs two inbound tunnel SAs through the real backend of Ze. The proof adds frames, and one more SA. The rows with IPv6 or an IP option need more of the builder.

Today SA 1 brings `100.64.46.0/24` to `100.64.45.0/24`. SA 2 belongs to another peer. The new SA 3 has the same two outer addresses as SA 1, so it belongs to the same peer, and has another remote network.

| Row | The frame | Owed | Expected today |
|-----|-----------|------|----------------|
| P-1 | On SA 1, inside its selectors (`probe-esp-decrypted` exists) | Passes | Passes |
| P-2 | On SA 1, from a source that no entry names | Dropped | Passes |
| P-3 | On SA 1, to a destination outside its local side | Dropped | Passes |
| P-4 | On SA 1, from a source that only SA 3 names | Dropped: SA 3 did not bring it | Passes |
| P-5 | On SA 3, the same inner packet. The control of P-4 | Passes | Passes |
| P-6 | On SA 1, inside its selectors, while an entry of another tunnel that ranks first names it too | Passes | Passes |
| P-7 | On an SA with two selector pairs, one packet of each pair | Both pass | Both pass |
| P-8 | P-2 with IPv6 inside and outside | Dropped | Passes |
| P-9 | P-3 with a multicast destination, and P-3 with an IP option in the inner header | Dropped | Not known. It decides the place of the repair |
| P-10 | On SA 1, inside its selectors, with a discard entry of the operator that ranks first | See "Beside this problem" | Passes |

P-4 and P-6 have the shape of rows 4 and 1 of `internal/component/ike/engine/forward_template_probe_integration_linux_test.go`.

**What makes a row count.**
- Each frame has a fresh sequence number. Otherwise the replay window drops it, and a drop looks like the repair.
- Each frame moves the packet counter of its SA. That shows that VPP decrypted it.
- P-2 runs once more with the final entry `discard` in the SPD, which is the default of Ze.
- When P-2, P-3 and P-4 are all dropped today, the finding is wrong. The spec then closes with that evidence, and the annotations say what the run showed.

**A second proof, with a real peer.** In `ipsec-vpp-tunnel` Ze negotiates the tunnel with a Linux peer. A packet outside the selectors has to leave that peer through the SA. The peer runs the kernel of Ze, and `installChildDataplane` gives its outbound SA the selectors too, so it may refuse to send. The design finds the way, for example a strongSwan peer with one more kernel policy for the same SA.

**One sentence to check first.** `docs/architecture/testing/interop.md` says that the scenario `ipsec` cannot pass until it starts VPP through `ze`. The Facts of ipsec-8 say that its checks of the numbers ran on 2027-01-01, and `runIPsec` (`internal/le/test/deployment/vppevidencerun.go`) runs a test program against VPP. One of the two looks wrong. Settle it before the first run.

## Candidate places for the repair

None of these is decided.

| Place | What it does | What it costs | What it cannot do |
|-------|--------------|---------------|-------------------|
| **A. The decrypt nodes of VPP** | Where the mark is set, compare the packet with the PROTECT entries that name this SA. Drop it when none matches | A larger patch: the ESP path for IPv4 and IPv6, and the AH node. Work for each decrypted packet, on the fast path. The node has to get from the SA to its entries without a walk over the whole SPD | Nothing found by reading |
| **B. IPsec input of VPP** | The mark also carries the SA. IPsec input compares a marked packet with the PROTECT entries of that SA, and no longer passes it at once | The smaller patch: the SPD and the compare functions are there already. The number of the SA has to survive `ip4-input` (R-2) | It sees only packets on the unicast path. The README of the patches says that multicast does not go there. It also says, for packets from Linux, that one with IP options leaves `ip4-input` before that path. The sender chooses both. So B alone can leave two ways around the check |
| **C. What Ze programs, with VPP as it is** | - | - | The repair. The SAD entry has no selector. The SPD is not asked about a marked packet. An interface ACL cannot tell which tunnel brought a packet, and the decision of 2026-11-20 gives the ACLs to the firewall alone |
| **D. Selectors in the SA, through a new message of the VPP API** | Ze gives VPP the selectors with the SA, as on Linux. The decrypt nodes compare | The most: a new message, new generated bindings, the takeover of the SAs of an earlier Ze, and the reading back | As A |

**Recommendation, which waits for the proof and for R-1 to R-5: A, over the PROTECT entries that Ze installs already.** The compare then happens where RFC 4301 Section 5.2 step 4 puts it, next to the decryption, and no later path goes around it. Ze already gives each inbound PROTECT entry the number of its SA (`spdEntry`), so nothing new is programmed, and there is one copy of the selectors. If P-9 and R-5 show that no decrypted packet gets past B, then B is the better choice, because its patch is smaller.

**Set aside:** let IPsec input judge a marked packet by the whole SPD, and read a PROTECT match as a pass. It needs no number of an SA, but Leeds can then still send with a source of York, because the entry of York names it. P-4 is the row that refuses this.

**What helps an operator until then, and is not the repair.** `rpf-check strict` on `uplink` may drop a forged source of the LAN. A source of York passes it when the route to York goes out of `uplink`, which is usual for a policy-based tunnel. On VPP the leaf exists for IPv4 only (`docs/guide/configuration.md`). Whether VPP applies it, or a firewall rule on `uplink`, to a decrypted packet was not read (R-7). Neither can say which tunnel brought the packet.

## The other cases

| Case | What happens, and what the repair has to keep |
|------|-----------------------------------------------|
| Several selector pairs in one SA | Ze installs one inbound PROTECT entry for each pair, all with one SA. A match of any of them passes. `tunnelStateSelectorSupported` answers yes for one pair only, so declaring it for VPP would leave these SAs without a check |
| Ports and protocols | The entry has them. Patch `0106` already says what a packet without readable ports matches: only an entry with the whole port range. So a fragment after the first is dropped on a tunnel with a port selector. The design compares that with Linux |
| Rekey, while two SAs are up | Both inbound PROTECT entries stay, one for each SA, as long as the older SA lives (`supersededSPDEntries`, RFC 7296 Section 2.8.1). So each SA still finds its own entry. `RemoveSA` takes the entries away before the SA |
| While a tunnel comes up | `installChildDataplane` installs the SA first and then its entries, one by one. An SA with two pairs has a short time with one entry. A packet of the second pair is then dropped. The design says whether anybody meets it |
| NAT traversal | ESP in UDP 4500 reaches the same decrypt nodes as bare ESP. A NAT changes the outer addresses, and the inner selectors stay. P-2 runs in both forms |
| Transport mode | VPP refuses it (`vppUnsupportedSA`, `vppProtectMode`). Nothing changes |
| Route-based mode (`vti bind`) | The VPP backend refuses an interface id (`vppUnsupportedSA`). Patch `0106` does not mark a packet of a route-mode SA. When Ze gets that mode on VPP, it needs its own answer |
| IPv6 inside an IPv4 tunnel, and the reverse | VPP keeps the entries of each family apart. Whether such a packet is decrypted at all today is not known (R-4) |
| ICMP errors | On VPP a peer has to set `icmp-error-check false`. With the repair, an error that its SA does not name is dropped. That closes the VPP part of RFC4301-6.2-5. Path MTU discovery through such an error stops, and the guide has to say so. **Transferred from `spec-rfc-weak-verdict-proof-gaps` (2027-01-02; `RFC4301-6.2-3`):** Decide whether Ze's VPP maps an outbound ICMP error to the SA of the return traffic (RFC 4301 Section 6.2). Today every peer on VPP must set `icmp-error-check false`, and the guide says so |
| A Ze that restarts beside a running VPP | The SAs and entries of the earlier Ze stay until the new one settles them (`vpp_takeover.go`). Their traffic has to go on |

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - the Facts about VPP, and the decision "On VPP, the inbound cleartext verdict"
  → Decision: decryption marks the packet, IPsec input judges cleartext by the SPD, and IPsec writes no ACL
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - Design decisions
  → Decision: traffic of a configured tunnel goes through the tunnel or is dropped
- [ ] `third_party/vpp-patches-v26.06/README.md`, patches `0106` and `0109`
  → Constraint: the patches apply in order with no fuzz, and a new one gets its own number
- [ ] `docs/research/vpp-deployment-reference.md` - Design decisions
  → Constraint: one VPP version, v26.06, and Ze runs only its own build of it
- [ ] `docs/architecture/testing/interop.md` - "Real VPP IPsec, cleartext, and AC-10 inbound proof", "End-to-end VPP IPsec tunnel proof"
- [ ] `standards/rfc/full/rfc4301.txt` - Sections 4.4.2, 5.2 (steps 4 and 5) and 6.2
- [ ] `plan/release/fixes/spec-ipsec-forged-clear-packet-enters-a-tunnel.md` - the neighbour: there the packet is in the clear and its sender has no key

## Current Behavior

**Source files read:** (on 2 January 2027)
- [ ] `internal/component/ike/engine/child.go` - `installChildDataplane`, `tunnelStateSelectorSupported`, `childPolicies`: who gets a selector
- [ ] `internal/component/ike/dataplane/dataplane.go` - `InboundStateSelectorInstaller`. Its comment says that an undeclared backend does not promise a check for each SA
- [ ] `internal/component/ike/dataplane/vpp.go` - `vppUnsupportedSA`, `installSALocked`, `RemoveSA`
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `spdEntry`, `vppSPDSelector`, `installProtectEntry`, `supersededSPDEntries`
- [ ] `internal/le/test/deployment/vppevidencecleartext.go` - `decryptedProbePacket` and the frames of the lab

**Behavior to preserve:**
- What an SA names passes, in both ESP forms, during a rekey, and beside another tunnel that names it too.
- The verdict on packets in the clear, and the frames that prove it.
- The counters that exist.

**Behavior to change:**
- A decrypted packet that its own SA does not name is dropped and counted.

## Questions for a research agent

VPP's own source answers these. An agent that reads it writes no code of Ze, and no agent that writes the patch or a test opens it (`ai/META-DECISIONS.md`, "Code and dependencies"). The patch itself changes VPP, so the design says first how `0106` and `0109` were written under that rule.

| ID | Question, for VPP v26.06 |
|----|--------------------------|
| R-1 | Does any node compare the inner packet of a policy-mode tunnel SA with anything after the decryption? |
| R-2 | Does the number of the SA in the buffer survive from the decrypt node to IPsec input? What writes over it? |
| R-3 | Can a decrypt node get from an SA to the SPD entries that name it, and at what cost with 1000 tunnels? Is it safe while the API changes the SPD? |
| R-4 | For one family inside a tunnel of the other: which list of entries finds the ESP packet, and is it decrypted? |
| R-5 | Which decrypted packets never reach IPsec input: multicast, IP options, others? |
| R-6 | Which error counters does VPP keep for each SA, and can they be read from the statistics segment? |
| R-7 | Does the order of the features apply `rpf-check` and the ACLs to a decrypted packet? |

## Beside this problem, and for the design to answer

A marked packet skips the operator's own entries too. On Linux an `in` discard entry under `vpn ipsec policy` also decides what a tunnel brings (`docs/guide/ipsec.md` says it for ICMP). On VPP, as read, it does not, and no sentence in the guide was found that says so. The requirement is RFC4301-4.4.1-10. P-10 shows it. The design says whether this repair covers it, or which spec does.

## Data Flow

### Entry Point
- An ESP packet, bare or in UDP 4500, that arrives on the interface of `vpn ipsec interface`.

### Transformation Path
1. IPsec input finds the PROTECT entry by the SPI and the outer addresses, and hands the packet to the decrypt node.
2. The decrypt node decrypts it, and marks it. **The compare with the selectors of the SA is missing here.**
3. The packet comes back to IP input, and IPsec input passes it because of the mark.
4. VPP routes it to the LAN, to another tunnel or to the router itself.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Ze to VPP | The PROTECT entries with the number of the SA, which Ze sends today | No |
| VPP to the operator | The new counter | No |

### Integration Points
- `vppBackend.ListSAs` and `handleShowVPNIPsecDataplaneSA` - what the operator reads about an SA.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | VPP forwards a decrypted packet outside the selectors | Both patches, by reading | P-2, P-3, P-4 | unvalidated |
| A-2 | Each live inbound SA has a PROTECT entry for each of its pairs | `childPolicies`, `installProtectEntry` | P-7, the rekey check | unvalidated |
| A-3 | The compare costs little | None | Measure decrypted packets per second before and after, with one tunnel and with 1000 | unvalidated |
| A-4 | No honest peer sends outside what it negotiated | RFC 4301 Section 5.1 | The counter stays 0 in the labs with a real peer | unvalidated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| ESP on the interface of `vpn ipsec interface` | → | The compare in the VPP patch | P-2, P-3 and P-4 as checks of `./le test deployment vpp scenario ipsec` |
| A tunnel that Ze negotiated on VPP | → | The same | A check in the scenario `ipsec-vpp-tunnel` |
| `show vpn ipsec dataplane sa` | → | The counter | The same check reads it |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Leeds sends from 10.1.0.5 to 10.0.0.20 | It reaches the server | - |
| AC-2 | Leeds sends from 10.2.0.5, or from an address in no tunnel, to 10.0.0.20 | The LAN sees nothing. The SA of Leeds counts one dropped packet | None |
| AC-3 | Leeds sends from 10.1.0.5 to 10.9.0.20 | The same | None |
| AC-4 | Leeds has two SAs, and sends on the first a packet that only the second names | Dropped. On the second SA the same packet arrives | None: RFC 4301 asks about the SA that brought it |
| AC-5 | An SA with several pairs, and an SA beside a tunnel that ranks first and names the packet too | What the SA names arrives | - |
| AC-6 | A ping through the tunnel during a rekey, and while Ze restarts beside VPP | No packet is lost that is not lost today, and the counter stays 0 | - |
| AC-7 | AC-2 with ESP in UDP 4500 and with IPv6. AC-3 with a multicast destination, and with an IP option inside | Dropped each time | None |
| AC-8 | An ICMP error that the SA does not name, with `icmp-error-check false` | Dropped and counted | None |
| AC-9 | The operator looks after AC-2 | A command of Ze shows, for the SA of Leeds, how many packets were dropped because they were outside its selectors. It needs no `vppctl`. It does not show 0 when it could not read the count | - |
| AC-10 | AC-2, AC-3 and AC-4, each with the repair taken out of the VPP image | The check is red | - |

The design proposes the name of the counter, its metric, and whether Ze also writes a log line with the peer and the SPI. RFC 4301 Section 5.2 step 5 calls the drop an auditable event. A log line for each packet would let the peer fill the log. An operator reads these words, so Thomas sees them before they are built.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVPPRealCleartextProbe`, with SA 3 | The SAs and entries of the proof, through the backend of Ze | |
| A test of `vppBackend.ListSAs` for the new counter | AC-9, also when the count cannot be read | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| P-1 to P-9 | `internal/le/test/deployment/` | AC-1 to AC-5, AC-7, AC-8, AC-10 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec-vpp-tunnel`, or a new one beside it | `internal/le/test/deployment/` | The design names it. The peer today is a Ze on Linux. The rule asks for another implementation, such as strongSwan | AC-2, AC-6 and AC-9 with a negotiated tunnel | |

## Subsystems changed
- `third_party/vpp-patches-v26.06` - a new patch, and its README
- `internal/component/ike/dataplane` - the counter of the drops, and the comments that describe what VPP does not check
- `internal/component/ike/cmd` - the counter in `show vpn ipsec dataplane sa`
- `internal/le/test/deployment` - the proof

### Documents that become wrong, or must say more

| Document | What it must say |
|----------|------------------|
| `standards/rfc/short/rfc4301.md`, RFC4301-5.2-2 and RFC4301-5.2-11 | See the next table |
| `standards/rfc/short/rfc4301.md`, RFC4301-6.2-5 | It names VPP already. After the repair, the part that says VPP forwards such an error goes |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The decision says that a marked packet passes, and not that step 4 of Section 5.2 is missing. Until the repair it has to say that, and afterwards where the compare is |
| `third_party/vpp-patches-v26.06/README.md` | The row "Not covered by the patch" goes, and the new patch gets its section |
| `docs/guide/ipsec.md` | It does not say that VPP leaves this check out. If the proof confirms the finding, it says so at once, and does not wait for the repair. Afterwards: the counter, and that ICMP errors outside the selectors are dropped |
| `docs/architecture/testing/interop.md` | The new rows of the probe table, and the sentence about the scenario `ipsec` |
| `ai/digests/ipsec-ike.md` | "VPP's inbound SPD covers local and transit reception": as read, true for packets in the clear only |
| `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/plugin-development/metrics.md` | The counter and its metric |

**The annotations of RFC4301-5.2-2 and RFC4301-5.2-11.** The auditor has written words for both. The main session puts them in now that this spec exists, and both rows are then judged again. They must state:

| Row | What it must state |
|-----|--------------------|
| RFC4301-5.2-2 | On VPP the match is not made: the VPP backend does not declare `InboundStateSelectorSupported`, so a tunnel SA gets no selector, and VPP passes each packet that a policy-mode SA decrypted (patch `0106`) |
| RFC4301-5.2-11 | The gap also holds each packet on an SA of VPP that misses the selectors of the SA: it is passed and not discarded |
| Both | That it was read and not run, until the proof exists. The path of this spec as the owner of the VPP part |

After the repair the same rows cite the checks of AC-2 to AC-4, and each new RFC tag needs its discrimination record.

**A sentence in another spec.** `spec-ipsec-forward-entry-hides-another-tunnel` is closed. Its final text, in the git history, no longer says that VPP passes a decrypted packet because its SA names it. It says that nobody has shown that VPP compares the two. Its sentence "Ze still drops a source that no SA of the sender names (row 9)" holds for Linux only, as read.

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | `features/ikev2-engine.md`, `features/ipsec-cli-and-diagnostics.md` | The scope gaps, and the counter |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/monitoring.md` | See above |
| Website-only and comparison | The design searches them | - |
| Wiki, updated by the wiki sync | `../wiki/ipsec.md` | Follows the guide |

## Design presentation

Not written. It waits for the proof.

### Documents departed from
none known

### Choices for Thomas
None yet. He sees the name of the counter and the form of the log line with the design.

## Implementation Steps

1. **Phase: Prove.** P-1 to P-10 in the scenario `ipsec`, against the VPP image of today
   - Verify: P-2, P-3 and P-4 are red. If all three are green, the spec closes with the evidence
   - Then: correct the guide, ipsec-8 and the annotations by what the run showed, and tell the session of the other spec
2. **Phase: Research.** R-1 to R-7, by an agent that writes no code. The answers go into the Facts of ipsec-8
3. **Phase: Design.** Choose the place, the counter and the peer of the second proof
4. **Phase: Repair.** The patch, the counter and the pages together

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 5.2, steps 4 and 5 | `vpn ipsec backend vpp`, a policy-based tunnel: "match the packet against the inbound selectors identified by the SAD entry", and "it MUST discard the packet" when they do not fit | none | P-2, P-3, P-4 | none |
| RFC 4301 Section 6.2 | `icmp-error-check false`, which VPP requires: an error that the SA does not name is dropped | `icmp-error-check true` stays refused on VPP | The check of AC-8 | The refusal tests of today |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by the main thread: `./le test deployment vpp scenario ipsec`, `./le test unit pkg path internal/component/ike/dataplane/` and `./le go lint run scope "internal/component/ike/dataplane"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete the `/ze-review` gate, land Commit A and Commit B
