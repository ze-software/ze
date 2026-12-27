# 4-Byte AS Number Handling (RFC 6793)

**Source:** ExaBGP `bgp/message/open/asn.py`, `bgp/message/update/attribute/aspath.py`
**Purpose:** Document 4-byte ASN handling and AS_TRANS

---

## Overview

4-byte AS numbers (ASN4) extend the AS number space from 0-65535 to 0-4294967295.

### Key Concepts

| Term | Value | Description |
|------|-------|-------------|
| AS_TRANS | 23456 | Reserved ASN for 4-byte transition |
| 2-byte max | 65535 (0xFFFF) | Maximum 2-byte ASN |
| 4-byte max | 4294967295 (0xFFFFFFFF) | Maximum 4-byte ASN |
<!-- source: internal/core/bgp/attribute/as4.go -- AS4Path, AttrAS4Path -->

---

## Capability Negotiation

### ASN4 Capability (Code 65)

```
+---------------------------+
|   Capability Code = 65    |  1 octet
+---------------------------+
|   Capability Length = 4   |  1 octet
+---------------------------+
|   4-byte AS Number        |  4 octets
+---------------------------+
```
<!-- source: internal/core/bgp/capability/capability.go -- CodeASN4=65 -->

### OPEN Message

The OPEN message's `My Autonomous System` field is 2 bytes:
- If local AS > 65535: Use AS_TRANS (23456)
- Real AS conveyed in ASN4 capability

```python
# OPEN encoding
if local_as > 65535:
    open_asn = AS_TRANS  # 23456
else:
    open_asn = local_as
```

On receipt, the peer's AS is the ASN4 capability's value only when Ze advertises
the capability on that session too. RFC 6793 Section 4.1 uses the capability "in
lieu of" My AS when "a NEW BGP speaker processes an OPEN message from another NEW
BGP speaker". A peer with `capability { asn4 disable; }` makes Ze an OLD speaker
toward it, so a four-octet peer is judged by its My AS, AS_TRANS, and the peer is
configured `remote 23456`. ExaBGP reads the capability under the same condition.
BIRD and FRR read it whenever the peer sends it, so a BIRD peer with
`enable as4 off` must name the peer's four-octet AS instead.
<!-- source: internal/component/bgp/reactor/session_open_as.go -- validateOpenPeerAS -->
<!-- source: internal/core/bgp/capability/identity.go -- OpenPeerAS -->

Every other reader of the peer's AS follows the same rule: the collision
tie-break, the RFC 6286 identifier scope, the negotiated identity, the reload
comparison (all through `judgedPeerAS`) and the AS a dynamic peer publishes at
establishment, which is what `$remote_as` resolves to in its filter chains. An
OPEN-validator plugin is told the same AS for the peer (`remoteOpenAS`).
<!-- source: internal/component/bgp/reactor/session_open_proposal.go -- judgedPeerAS -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- resolveDynamicPeerSettings -->
<!-- source: internal/component/bgp/server/validate.go -- remoteOpenAS -->

A peer configured with `capability { asn4 disable; }` and a four-octet remote AS
can never establish, because My AS cannot carry that AS. Ze refuses the config at
load ("set session asn remote 23456 (AS_TRANS), or set capability { asn4 enable; }").
A dynamic group, which accepts any AS, and an RFC 7705 migration pair with a
two-octet member are accepted. When an OPEN is refused with Bad Peer AS, the
warning's `fix` field names the change for the case at hand.
<!-- source: internal/component/bgp/reactor/session_open_as.go -- checkASN4DisabledReachable, peerASMismatchFix -->

The first-AS check follows the same judgement. It normally compares the
reconstructed path's leftmost AS with the peer AS, as the ASPA draft's Section 5
asks. That path starts with the peer's real four-octet AS, which a `remote 23456`
peer's config cannot name, so on a two-octet session whose peer is AS_TRANS the
check reads the AS_PATH attribute as received, whose leftmost AS RFC 4271
Section 6.3 names and RFC 6793 Section 4.2.2 makes AS_TRANS. BIRD compares the
received AS_PATH too (`bgp_decode_as_path`, before `bgp_process_as4_attrs`).
FRR compares the reconstructed path (`bgp_attr_aspath_check`), with its
`remote-as` naming the real AS.
<!-- source: internal/component/bgp/reactor/session_validation.go -- firstASMismatch, firstASOnWire -->
<!-- source: internal/component/bgp/reactor/session_validation_receive.go -- prepareRFC7606FirstAS -->

