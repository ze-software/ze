# IS-IS Authentication

Per-PDU sign-on-send and verify-on-receive for all four PDU classes across both
levels, plus a key store built from YANG key chains. Three authentication types
are implemented: cleartext (type 1, sanity only), HMAC-MD5 (RFC 5304, type 54),
and the RFC 5310 generic-crypto family (type 3) covering HMAC-SHA-1, 224, 256,
384 and 512.

The **wire** contract, the TLV-first requirement, field zeroing, send and receive
order, and authenticated purges are documented in
[`../wire/isis.md`](../wire/isis.md) under "Authentication". This page carries the
structural decisions.

| Concern | File |
|---------|------|
| Algorithm types, errors, Apad, PDU classifier | `packet/auth_types.go` |
| Sign, layout, digest, checksum ordering, purge strip | `packet/auth_sign.go` |
| Verify and receive helpers | `packet/auth_verify.go` |
| Key store, lifetimes, chain resolution, refusals | `auth_keystore.go` |
| Engine glue | `auth_wiring.go` |
| The remembered answer for held LSPs | `auth_memory.go` |

## Decision: the crypto backend is runtime-free

It lives in the `packet` subpackage, operates on raw PDU bytes only, and imports
no config, circuit or database layer. It is testable on bytes alone. The
three-file split is size, not behavior.

Caller-supplied keys and raw PDU type octets retain safe unknown-value results.
After algorithm validation and PDU decoding, the private digest, hash and PDU
class helpers assert `BUG` for an impossible value. `AuthAlgoNone` and
`AuthAlgoCleartext` still have no fixed digest length or hash constructor.

<!-- source: internal/plugins/isis/packet/auth_types.go -- authTypeFor, digestLen, newHash, classOf -->
<!-- source: internal/plugins/isis/packet/auth_sign.go -- SignPDU, tlvRegionStart -->
<!-- source: internal/plugins/isis/packet/auth_verify.go -- VerifyPDU, authLayoutForReceived -->

<!-- source: internal/plugins/isis/packet/auth_sign.go -- SignPDU, computeDigest, finalizeLSPChecksum, StripPurgeBody -->
<!-- source: internal/plugins/isis/packet/auth_verify.go -- VerifyPDU, verifyKey, authLayoutForReceived -->

## Decision: the pre-image differs per algorithm

The two RFCs disagree and an interop peer follows its RFC literally:

| Family | Authentication Data before the digest |
|--------|----------------------------------------|
| HMAC-MD5 (RFC 5304 section 2) | **zeroed** |
| HMAC-SHA (RFC 5310 sections 3.3 and 3.5) | filled with **Apad**, the value `0x878FE1F3` repeated |

Apad is applied on both sign and verify. Getting this wrong silently breaks every
HMAC-SHA digest against a conforming peer while HMAC-MD5 keeps working, so both
pre-images are pinned by name in the tests.

<!-- source: internal/plugins/isis/packet/auth_types.go -- the Apad fill, authTypeFor, digestLen, classOf -->

## Decision: one verify chokepoint, one sign hook per PDU class

The engine glue installs per-level signers on the originator and the flooder, a
per-interface hello signer on each circuit, and **one** verify hook on the PDU
dispatcher that runs before any handler routes the PDU to adjacency, database or
SNP processing.

No PDU path can therefore skip authentication when a chain is configured. A
wrong, missing, or not-first TLV 10 under configured authentication is rejected
before any state is touched, and the reject site increments the failure counter.

The hook asks two separate questions. **Does a chain protect this PDU class?** If
not, the PDU passes. **Which of its keys are valid now?** If none is, the PDU is
rejected. An empty key list means "no authentication" to `packet.VerifyPDU`, so
the hook MUST NOT call it for a chain with no valid key.

Every signer answers the bytes to send, or nil, and **nil means the PDU MUST NOT
be sent**. It is nil when the chain has no key valid for sending and when signing
failed. RFC 5310 section 3.4 says: "If IS-IS is unable to find an active key, then
the PDU is discarded."

