# OSPFv2 authentication

Per-interface authentication for AuType 0 (Null), AuType 1 (Simple password),
AuType 2 (Keyed-MD5 and the RFC 5709 HMAC-SHA family) and AuType 3 (the RFC 7474
extended 64-bit cryptographic sequence).

## Decisions

- **The codec already did the framing, so this layer is cryptography only.** The
  packet checksum excludes the 8-byte auth field, and `Packet.WriteTo` zeroes
  the checksum and sets Packet Length to header plus body for AuType 2 and 3. No
  wire struct changed.
  <!-- source: internal/plugins/ospf/packet/auth_verify.go -- Sign, Verify -->
- **Sign at one transport chokepoint, not per encoder.** A transport signer hook
  authenticates every outgoing packet of all five types in one place. The
  interface, neighbor and LSDB encoders emit AuType 0, and the signer rewrites
  the AuType byte, fixes the checksum, sets the auth field and appends the
  digest.
  <!-- source: internal/plugins/ospf/auth_wiring.go -- signPacket -->
- **Verify at one receive chokepoint.** The dispatcher runs the verify hook after
  the checksum and area checks and before any ISM, NSM or LSDB handler, so a
  failed packet is dropped before protocol processing.
  <!-- source: internal/plugins/ospf/dispatcher.go -- dispatcher -->
- **The packet AuType must match the interface's AuType (RFC 2328 Section 8.2).**
  An interface with no authentication configured runs Null authentication, so a
  packet with AuType 1, 2 or 3 is dropped there. An interface with a key chain
  drops a packet whose AuType no key of the chain has. Both drops count under
  reason `autype-mismatch`. A chain may hold a simple key beside cryptographic
  ones, which is how an interface moves from a password to a digest. The packet
  is then held against the keys of the AuType it carries, whose accept-lifetimes
  say until when, and the key that signs sets the AuType sent. While a digest
  signs, a password counts only when its accept-lifetime has an end, and only
  until then. This departs from RFC 2328 Section 8.2, which wants the packet
  AuType to match the one configured. The password crossed the link in clear, so
  until that end a person who captured it can send packets Ze accepts, form an
  adjacency and inject routes. `ze doctor` reports it as
  `doctor-ospf-auth-password-accepted`. FRR has one AuType for each interface.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- resolvedKey.answers, authStore.verify -->
  <!-- source: internal/plugins/ospf/doctor.go -- passwordBesideDigestWarningWithPath -->
  <!-- test: internal/plugins/ospf/auth_send_window_test.go TestPasswordToDigestRollover -->
- **Mode none is the operator's choice, and a contradiction is refused.** Mode
  none opts the interface out of the key chain of its area, because RFC 2328
  Appendix D makes the authentication type an interface setting. Mode none
  beside a key chain of the interface itself is refused at commit: one of the
  two lines is a mistake, and Ze cannot tell which.
  <!-- source: internal/plugins/ospf/config_auth.go -- authSources.resolve, refuseNoneWithChain -->
- **A key signs nothing before its send-lifetime starts.** RFC 7474 Section 4
  requires the window to include the current time, and RFC 5709 Section 3.2
  excuses only a last key that has expired. An interface whose keys all start
  later is held like one that waits for its boot count. The one-second
  maintenance ticker of the engine starts it, not a timer, so a clock that NTP
  sets after the boot is followed. A reload that gives a running interface such
  a chain stops it the same way, and so does a clock that steps back before the
  start, with one log line for each step. An interface released late sends its
  Grace-LSA before its first Hello (RFC 3623 Section 5). None is stored while the
  interface waits, because the LSDB would refuse the second one inside
  MinLSInterval. A router that boots with a wrong clock and learns the time
  through OSPF can wait for ever, so one key needs no start, or NTP must be
  reachable without OSPF. `ze doctor` reports
  `doctor-ospf-auth-key-not-started` with the time. FRR does not sign with such
  a key either, but it still sends the packets, with Key ID 0 and no digest, and
  a peer drops them.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- selectSendKey, nextSendStart, authStore.lacksSendKey -->
  <!-- source: internal/plugins/ospf/instance.go -- startInterfacesWithOpenKey, holdInterfacesWithNoOpenKey -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- announceLateInterfaces, grOriginateGraceLSAsOn -->
  <!-- source: internal/plugins/ospf/doctor.go -- authWaitDiagnostics -->
  <!-- test: internal/plugins/ospf/auth_send_window_test.go TestInterfaceStartsWhenTheSendLifetimeDoes -->
  <!-- test: internal/plugins/ospf/rfc7474_send_lifetime_test.go TestClockStepBackIsLoggedOnce -->