That wire comparison confirms AS_TRANS and nothing about the reconstructed path,
whose first AS the peer chose in its own AS4_PATH. ASPA verifies the
reconstructed path, so for a route from an AS_TRANS peer the rpki plugin
performs the neighbor-AS step itself (the ASPA draft's Sections 5.5 and 5.6,
step 2), against the peer AS the UPDATE event carries. AS_PATH [23456 65010]
with AS4_PATH [64496 65010] reconstructs to [64496 65010]; 64496 is not the
neighbor AS 23456, so the route is ASPA Invalid, as Section 5.1 says of a route
with a mismatched neighbor ASN, and re-validation keeps it Invalid. A local
`role import rs-client` is exempt, as step 2 of Section 5.5 says. Every other
eBGP peer passed the session's check on the reconstructed path, so ASPA does not
repeat it.

The consequence for an operator: with ASPA verification enabled, every route
from a peer configured `capability { asn4 disable; }` with `remote 23456` whose
real AS is four-octet is Invalid. That includes a compliant peer: following RFC
6793 Section 4.2.2 it sends AS_PATH [23456 65010] and AS4_PATH
[4200000000 65010], the path reconstructs to [4200000000 65010], and Ze cannot
confirm that the peer is AS 4200000000. A path whose first AS stays 23456 (no
AS4_PATH, or one shorter than the AS_PATH) passes the step. The rpki plugin
logs one warning per such peer, not per route, naming the fix: set the peer's
real AS as `session asn remote` and `capability { asn4 enable; }` toward it, so
the session confirms the neighbor on the reconstructed path.
<!-- source: internal/component/bgp/plugins/rpki/aspa_verify.go -- aspaNeighbor, newASPANeighbor, verifyASPANeighbor -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- handleStructuredUpdate, aspaNeighborForPeerInInstance -->

---

## AS_PATH Encoding

### When Peer Supports ASN4

AS_PATH uses 4-byte ASN encoding, and no AS4_PATH is sent:

```
Segment Type (1 byte) | Length (1 byte) | ASN1 (4 bytes) | ASN2 (4 bytes) ...
```
<!-- source: internal/core/bgp/attribute/as4.go -- ASPathNeedsAS4 -->

### When Peer Does NOT Support ASN4

Two attributes used together:

1. **AS_PATH (code 2):** 2-byte ASNs, large ASNs replaced with AS_TRANS
2. **AS4_PATH (code 17):** 4-byte ASNs with real values

```
Example: AS path [65001, 4200000001, 65002]

AS_PATH (2-byte):   [65001, 23456, 65002]   <- 4200000001 → AS_TRANS
AS4_PATH (4-byte):  [65001, 4200000001, 65002]  <- Real values
```
<!-- source: internal/core/bgp/attribute/as4.go -- AS4Path, Flags, Len -->
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiated.ASN4 -->

---

## Reconstruction Algorithm

RFC 6793 Section 4.2.3 states one procedure for a received UPDATE, and its two
halves are not separable: the AGGREGATOR decides whether the AS4_* attributes
are read at all, and only then is the AS path constructed.

### The AGGREGATOR gate

The gate applies when BOTH the AGGREGATOR and the AS4_AGGREGATOR are received.
With only one of them there is nothing to choose between, and the AS4_PATH is
used.

| AGGREGATOR AS | Aggregating node | AS path information |
|---|---|---|
| not AS_TRANS | the AGGREGATOR | the AS_PATH. The AS4_AGGREGATOR and the AS4_PATH are ignored |
| AS_TRANS | the AS4_AGGREGATOR. The AGGREGATOR is ignored | constructed, as below |

`ReconcileASPathFamily` makes that choice, and an ignored AS4_PATH reaches the
construction below as an absent one.
<!-- source: internal/core/bgp/attribute/as4.go -- ReconcileASPathFamily, selectAggregator, canonicalizeASPath -->