<!-- source: internal/plugins/isis/auth_wiring.go -- setKeyStore, installCircuitSigner, signLevelPDU, verifyFrame -->
<!-- source: internal/plugins/isis/server.go -- the dispatcher verify hook -->
<!-- test: internal/plugins/isis/auth_no_key_test.go TestChainWithNoUsableKeyRejectsEveryPDU, TestNothingIsSentUntilAKeyIsActive -->

Glue lives in `auth_wiring.go`, a sibling of `lsdb_wiring.go` and
`dis_wiring.go`, rather than being threaded through the circuit and database
packages.

## Decision: the key store selects one signing key and accepts many

The store resolves the YANG key chains into runtime keys, decoding the encoded
secrets into HMAC keys held only in memory. It selects a **single** active
signing key per chain, the first whose send lifetime contains the current time,
and accepts **all** keys whose accept lifetime contains it, which is what makes
rotation hitless.

A window includes the whole second it ends in (`lifetime.contains`). A key that ends
at 23:59:59 followed by a key that starts at 00:00:00 leaves no gap. The gap rule below
reads an end the same way, an end with a fraction of a second included.

A chain on a level that is never formed has no effect. `withFormedChains` removes the
chain of each level the instance does not form and, on an interface, of each level its
circuit does not form. The engine builds its key store from that config, and the gap
rule and the doctor check use it too. Such a chain signs nothing, requires nothing on
receive, is not refused for a gap, a missing key or a key Ze cannot use, and gives no
warning about its keys. A date or a
password that Ze can never use is still refused in it.

A local level enum keeps the store free of a database or adjacency import.

<!-- source: internal/plugins/isis/auth_keystore.go -- the key store, lifetime.contains, decodeSecret, withFormedChains -->
<!-- source: internal/plugins/isis/server.go -- setConfig -->

## Decision: the signer is part of what an own LSP was built from

The database stores an own LSP as signed bytes and re-floods those bytes. The
signer (`pduSigner`: off, ready with a key, or blocked) is therefore recorded with
the rest of the origination input, for the own LSP and for the pseudo-node LSP. The
record decides when to originate again. It never decides what may be sent: that is
read from the stored bytes. The signers are always installed, with or without a key
chain, and read the key store at each PDU, so a chain that a commit adds is used
from then on. Six rules follow:

- **A changed signer re-originates.** The aging tick compares the recorded signer
  with the current one every second. This covers a commit that changes only the key
  chain and a rollover that happens by time. Two signers are equal when algorithm,
  key ID and secret are equal. The name of the chain does not reach the wire, so it
  does not count.
- **An LSP signed with another key is held.** `holdOwnLSP` checks the very bytes the
  flooder is about to send against the current key, and keeps them off the wire
  until the LSP is signed again. SRM stays set, so the flood is owed and not lost.
  LSPs from other systems are never held (see "Limit: LSPs received before the chain"
  below).
- **A blocked level changes nothing in the database.** No LSP is stored, no
  sequence number is used, and a wraparound does not start. A PSNP is not built,
  so its acknowledgements wait. A pseudo-node purge that cannot be signed is
  recorded as owed and sent by the aging tick once a key is valid.
- **A withdrawal is signed again too.** Re-origination covers only LSPs this node
  still originates, so the aging tick also writes a stored purge again when its
  authentication is not the current one, at the same sequence number
  (`renewWithdrawals`).
- **A changed System ID withdraws the earlier LSPs.** The same pass purges each own
  LSP under an earlier System ID, pseudo-node LSPs included. A commit that changes the
  System ID replaces every circuit, and closing a circuit clears its flood flags, so
  `reconcile` ends with `finishWithdrawals`, which purges and floods again once the new
  circuits are open. A reconcile that failed skips it, because the installer then
  restores the previous config. The reconcile that restores it runs
  `finishWithdrawals`, which purges what the refused System ID originated.
- **A claim holds that purge back for 60 seconds.** An LSP that another router claimed
  may belong to that router, so this node waits `ZeroAgeLifetime` after its own higher
  answer. A router that uses the ID claims it again, and its LSP then replaces the copy
  stored here. This router's own LSP from before a restart also arrives as a claim, and
  nobody repeats that one, so the purge goes out. [`isis-6-lsdb.md`](isis-6-lsdb.md)
  has the rule in full.