- **An interface that asks for authentication and gets no key does not run.**
  `authSources.resolve` gives one of three answers: keys, no authentication
  configured, or a refusal. The refusal covers a chain with no key, a chain that
  does not exist, a mode that asks for authentication when no chain is named, and
  an interface chain in inherit mode when the area names none. It also covers
  mode `md5` or `hmac-sha` with a chain in which a simple password signs at some
  time, because the mode promises that no password leaves in clear. The key store
  signs nothing for an interface with a refusal and accepts nothing (reason
  `no-usable-key`). A virtual link has no authentication leaf and uses its
  transit interface, so it is down too. RFC 5709 Section 3.2 calls an
  unauthenticated fallback unacceptable.
  <!-- source: internal/plugins/ospf/config_auth.go -- authSources.resolve, signingPassword, validateAuth -->
  <!-- source: internal/plugins/ospf/auth_keystore.go -- holdsInterface, authStore.signKey -->
  <!-- source: internal/plugins/ospf/doctor.go -- authDiagnosticsWithPath -->
  <!-- test: internal/plugins/ospf/config_auth_test.go TestInterfaceWithNoUsableKeySignsAndAcceptsNothing -->
- **Every way in refuses the same authentication faults with the same text.** A
  commit, a reload, a reload that adds the `ospf` block, `ze config validate` and
  a start all reach `validateConfig`. So Ze never runs an invalid authentication
  configuration, and a start with one is refused. `validateConfig` does not read
  the clock, so a valid configuration starts at any time: an interface whose keys
  all start later waits.
  <!-- source: internal/plugins/ospf/config.go -- validateConfig -->
  <!-- test: internal/plugins/ospf/auth_rules_test.go TestEveryWayInRefusesTheSameFaults -->
  <!-- test: internal/plugins/ospf/auth_rules_test.go TestValidConfigStartsWithAWrongClock -->
- **A key Ze could never use as written is refused in a chain that an interface
  uses.** That is a lifetime that ends at or before its start, or a key with no
  secret. In a chain that nothing uses, each of these is a
  `doctor-ospf-auth-key-chain` warning. A simple password over 8 octets, which its
  field would cut (RFC 2328 Appendix D), is refused in every chain. An md5 secret
  over 16 octets is a warning: Ze uses its first 16. HMAC-SHA hashes a long
  secret, so it has no limit. A gap between two send-lifetimes is refused in every
  chain whose keys are complete, also when the gap is over. The check compares
  each start with the latest stop before it, so a short key inside a longer one is
  no gap.
  <!-- source: internal/plugins/ospf/config_auth.go -- validateAuth, chainFaultWithPath, refusedInEveryChain, refuseRolloverGap -->
- **A reload to a digest does not wait for the boot count.** An engine that signed
  nothing with a digest asks for the count when the reload brings a cryptographic
  chain. The reload answers at once. An interface whose own authentication leaves
  changed starts again, and it is held until the count is saved. When only the
  keys of its chain changed, the interface keeps running: a simple key that may
  sign still signs, and a packet that needs a digest is not sent before the count
  is saved. If that takes longer than the dead interval, the neighbors drop the
  adjacency. No packet leaves unsigned in either case.
  <!-- source: internal/plugins/ospf/state.go -- initializeState -->
  <!-- source: internal/plugins/ospf/instance.go -- reconcile, interfaceParamsEqual -->
  <!-- source: internal/plugins/ospf/auth_keystore.go -- awaitsBootCount, authStore.signKey -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestReloadThatAddsAKeyChainDoesNotWaitForTheBootCount -->