### An AS4_AGGREGATOR with no AGGREGATOR is dropped

Ze drops it, keeps the UPDATE, and reports the drop. **No RFC says to do this,
and the choice is ze's** (Thomas, 2026-09-09).

The shape cannot come from a conformant speaker. RFC 6793 Section 4.2.2 obliges
a sender to emit the pair: "if the NEW BGP speaker has to send the AGGREGATOR
attribute, and if the aggregating Autonomous System's AS number is a
non-mappable four-octet AS number, then the speaker MUST use the AS4_AGGREGATOR
attribute and set the AS number field in the existing AGGREGATOR attribute to
the reserved AS number, AS_TRANS." So the attribute arrives naming an
aggregating node that nothing corroborates.

No rule covers what to do with it. Both rulings in the gate above open "When
both of the attributes are received", and Section 6 calls an AS4_AGGREGATOR
malformed on its LENGTH alone: "SHALL be considered malformed if the attribute
length is not 8." A well-formed lone one is undefined rather than malformed.

The route is NOT withdrawn and the session is NOT reset. Nothing about the AS
path information is in doubt, so the attribute goes and the UPDATE continues.
The drop appears as an `ASPathDiscard`, so an operator sees it rather than
finding an attribute missing with no reason.

The two implementations ze interoperates with disagree, which is why this is
written down rather than assumed:

| Implementation | What it does with a lone AS4_AGGREGATOR |
|---|---|
| BIRD | Drops it, unconditionally, before its own pairing test (`bgp_unset_attr(attrs, pool, BA_AS4_AGGREGATOR)` in `bgp_process_as4_attrs`) |
| FRR | Keeps it and fabricates an AGGREGATOR around it (`bgp_attr_munge_as4_attrs`, under its own comment "That is bogus"), copying the AS but not the identifier, then advertises that invented node downstream |
| Ze | BIRD's answer. Inventing a node from an uncorroborated attribute puts a claim on the wire that no speaker made |
<!-- source: internal/core/bgp/attribute/as4.go -- selectAggregator -->

### The AS path construction

The AS number count decides, and it is the RFC 4271 Section 9.1.2.2 count: an
AS_SET counts as one whatever it holds, and RFC 5065 counts nothing for an
AS_CONFED_SEQUENCE or an AS_CONFED_SET.

| Count comparison | Result |
|---|---|
| AS_PATH count < AS4_PATH count | the AS4_PATH is ignored, and the AS_PATH is the AS path information |
| AS_PATH count >= AS4_PATH count | as many AS numbers and path segments as necessary are taken from the leading part of the AS_PATH and prepended to the AS4_PATH, so the result has the AS_PATH's own AS number count |

The AS4_PATH is peer-supplied and nothing verifies it, so the first row is what
stops a peer lengthening a path by sending an oversized AS4_PATH.

A confederation segment is prepended when it leads the path or sits beside a
segment that is prepended, and it spends none of the count budget. Ze walks the
leading segments in order and stops at the first segment it does not prepend,
which is what leaves a confederation segment further along unreached.

`MergeAS4Path` owns the whole construction. `ReconcileASPathFamily` uses it at
ingest, and `asPathForFilter` uses it for the policy dry-run display.
Filters read declared route fields, not this display text.

A malformed AS4_PATH, a zero-length one included, is discarded and logged, and
the AS_PATH is used. Confederation segments in an AS4_PATH are removed and
logged, and its other segments are used (RFC 6793 Section 6).

<!-- source: internal/core/bgp/attribute/as4.go -- MergeAS4Path, appendLeadingSegments, countASNs -->
<!-- source: internal/component/bgp/reactor/filter_format.go -- asPathForFilter -->

### Where it runs

The reconciliation runs once at ingest, and everything downstream reads one
four-octet truth. Potentially coalescible announcements prepare it after RFC 7606
classification but before the first-AS check can reject the original message.
`collapseASPathFamily` then encodes that prepared result after enforcement.
Other UPDATEs use `wireu.CollapseAS4Family` to prepare and encode together.
Both paths call `attribute.ReconcileASPathFamily` for the rule itself.