No timer or goroutine was added: all of this runs from the existing aging, flood
and re-election ticks. A Hello that cannot be signed returns
`circuit.ErrHelloNotSigned`, so the existing hello-send-failed report covers it.

A point-to-point circuit signs its Hello before it sends the ISO 9542 ISH, so a
circuit whose Hello cannot be signed sends neither. The ISH still goes out first.
An ISH can carry only a cleartext password. A chain with only HMAC keys leaves the
ISH unsigned, and a received unsigned ISH is accepted there only while one of those
keys is valid for receiving. The password of either level signs the one ISH, so a
level with no password valid for sending is reported only when the other level has none
either.

<!-- source: internal/plugins/isis/auth_keystore.go -- pduSigner, signerFor, signed -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- originate, refreshDueLevels, holdOwnLSP, renewWithdrawals, finishWithdrawals, yielded -->
<!-- source: internal/plugins/isis/lsdb/origination.go -- RenewWithdrawals, EarlierPurges, yieldedLocked -->
<!-- source: internal/plugins/isis/ish_auth.go -- signISHPDU, verifyISHFrame -->
<!-- source: internal/plugins/isis/circuit/runtime.go -- sendP2PHello -->
<!-- test: internal/plugins/isis/auth_renew_test.go TestStoredPurgeIsSignedAgainAfterAKeyChange, TestSystemIDChangePurgesTheEarlierLSPs, TestISHNeedsAReceiveKeyOfTheCircuit -->
<!-- source: internal/plugins/isis/dis_wiring.go -- retryPseudonodePurges -->
<!-- source: internal/plugins/isis/lsdb/flooding.go -- SetOwnLSPHold -->
<!-- test: internal/plugins/isis/auth_no_key_test.go TestKeyChangeReoriginatesOwnLSPs, TestStoredUnsignedLSPIsHeldWhenAChainIsConfigured, TestPseudonodePurgeWaitsForAKey -->

## Decision: the answer about a held LSP is remembered

An LSP is sent again on each flood tick until every peer acknowledges it, and the hold
test decodes its bytes and, with a key, computes a digest. `ownAuthMemory` therefore
keeps the answer per level, for the stored bytes and the signer that was asked about:

- The key is the address of the first stored byte. The database never writes to stored
  bytes, and the map keeps them from being freed, so one address always means the same
  bytes. An LSP that is signed again is new bytes, and gets a new answer.
- All answers of a level are dropped when its signer changes, by a commit or by time.
- A level keeps at most 1024 answers, and drops them all when it needs one more.
- A node that never had a key chain has only unsigned LSPs, so it skips the test. The
  test stays on after the last chain is removed, because LSPs signed before that are
  still stored.

<!-- source: internal/plugins/isis/auth_memory.go -- ownAuthMemory, signed, maxRememberedLSPs -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- holdOwnLSP -->

## Limit: LSPs received before the chain

Ze authenticates a PDU when it arrives and never again. An LSP that another system
sent without authentication before a chain was added to the level stays in the
database. SPF uses it, and Ze still floods it as it arrived, until it ages out or its
originator sends a newer LSP that passes authentication. The hold covers only LSPs this
node originated, because only the originator can sign an LSP. A neighbor that requires
authentication discards such an LSP.

An operator can find these LSPs with `show isis database | recursive`: they carry no
TLV of type 10. Setting the chain on every router of the level makes each originator
send a signed LSP. Restarting Ze empties the database at once, and drops the
adjacencies.

<!-- source: internal/plugins/isis/auth_wiring.go -- verifyFrame -->
<!-- source: internal/plugins/isis/lsdb/flooding.go -- held, floodCircuitLevel -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- databaseDetailSnapshot, initLSDB -->

## Decision: fail closed on a bad lifetime and on a bad key

Ze never accepts an invalid key chain. A commit, a reload, `ze config validate` and a
start refuse the same mistakes with the same text. `validateKeyChainWithPrefix` refuses all of them
except the gap, and its answer does not depend on the clock. `refuseSendGapWithPrefix` refuses the
gap, and a start only logs it. An absent bound is open. A chain is in use when a formed
level or circuit names it. Each refusal names the chain or the leaf and prints one command:

| Refused | In which chains | Why | Command the message prints |
|---------|-----------------|-----|----------------------------|
| A `start` or `end` that is not in RFC 3339 format | Every chain | Ze cannot tell when the key is valid | `delete` that leaf |
| An `end` that is not after its `start` | Every chain | The key would be valid for one second at most, so one of the dates is wrong | `delete` the `end` leaf |
| A cleartext password longer than 254 octets | Every chain | No authentication TLV can carry it | `delete` the `secret` leaf |
| A chain with no key | In use | IS-IS would send and accept nothing that needs it | `ze config edit` |
| A key with no secret | In use | Ze can sign and verify nothing with it | `ze config edit` |
| A secret in `$9$` form that cannot be decoded | In use | Ze can sign and verify nothing with it | `delete` the `secret` leaf |
| An algorithm Ze does not know | In use | Ze can sign and verify nothing with it | `set` the `algorithm` to `hmac-sha-256` |
| A time between two send windows in which no key can sign | In use | The chain would send nothing in it | `set` the later `start` to the earlier `end` |

The schema refuses an unknown algorithm first, in every chain, because `algorithm` is an
enumeration (`validateLeafRestrictions`). The row above is what a config that did not pass
through the schema gets.
<!-- source: internal/component/config/leaf_value.go -- validateLeafRestrictions -->

When only the operator knows the missing value, the command opens the editor and the
message names what to set.

Deleting an `end`, unreadable or not after its `start`, leaves a key with no end. An
operator who wants the key to stop must set a correct `end` afterwards. The commands put
quotes around a chain name that needs them. No command carries a placeholder for a
date or a secret, because a pasted placeholder would be stored as the value.

A gap that is over is not refused, because it can never stop a PDU again. Accept
windows have no gap rule, because which key a neighbor signs with is decided on the
neighbor. The time before the first send window and after the last one is not refused
either, because an operator can commit a chain before it starts.

A commit, `ze config validate` and a reload that changes a running IS-IS refuse the gap.
The start does not (`configParser.start`): the clock can be wrong then, and a device
whose clock starts in the past would take a gap that is over for one to come. The start
logs each gap as a warning, and Ze sends nothing that needs the chain while the gap
lasts. A SIGHUP reload that adds `isis` to a running Ze starts the plugin, and the plugin
cannot tell that from a boot. That reload therefore logs a gap and does not refuse it.

`ze config validate` runs the parse of the commit through the plugin's
`InProcessConfigVerifier`, so it refuses what the commit refuses, in the same words.

`checkKeyChains` gives the IS-IS verdict of `ze doctor`. A chain that IS-IS does not
start with is an error. A gap that is not over, no key valid now for sending, and no
key valid now for receiving are warnings. For a chain with no valid key, the fix deletes the
`send-lifetime` or the `accept-lifetime` of its last key. `ze doctor`
also runs the verifier of the commit, so a gap appears a second time, as the error
`config-plugin-verify`.

A chain that nothing uses can hold a key with no secret, or with a secret that cannot be
decoded. The key store **drops** such a key, and the key has no effect. As a second
defense, a chain in use with no key left still requires authentication, so Ze never falls
back to unsigned PDUs. Chain size is capped to bound verify cost against a forged-PDU
flood.

<!-- source: internal/plugins/isis/auth_keystore.go -- parseLifetime, validateKeyChainWithPrefix, refuseUnusableKeyWithPrefix, refuseKeyWindowWithPrefix, refuseLongPasswordWithPrefix, refuseSendGapWithPrefix, resolveChain -->
<!-- source: internal/plugins/isis/config_tx.go -- parseRuntimeConfigAt, parseClockFreeConfig, configParser, verifyISISConfig -->
<!-- test: internal/plugins/isis/auth_start_refused_test.go TestEveryRouteRefusesTheSameKeyChainFaults, TestStartIn1970SignsOnceTheClockIsSet, TestStartIn1970LogsAGapThatIsOver -->
<!-- source: internal/plugins/isis/doctor.go -- checkKeyChains, checkKeyChainsWithPrefix, noUsableKeyDiagnosticWithPrefix -->
<!-- source: internal/component/config/validate_semantic.go -- ValidateSemantics -->
<!-- test: internal/plugins/isis/auth_lifetime_test.go TestUnreadableKeyLifetimeIsRefused, TestKeyWithUnreadableLifetimeIsNeverUsed -->
<!-- test: internal/plugins/isis/auth_window_test.go TestKeyWindowThatEndsBeforeItStartsIsRefused, TestSendWindowGapIsRefused -->