- **Go `hmac.New(H, Ko)` matches RFC 5709.** Section 3.3 derives Ko to L octets
  and computes `H(Ko XOR Ipad || msg)` with Ipad of block size B. Ko is shorter
  than B for every SHA in use, so the XOR zero-pads Ko to B, which is what
  standard HMAC does. Keyed-MD5 (RFC 2328) is NOT HMAC: it is
  `MD5(packet || key16)`.
- **A per-chain `extended-sequence` boolean selects AuType 3.** AuType 2 and 3
  share the HMAC-SHA algorithms and differ in the wire AuType, the 64-bit
  sequence trailer and the Section 6 protocol-id key suffix `0x0001`.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- authStore -->

## Traps

- **AuType 3 binds the IP source address into Apad (RFC 7474 Section 5).** The
  first 4 octets of Apad are the IP source address: the interface address on
  send, the packet source on receive. Without it there is no anti-spoof
  protection AND a conformant peer forms zero AuType-3 adjacencies. A
  self-round-trip test cannot catch this, because both sides share the same wrong
  Apad. Sign with one source and verify with another.
  The engine signer captures its source through the iface backend when the
  key chain is configured. Signer tests MUST install the isolated address
  backend before configuring the chain and verify against the fixture's
  explicit source, not zero or a value copied from the signer's cached state.
  A fake transport alone still reads the host's `eth0` on Linux and Colima.
  The per-packet sequence test verifies with `192.0.2.1` and rejects zero and a
  different source; the independent HMAC tests retain their separate digest
  construction.
  <!-- source: internal/plugins/ospf/rfc7474_apad_source_test.go -- installOSPFAddressBackend, rfc7474ExpectedDigest -->
  <!-- source: internal/plugins/ospf/rfc7474_replay_test.go -- rfc7474SentSequence, TestRFC7474EverySentPacketIncrementsSequence -->
- **The accept-lifetime gate runs BEFORE the digest and before the replay
  bookkeeping.** RFC 7474 Section 4 requires the accept window to include the
  current time for a key used on reception, so a key outside its window is
  skipped and can neither accept the packet nor record its sequence number. A
  gate placed after the digest comparison would let an out-of-window key advance
  the high-water mark, and the packet the operator meant to refuse would then
  block the legitimate one behind it. A key whose window closed while another
  key of the chain is live is retired and refused.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- resolvedKey.acceptsAt, authStore.verify -->
- **The last key never expires in effect.** RFC 5709 Section 3.2 rules out both
  reverting to an unauthenticated condition and disrupting routing when the last
  key of an interface expires. When every send window of the chain has closed, the
  chain's last key (`lastKeyIndex`: the send-lifetime that ends last, then the
  latest start, then the later accept end) keeps signing as if its lifetime were
  infinite, until the operator configures a new chain. The verifier accepts that
  key whenever the signer extends it, also while the accept window of another key
  is open. It also accepts that key when no accept window of the chain is open and
  the one of that key has ended. Signer and verifier choose the same key, so two Ze routers holding the same expired chain keep their adjacency. The
  first time an interface meets the expiry, Ze logs a warning and emits the
  `ospf` / `last-key-expiration` event (interface, key ID, and the direction that
  met it), the "last Authentication Key expiration" notification the RFC asks
  for. A chain whose windows have not opened yet is not expired, so Ze extends
  none of its keys, and it signs and accepts nothing until a window opens.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- lastKeyIndex, selectSendKey, lastKeyExtendedIndex, notifyLastKeyExpiration -->
  <!-- source: internal/plugins/ospf/events.go -- EventLastKeyExpiration -->