`AS4FamilyPlan` retains reconstructed values it owns. Values already in canonical
form, including a selected AS4_AGGREGATOR, are retained as offsets rather than
borrowed slices. Encoding rebinds them to the current payload, even if new
withdrawals moved its attribute section. This lets coalescing recycle the
original read buffer without repeating reconciliation or copying that buffer.
`TestAS4FamilyPlanRebindsPayload` clears the original buffer before encoding a
replacement payload with a moved attribute section.

The reconciled AGGREGATOR retains the Partial bit of the attribute selected as
the information about the aggregating node. An OLD speaker's mappable
AGGREGATOR supplies that bit when its value is widened; when AS4_AGGREGATOR is
selected, its own received header supplies the bit. A NEW speaker's original
AGGREGATOR supplies it while the AS4 companion is discarded. Partial on an
ignored attribute does not mark the selected information partial.

Prepared encoding rebinds the selected header and value through the same span,
so recycling the original buffer or moving the withdrawal section cannot change
which attribute supplies Partial. Narrowing the canonical AGGREGATOR for an OLD
destination also retains its received Partial bit in the rewritten AGGREGATOR.
These are conversions of surviving information, not a new rule for attaching an
attribute or replacing it through explicit policy. RFC 4271 Section 5 forbids
clearing Partial set by a previous AS when the recognized optional-transitive
attribute is accepted and passed along.
<!-- source: internal/component/bgp/wireu/aspath_collapse.go -- AS4FamilyPlan.WriteTo -->
<!-- source: internal/component/bgp/wireu/aspath_transcode.go -- TranscodeASPath -->
<!-- test: internal/component/bgp/wireu/partial_aggregator_test.go TestAggregatorPartialSurvivesAS4Collapse -->
<!-- test: internal/component/bgp/wireu/partial_aggregator_test.go TestAggregatorPartialSurvivesASWidthTranscode -->
<!-- test: internal/component/bgp/wireu/partial_aggregator_selected_test.go TestSelectedAggregatorPartialSurvivesCollapse -->

No AS4_PATH and no AS4_AGGREGATOR survives that step. RFC 6793 Section 4.1
forbids carrying either between NEW BGP speakers, and everything downstream of
the reconciliation is one, so the RIB stores a canonical path, both forward
rails relay canonical bytes, and neither rail needs a Section 4.2.3 step of its
own. FRR (`aspath_reconcile_as4`, from `bgp_attr_parse`) and BIRD
(`bgp_process_as4_attrs`) place it on the receive decode for the same reason.

The reconciled payload is four-octet while the session's receive context still
describes the wire, so it is carried by a `WireUpdate` relabeled with
`fwdContextIDWithASN4(recvCtxID, true)`
(`docs/architecture/encoding-context.md`). The export input a forwarded route
records for its refresh is that relabeled section too, so it names a
four-octet width even when the source speaks two octets
([JSON format](../api/json-format.md), `pre-policy-asn4`).
<!-- test: internal/component/bgp/reactor/forward_prepolicy_rails_test.go TestForwardTwoOctetSourceRecordsReconciledInput -->

An UPDATE that RFC 7606 treats as withdrawn never reaches the collapse: ingest
synthesizes its withdrawals instead. A withdrawal holds no AS number, so it is
already in the four-octet form, and it carries the same relabeled context. An
export member that reads `as-path` refuses a two-octet context, so without the
relabel every treat-as-withdraw from a two-octet peer left the route-server fast
path for the plugin rail.
<!-- source: internal/component/bgp/reactor/session_read.go -- processValidatedMessage -->
<!-- source: internal/component/bgp/policyview/readers.go -- requireFourOctet -->

The bytes an observer records are NOT the reconciled ones. `processMessage`
hands `onMessageReceived` the socket's own body beside the reconciled
`WireUpdate`, so an MRT archive and a pcap keep recording what the peer sent.
<!-- source: internal/component/bgp/reactor/session_read.go -- collapseASPathFamily -->
<!-- source: internal/component/bgp/wireu/aspath_collapse.go -- CollapseAS4Family, PrepareAS4Family, AS4FamilyPlan -->
<!-- source: internal/component/bgp/reactor/session_validation_receive.go -- prepareRFC7606FirstAS -->
<!-- source: internal/component/bgp/wireu/rfc6793_aspath_collapse_test.go -- TestAS4FamilyPlanRebindsPayload -->