## Decision: constant-time compare everywhere

Every digest comparison uses `hmac.Equal`. There is no byte-equality or `==` on
any digest path. Cleartext also compares the password in constant time.

## Decision: one scratch buffer per verify, not one per candidate key

The verify path copies the received PDU into one scratch buffer for the whole key
chain, so a multi-key rotation chain does not allocate a copy per candidate, and
the caller's receive buffer is never mutated. The digest routine restores every
field it zeroes, so the scratch is reusable across candidate keys.

## Trap: a point-to-point hello is level-agnostic on the wire

There is one point-to-point IIH PDU type and it carries no level bit, so a
receiver cannot tell from the bytes which level negotiated. RFC 1195 section 5.3
names the LAN IIH once per level (5.3.1 "Level 1 LAN IS to IS Hello PDU", 5.3.2
"Level 2 LAN IS to IS Hello PDU") and the point-to-point IIH once, with no level
in its name (5.3.3 "Point-to-Point IS to IS Hello PDU"). The sender signs with the **negotiated
adjacency level's** hello chain, and on a level-1-and-2 circuit the two chains
can differ.

Verify therefore tries keys from **both** per-interface hello chains for a
point-to-point hello. The per-key HMAC still rejects a forged or wrong-secret
PDU. Authentication is required when **either** chain is set, because the receiver
cannot tell that an unsigned hello was meant for the level without one. The sender
follows the same rule: when the negotiated level has no chain, it signs with the
chain of the other level (`p2pSendChain`). Without that, two routers with the same
configuration would refuse each other.

## Trap: the secret leaf is a sensitive leaf, not a pattern validator

The encoded secret uses the shared `ze:sensitive` machinery, the same as PPPoE
and WireGuard, rather than a bespoke pattern validator. The key store accepts
either an encoded value or a raw plaintext value, because an operator can type
one before commit encodes it.

## Coverage boundary

The functional test validates the key-chain **schema** through the real YANG: a
bad algorithm enum and a send window that ends before it starts are rejected, and
valid chains with an encoded secret and
per-level or per-interface references are accepted. The unit tests prove that every route
refuses the same mistakes with the same text. Live sign, verify, wrong-key
and rotation need raw Layer-2 and are covered by the engine unit tests and the
interop scenario.

## Owned metric

`ze_isis_auth_failures_total{level,interface,network_instance}`.

## The logged error event

RFC 5310 section 3.5 says an error event SHOULD be logged when the received
authentication data does not match. The verify hook counts every failure in the
metric above and logs a Warn line, `isis: auth verification failed, PDU
discarded`, naming the interface, the level, the neighbor SNPA (the frame's
source MAC), the PDU type and the reason. Warn is visible at the default log
level. The line is rate-limited to one for each interface and level every
10 seconds, so a neighbor sending forged PDUs at line rate cannot flood the log.
The next line carries `suppressed`, the number of failures not logged since the
previous one.

Two more Warn lines report a chain with no usable key, and both carry the code
`doctor-isis-key-chain-no-usable-key`, the name of the chain and the reason. `isis:
PDU discarded, its key chain has no usable key` is the receive side and shares the
limit above. `isis: PDU not sent, its key chain cannot sign it` is the send side and
has its own limit of the same size. The start logs one line with the same code for each
gap between two send windows. No line carries a secret.

<!-- source: internal/plugins/isis/config_tx.go -- configParser.parse -->
<!-- source: internal/plugins/isis/auth_wiring.go -- verifyFrame, warnNoAcceptKey, warnNotSent -->
<!-- source: internal/plugins/isis/auth_warn.go -- authWarnLimiter, authFailWarnInterval -->