- **Replay treats an EQUAL sequence by AuType.** On AuType 3 (extended
  sequence) RFC 7474 Section 2 requires the received sequence to be strictly
  greater than the last accepted, so an equal sequence is a replay. On AuType 2
  RFC 2328 Section D.5.3 discards only a sequence "less than" the recorded one,
  and Section D.3 calls the sequence "non-decreasing", so an equal sequence is
  accepted. RFC 7474 defines its rule for its own AuType and leaves AuType 2
  unchanged.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- replayedSequence -->
- **The replay high-water mark is scoped by AuType.** On AuType 2 it is one
  sequence per neighbor, whatever the packet type or the key: RFC 2328 Section
  D.5.3 compares against "the cryptographic sequence number recorded in the
  sending neighbor's data structure", and Section D.3 gives that structure one
  such field. FRR (`ospf_check_md5_digest`, `nbr->crypt_seqnum`) and BIRD
  (`ospf_pkt_checkauth2`, `n->csn`) keep one per neighbor too. On AuType 3 it is
  one per neighbor AND per OSPF packet type, because RFC 7474 Section 2 compares
  against "the last OSPF packet of that type accepted from the sending OSPF
  neighbor", so a reordered packet of another type is not a false replay. Neither
  RFC scopes it by key ID. Exercise an equal sequence AND a second packet type on
  both AuTypes.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- replaySlotFor -->
- **The boot-count high word comes from the daemon's persistent store, and no
  start waits for it.** The daemon saves the count with several disk syncs
  (`state-increment`), and a slow disk can take longer than the five seconds a
  plugin start may take. A start that waited for it failed, and ze stopped. So
  the write runs on one shared process-wide worker (`bootCounter`, created via
  `newSharedBootCounter` on `ospfRuntime` and shared across all `vrfOSPF`
  engines in the single `ospf` process), outside the plugin start, the routing
  activation and the config apply, and it has no deadline. Sharing one worker
  against the router-global `zefs.KeyOSPFAuthBootCount` ensures the counter
  increments once per router boot rather than once per VRF.
  Only an OSPFv2 engine with an interface that sends packets and signs them with a
  cryptographic key chain asks for a count. OSPFv3, an engine with no key chain,
  one with a simple password, and one whose keyed interfaces are all passive,
  loopback or disabled never do.
  <!-- source: internal/plugins/ospf/boot_count.go -- bootCounter, newSharedBootCounter -->
  <!-- source: internal/plugins/ospf/vrf_runtime.go -- newOSPFRuntimeWithOptions, ospfRuntime.wireV4Engine -->
  <!-- source: internal/plugins/ospf/state.go -- engine.initializeState -->
  <!-- source: internal/core/statestore/statestore.go -- Increment -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestPluginStartsAndReloadsWhileNoBootCountIsSaved -->
- **"No count yet" is a state, never the count zero.** The key store signs
  nothing cryptographic until it holds a saved count (`bootCountState`), since a
  clock-derived or a zero value cannot guarantee the order RFC 7474 Section 2
  requires. An interface that cannot sign yet does not start: a silent interface
  would still run its Wait Timer and elect a Designated Router. It starts when the
  count arrives, or when a reload takes its key chain away. Until then it is in
  state Down, so it receives nothing either (RFC 2328 Section 9.1): a neighbor that
  still lists this router would otherwise start a database exchange on it.
  Interfaces that sign nothing start at once, unless an unplanned graceful restart
  has Grace-LSAs to send first (`ospf-ext-9-graceful-restart.md`). A passive or
  loopback interface signs nothing, whatever its key chain.
  <!-- source: internal/plugins/ospf/auth_keystore.go -- bootCountState, awaitsBootCount, authStore.signKey -->
  <!-- source: internal/plugins/ospf/instance.go -- startInterfaceLocked, startHeldInterfaces -->
  <!-- source: internal/plugins/ospf/virtual_link.go -- receiveTargetLocked -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestSlowBootCountDoesNotDelayTheStart -->
  <!-- test: internal/plugins/ospf/boot_count_hold_test.go TestWaitingSignedInterfaceReceivesNothing -->