### What it costs

An UPDATE from a NEW BGP speaker carrying neither AS4 attribute costs nothing:
`CollapseAS4Family` answers 0, the caller keeps the payload it already has, no
AS_PATH is parsed and nothing is allocated. `BenchmarkCollapseAS4FastPath`
carries a ceiling of 0 allocations in `internal/perf/allocgate.go`, so a
regression on that path is a red gate rather than a review question.

A two-octet session, or any UPDATE carrying an AS4 attribute, takes the slow
path: one attribute-section walk, the reconciliation, and one heap payload sized
by `CollapseAS4FamilySize`. That is a mixed-width peering, not a fleet of NEW
speakers.

---

## AS4_AGGREGATOR

Similar to AS_PATH, the AGGREGATOR attribute has a 4-byte and a 2-byte form, and
AS4_AGGREGATOR carries the real AS beside the 2-byte one:

| Attribute | Code | ASN Size | Used When |
|-----------|------|----------|-----------|
| AGGREGATOR | 7 | 4 bytes | Peer supports ASN4 |
| AGGREGATOR | 7 | 2 bytes | Peer doesn't support ASN4 |
| AS4_AGGREGATOR | 18 | 4 bytes | Peer doesn't support ASN4 + large AS |
<!-- source: internal/core/bgp/attribute/as4.go -- AS4Path code=17, AS4Aggregator code=18 -->

### AGGREGATOR Format

```
+---------------------------+
|   AS Number (2 or 4 bytes)|  Depends on ASN4 capability
+---------------------------+
|   Aggregator IP (4 bytes) |
+---------------------------+
```

### Encoding Logic

```python
def pack_aggregator(asn, ip, peer_supports_asn4):
    if peer_supports_asn4:
        # Single AGGREGATOR with 4-byte ASN
        return pack('!L', asn) + ip.packed
    else:
        if asn > 65535:
            # AGGREGATOR with AS_TRANS + AS4_AGGREGATOR with real
            agg = pack('!H', AS_TRANS) + ip.packed
            as4_agg = pack('!L', asn) + ip.packed
            return pack_attr(7, agg) + pack_attr(18, as4_agg)
        else:
            # Single AGGREGATOR with 2-byte ASN
            return pack('!H', asn) + ip.packed
```

---

## ExaBGP Implementation

### ASN Class

```python
class ASN(Resource):
    MAX_2BYTE = 65535
    MAX_4BYTE = 4294967295

    def asn4(self) -> bool:
        """True if this ASN requires 4-byte encoding."""
        return self > self.MAX_2BYTE

    def pack_asn(self, asn4: bool) -> bytes:
        """Pack as 2 or 4 byte value."""
        return pack('!L' if asn4 else '!H', self)

    def trans(self) -> ASN:
        """Return AS_TRANS if 4-byte, else self."""
        if self.asn4():
            return AS_TRANS
        return self

AS_TRANS = ASN(23456)
```

### ASPath.pack_attribute()

```python
def pack_attribute(self, negotiated: Negotiated) -> bytes:
    if negotiated.asn4:
        # Peer supports ASN4, send 4-byte format
        if self._asn4:
            return self._attribute(self._packed)
        else:
            # Convert to 4-byte
            return self._attribute(self._pack_segments_raw(self.aspath, asn4=True))

    # Peer doesn't support ASN4
    has_large_asn = False
    astrans = []

    for content in self.aspath:
        local = content.__class__()
        for asn in content:
            if not asn.asn4():
                local.append(asn)
            else:
                local.append(AS_TRANS)  # Replace with 23456
                has_large_asn = True
        astrans.append(local)

    message = self._attribute(self._pack_segments_raw(tuple(astrans), asn4=False))
    if has_large_asn:
        # Add AS4_PATH with real values
        message += AS4Path._attribute(AS4Path._pack_segments_raw(self.aspath, asn4=True))

    return message
```

---

## Wire Examples

### 4-byte peer: AS path [65001, 4200000001]

```
AS_PATH attribute:
  02              # AS_SEQUENCE
  02              # 2 ASNs
  00 00 FD E9     # 65001
  FA 56 EA 01     # 4200000001
```

### 2-byte peer: AS path [65001, 4200000001]

```
AS_PATH attribute:
  02              # AS_SEQUENCE
  02              # 2 ASNs
  FD E9           # 65001 (2 bytes)
  5B A0           # 23456 = AS_TRANS (2 bytes)

AS4_PATH attribute:
  02              # AS_SEQUENCE
  02              # 2 ASNs
  00 00 FD E9     # 65001 (4 bytes)
  FA 56 EA 01     # 4200000001 (4 bytes)
```

---

## Ze Implementation Notes

### ASN Type

```go
type ASN uint32

const (
    MaxASN2Byte ASN = 65535
    MaxASN4Byte ASN = 4294967295
    ASTrans     ASN = 23456
)

func (a ASN) Is4Byte() bool {
    return a > MaxASN2Byte
}

func (a ASN) Pack(asn4 bool) []byte {
    if asn4 {
        buf := make([]byte, 4)
        binary.BigEndian.PutUint32(buf, uint32(a))
        return buf
    }
    buf := make([]byte, 2)
    binary.BigEndian.PutUint16(buf, uint16(a))
    return buf
}

func (a ASN) Trans() ASN {
    if a.Is4Byte() {
        return ASTrans
    }
    return a
}
```

### Sending AS_PATH

The announce rail (`update text`, `update hex`, a replay of a held route) builds
over the attribute block its caller named, and that block has a width of its
own: `update hex` labels every block four-octet, and the export input of a
replay keeps the width of the session it was first sent on. The rail copies the
block's AS_PATH as it stands only while that width is the destination's. When
the widths differ, or RFC 4271 Section 5.1.2 owes a prepend, it decodes the path
and encodes it for the destination session:

| Block | Destination | AS_PATH sent | AS4 attributes sent |
|-------|-------------|--------------|---------------------|
| four-octet | four-octet | copied | the block's own |
| four-octet | two-octet | two-octet, AS_TRANS for each non-mappable AS | AS4_PATH when the path holds a non-mappable AS, unless the caller named one |
| two-octet | four-octet | the path RFC 6793 Section 4.2.3 constructs from the block's AS_PATH and AS4_PATH | none: AS4_PATH and AS4_AGGREGATOR are dropped, and AGGREGATOR is sent with the four-octet aggregating node |
| two-octet | two-octet | copied, or the constructed path re-encoded when a prepend is owed | the block's own, or a regenerated AS4_PATH beside a re-encoded path |

A two-octet block is read through the receive-side reconciliation
(`attribute.ReconcileASPathFamily`), so a prepend extends the real path and a
four-octet peer is never sent AS_TRANS in place of it. This is what lets a
peer-up replay restate a route on a session that negotiated the other width
than the one the route was first sent on. A block whose AS_PATH does not read at
its own width is refused, never copied to a destination of the other width.

<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- planBatchAttrs -->
<!-- source: internal/component/bgp/reactor/announce_as_width.go -- twoOctetBaseTruth, planASPathWidth -->
<!-- test: internal/component/bgp/reactor/replay_input_test.go -- TestAnnounceReplayEncodesForDestinationWidth -->

```go
func (p *ASPath) Pack(neg *Negotiated) []byte {
    if neg.ASN4 {
        return p.pack4Byte()
    }

    // 2-byte peer
    hasLarge := false
    trans := make([]Segment, len(p.segments))
    for i, seg := range p.segments {
        trans[i] = make(Segment, len(seg))
        for j, asn := range seg {
            if asn.Is4Byte() {
                trans[i][j] = ASTrans
                hasLarge = true
            } else {
                trans[i][j] = asn
            }
        }
    }

    result := packASPath(trans, false)
    if hasLarge {
        result = append(result, packAS4Path(p.segments)...)
    }
    return result
}
```
<!-- source: internal/core/bgp/attribute/as4.go -- AS4Path.WriteTo -->
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiated.ASN4 -->

---

**Last Updated:** 2025-12-19