- **A start or a reload is refused for what a read can show.** `bootCounter.start`
  reads the saved count first, and a read waits for no writer. Storage that is
  unavailable or unreadable, a corrupt count and a used-up count (uint32) refuse
  the start or the reload. A save that fails shows only in the write (a full disk,
  for example). It cannot refuse a start that does not wait for the write, and the
  wait is what the worker removes. OSPF then holds the packets back, raises
  `doctor-ospf-boot-count-pending`, and tries again after 1 second, doubling to 1
  minute. The same warning comes up when one save takes more than 5 seconds, and
  when the read takes more than 1 second, which refuses nothing. It is cleared when
  the count is saved, and when a reload leaves no interface that waits for it. A
  reload that makes one wait while the count is late raises it again. A try whose
  answer was lost can have saved a count, so the next one skips a number, which keeps
  the order.
  <!-- source: internal/plugins/ospf/boot_count.go -- bootCounter.start, checkSavedBootCount, save, report, reconfigured -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestReloadSettlesThePendingBootCountWarning -->
  <!-- test: internal/plugins/ospf/rfc7474_state_store_gate_test.go TestOSPFStateFailureRefusesStartupAndPrepare -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestFailedBootCountIsReportedAndTriedAgain -->
- **A low-word wrap asks the same worker for another count.** The signer refuses
  the wrapped interface's packets until that count is saved, and it never waits
  for the disk, because it holds the key store's lock, which receive verification
  takes too. Neither counter advances in memory until the count is there; a
  non-increasing value refuses signing. The transport drops the refused packet,
  including routed virtual-link sends, rather than sending the original
  unauthenticated payload.
  <!-- source: internal/plugins/ospf/boot_count.go -- bootCounter.next -->
  <!-- source: internal/plugins/ospf/auth_keystore.go -- authStore.signKey -->
  <!-- source: internal/plugins/ospf/transport/transport.go -- SendPacket, SendPacketRouted -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestWrapDoesNotHoldTheKeyStore -->
- **Storage loss and router replacement require new authentication keys.** RFC
  7474 Section 8 requires the shared authentication keys to change if repair or
  upgrade loses the non-volatile contents, or if the OSPFv2 router is replaced.
  Before the affected router resumes OSPF, its peers must use the replacement
  secrets and stop accepting the old ones. Changing only Key IDs does not change
  the key material, and retaining old keys in an open accept window still permits
  packets authenticated with those secrets.
  The daemon starts an absent boot counter at one, as it does on first use.
  Successful creation of that counter cannot distinguish a new deployment from
  lost storage. Startup refuses reported storage errors; it neither detects every
  storage-loss/replacement event nor rotates shared secrets on the peers.
  <!-- source: internal/core/statestore/statestore.go -- Increment -->
  <!-- source: internal/plugins/ospf/auth_keystore.go -- loadOSPFBootCount, resolvedKey.acceptsAt -->
- **`$9$` decode falls back to plaintext.** A non-`$9$` value is used raw, so a
  hand-written config before commit-time encoding still works.
- **Independent digest construction is needed for interop evidence.** Sign and
  Verify share Ko derivation and Apad construction, so matching errors can pass a
  round trip. SHA tests construct Ko, Ipad, Opad and Apad independently; the
  AuType-3 padding tests also supply the source address and protocol-ID suffix.
  <!-- source: internal/plugins/ospf/packet/auth_verify_test.go -- rfc5709ReferenceDigest, TestRFC5709ReceiveIndependentDigest, TestRFC5709ReceiveRejectsWrongHashConstruction -->
  <!-- source: internal/plugins/ospf/packet/rfc7474_auth_test.go -- TestRFC7474KoZeroPaddedToBlockSize, TestRFC7474KoNonZeroPadRejected -->
