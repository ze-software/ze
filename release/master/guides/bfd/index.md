# BFD: Bidirectional Forwarding Detection

BFD monitors connectivity between two systems so routing protocols can react
to a forwarding failure before their own hold timers expire. Ze runs BFD as
a plugin whose session service is used by BGP, OSPF, and static-route monitors.
<!-- source: internal/component/bfd/api/registry.go -- SetService, GetService -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- startBFDClient, runBFDSubscriber -->
<!-- source: internal/plugins/ospf/bfd_client.go -- bfdNeighborFull, startBFDSession, runBFDSubscriber -->
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked -->

## Check a link between two routers

Start with a standalone session on a lab link. You can check that both
ends exchange BFD packets before you let a routing protocol act on a
failure. Use two directly connected routers with BFD enabled. The example
uses `192.0.2.1` and `192.0.2.2` on the same subnet.
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- enabled, single-hop-session -->

1. Add this block to the configuration on `192.0.2.1` and commit it.
   If a `bfd` block exists, add just the session inside it.

   ```ze
   bfd {
       single-hop-session 192.0.2.2 {
           local 192.0.2.1;
       }
   }
   ```

2. On the other router, configure a single-hop session to `192.0.2.1`
   with `192.0.2.2` as its local address. Commit the change.
3. Run this command twice on the first router, a few seconds apart.

   ```text
   show bfd | limit address 192.0.2.2 | raw
   ```

   Look for `state` equal to `up` and increasing `tx-packets` and
   `rx-packets`. To monitor a BGP peer, follow
   [Enabling BFD on a BGP peer](#enabling-bfd-on-a-bgp-peer).
   To end the lab, remove the two standalone sessions and commit on each router.
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- single-hop-session, local -->
<!-- source: internal/component/bfd/cmd/bfd.go -- handleShowBFD -->
<!-- source: internal/component/bfd/engine/engine.go -- EnsureSession -->

## Troubleshoot a session

| Symptom | What to check |
|---|---|
| `no session for peer` | Run `show bfd` to list the active sessions. Check the peer address, committed configuration and the global `bfd enabled` setting. |
| The session stays down and `rx-packets` stays at zero | Check that each peer targets the other's source address. Allow UDP destination port 3784 in both directions. A single-hop control packet must arrive with TTL 255. |
| The session is administratively down | Check `shutdown` on both ends. Remove `shutdown true` where appropriate and commit. |
| The session repeatedly goes up and down | Inspect `diag` and `transitions` in the detail output. If detection expires, check packet loss and compare the negotiated intervals with the jitter on the link. |
<!-- source: internal/component/bfd/cmd/bfd.go -- handleShowBFD -->
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- shutdown, single-hop-session -->
<!-- source: internal/component/bfd/engine/loop.go -- passesTTLGate -->
<!-- source: internal/component/bfd/session/timers.go -- DetectionInterval, CheckDetection -->

## How routing protocols use BFD

The transport uses GTSM, outbound IP_TTL=255, SO_BINDTODEVICE for single-hop
and multi-VRF sockets, and RFC 5880 §6.8.7 transmit jitter. You can inspect
sessions with `show bfd` and `show bfd | limit address <peer>`, view
profiles with `show bfd profile`, and monitor Prometheus `ze_bfd_*` metrics.
<!-- source: internal/component/bfd/cmd/bfd.go -- handleShowBFD, handleShowProfile -->
<!-- source: internal/component/bfd/metrics.go -- bindMetricsRegistry -->
<!-- source: internal/component/bfd/transport/udp_linux.go -- applySocketOptions -->
<!-- source: internal/component/bfd/engine/loop.go -- passesTTLGate, tick -->

Adding `bfd { ... }` inside a
`bgp peer connection` block opens a per-peer BFD session on
Established and tears the BGP session down with RFC 9384 Cease
subcode 10 ("BFD Down") when BFD reports the forwarding path lost.
With `strict true`, Ze starts BFD before the BGP state machine. When both
peers negotiate capability 74, BGP waits for BFD as described in
[Strict mode](#strict-mode). A peer that lacks the capability can still
establish BGP.
<!-- source: internal/component/bfd/bfd.go — runtimeState, loopFor, newUDPTransport, pluginService -->
<!-- source: internal/component/bfd/api/registry.go — SetService, GetService -->
<!-- source: internal/component/bfd/engine/loop.go — passesTTLGate, tick jitter -->
<!-- source: internal/component/bfd/transport/udp.go — ListenConfig.Control, ReadMsgUDPAddrPort -->
<!-- source: internal/component/bfd/transport/udp_linux.go — IP_RECVTTL, IP_TTL, SO_BINDTODEVICE -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go — startBFDClient, stopBFDClient, runBFDSubscriber -->

## When to use it

| Scenario | BFD value |
|----------|----------|
| eBGP transit session | Sub-second failure detection without waiting for BGP hold time (default 90 s) |
| iBGP over a loopback | Multi-hop BFD can accelerate route reconvergence if the IGP alone is too slow |
| Static route to a gateway | Withdraw the route when the gateway stops forwarding, even if the physical link is up |
| OSPF adjacency | Detect a forwarding failure before the OSPF dead timer expires |

If an IGP already monitors the same path, check [Session sharing](#session-sharing)
before choosing timers and authentication for another client.
<!-- source: internal/component/bfd/engine/engine.go -- EnsureSession, joinSessionLocked -->

## Basic configuration

### Profiles

Profiles are named bundles of timer and feature parameters. Sessions
reference a profile by name and inherit every leaf from it. Profiles are
optional. A standalone session without a profile uses the engine defaults.
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- single-hop-session, profile -->

```ze
bfd {
    profile fast-link {
        desired-min-tx      50000;    # 50 ms
        required-min-rx     50000;    # 50 ms
        detect-multiplier   3;        # 150 ms detection time
    }

    profile lan-default {
        desired-min-tx      300000;   # 300 ms
        required-min-rx     300000;
        detect-multiplier   3;
    }

    profile ibgp-loopback {
        desired-min-tx      300000;
        required-min-rx     300000;
        detect-multiplier   5;
    }
}
```

Enter profile intervals in **microseconds**. For example, enter `50000`
for 50 ms. Omitting either Control interval selects 300 ms. An explicit
zero selects one second for that interval.
<!-- source: internal/component/bfd/config.go -- parseProfile, profileConfig.applyTo -->
<!-- source: internal/component/bfd/session/session.go -- RequestTimers, SlowStartIntervalUs -->

| Leaf | Range | Default | Meaning |
|------|-------|---------|---------|
| `desired-min-tx` | 0 – 4 294 967 295 | 300 000 | Target interval between outgoing Control packets. RFC 5880 §6.8.3 sets a one-second minimum until the session reaches Up. |
| `required-min-rx` | 0 – 4 294 967 295 | 300 000 | Minimum interval Ze asks the peer to leave between Control packets. |
| `detect-multiplier` | 1 – 255 | 3 | Number of consecutive missed packets that trigger a Down transition. |
| `passive` | boolean | false | Active sessions transmit from creation. Passive waits for the peer's first packet. See RFC 5883 §4.3 for the unidirectional-link use case. A single-hop session that uses a passive profile is refused: a configured session at load, and a BGP peer, OSPF interface, or static next-hop that names the profile at commit. RFC 5881 §3 requires both ends of a single-hop session to be Active. |
| `auth { type key-id secret \| secret-hex }` | see below | none | RFC 5880 §6.7 cryptographic authentication (Stage 5). |
| `echo { desired-min-echo-tx }` | 1 – 4 294 967 295 | 50 000 when enabled | Target interval between Echo packets. The `echo` block enables Echo mode on single-hop sessions (RFC 5880 §6.4). |

### Echo mode

Profiles may carry an `echo { desired-min-echo-tx N }` block
that opts sessions into RFC 5880 §6.4 Echo mode. The block is
valid only on single-hop sessions -- RFC 5883 §3 prohibits
multi-hop echo. A configured multi-hop session that uses an echo
profile is refused at load, and a multi-hop BGP peer that names one
is refused at commit, each with a descriptive error.
<!-- source: internal/component/bfd/config.go — parseEchoConfig + profileConfig.permitsMode -->
<!-- source: internal/component/bfd/packet/echo.go — ZEEC 16-byte envelope -->
<!-- source: internal/component/bfd/session/timers.go — EchoEnabled, EchoInterval -->

```ze
bfd {
    profile fast-echo {
        desired-min-tx   100000;
        required-min-rx  100000;
        echo {
            desired-min-echo-tx 50000;   # 50 ms
        }
    }

    single-hop-session 203.0.113.9 {
        profile fast-echo;
    }
}
```

When a session inherits this profile, every outgoing Control
packet sets `RequiredMinEchoRxInterval` to the configured rate.
Peers that see a non-zero advertisement learn that the local end
is willing to reflect echo packets.

**Current coverage:** echo mode is fully implemented including the
YANG surface, wire advertisement, per-session TX scheduler, RX
demux with RTT measurement, echo detection timer, and async
slow-down (RFC 5880 §6.8.9). The `ze_bfd_echo_tx_packets_total`
and `ze_bfd_echo_rx_packets_total` Prometheus metrics are live.

### Authentication

A profile can carry an `auth { ... }` block that enables RFC 5880 §6.7
authentication for every session that inherits the profile. Ze supports
the five types RFC 5880 defines: `simple-password`, `keyed-md5`,
`meticulous-keyed-md5`, `keyed-sha1`, and `meticulous-keyed-sha1`. There
is no default, so authentication runs only on the type you name.

`simple-password` (RFC 5880 §6.7.2) puts the password in clear in every
Control packet, and the authentication section is the same in each one.
It detects a misconfigured neighbor. It does not stop a listener on the
path, who reads the password from one packet, and it carries no Sequence
Number, so a captured packet can be replayed. Use a keyed type wherever
the path is not already trusted. The password must be 1 to 16 bytes: the
Auth Len field holds the password length plus three, so a longer password
has no wire encoding and the parser refuses it.

A keyed secret is at most 16 bytes for `keyed-md5` and
`meticulous-keyed-md5` (RFC 5880 §6.7.3) and at most 20 bytes for
`keyed-sha1` and `meticulous-keyed-sha1` (§6.7.4), the size of the slot the
key is padded into. The parser refuses a longer secret rather than
truncating it. A received Sequence Number must lie within 3 × Detect Mult
ahead of the last one accepted, and strictly ahead of it for the meticulous
types; a packet outside that window is discarded as a replay. The first
packet of a session sets that floor from its Sequence Number before its
digest is checked, in the order RFC 5880 §6.7.3 gives, so a first packet that
fails authentication is discarded and has still set the floor.

Ze forgets the floor when it has accepted no packet of the peer for twice the
Detection Time (RFC 5880 §6.8.1). Three things follow:

- A peer that restarts its Sequence Numbers, or counts on while its path is cut,
  comes back by itself after that silence. You do not have to restart Ze.
- Once the peer is silent, somebody who recorded its packets can bring the
  session up by sending them again. The window protects a peer that is heard.
- Forged packets can delay the return. They do not keep the floor alive, but
  after the silence each one sets a new floor, which Ze forgets at its next tick,
  5 ms later. Until then a packet of the real peer outside that window is
  discarded, so a steady flood of forged packets can hold the session down for as
  long as it lasts.

<!-- source: internal/component/bfd/session/timers.go — Machine.ForgetSilentPeer -->
<!-- source: internal/component/bfd/engine/loop.go — Loop.tick calls ForgetSilentPeer -->
<!-- source: internal/component/bfd/auth/signer.go — Signer/Verifier + Settings -->
<!-- source: internal/component/bfd/auth/sha1.go — digestSigner/digestVerifier -->
<!-- source: internal/component/bfd/auth/simple.go — simpleSigner/simpleVerifier -->
<!-- source: internal/component/bfd/config.go — parseAuthConfig bounds the simple-password and keyed secrets -->
<!-- source: internal/component/bfd/auth/meticulous.go — SeqState.Check replay window -->
<!-- source: internal/component/bfd/auth/sha1.go — digestVerifier.Verify seeds bfd.RcvAuthSeq before the digest step -->
<!-- source: internal/component/bfd/config.go — profileConfig.permitsMode refuses a passive single-hop session -->

```ze
bfd {
    persist-dir "/var/lib/ze/bfd";

    profile authenticated-fast {
        desired-min-tx      50000;
        required-min-rx     50000;
        detect-multiplier   3;
        auth {
            type                meticulous-keyed-sha1;
            key-id              7;
            secret              "BFD-SHARED-SECRET-V1";
        }
    }
}
```

The secret takes one of two forms, and a profile names exactly one. `secret`
is an ASCII string whose bytes are the key. `secret-hex` is any binary string
written in hexadecimal, two digits for each byte with no `0x` prefix, so a key
holding a zero byte or a byte above 0x7F can be configured (RFC 5880 §6.7.2,
§6.7.3 and §6.7.4). The limits above apply to the decoded bytes, so a 20-byte
`keyed-sha1` key is 40 hex digits. `ze config validate` refuses an odd digit
count, a character that is not a hex digit, and a profile that names both forms
or neither. Both forms are redacted from `ze config show` output.
<!-- source: internal/component/bfd/config.go — parseAuthSecret decodes secret or secret-hex -->
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang — choice secret-form -->

```ze
bfd {
    profile authenticated-hex {
        desired-min-tx      50000;
        required-min-rx     50000;
        detect-multiplier   3;
        auth {
            type                keyed-sha1;
            key-id              7;
            secret-hex          "00ff4142434445464748494a4b4c4d4e4f5051ff";
        }
    }
}
```

The meticulous variants enforce strict monotonic sequence numbers;
non-meticulous variants allow a receiver to accept equal sequence
numbers across retransmits. A non-empty `persist-dir` leaf (top-level on
`bfd { }`) enables persistence of the last TX sequence under
`meta/bfd/auth/<session>` in the daemon's selected `database/` tree. The leaf's
path is retained as an opt-in setting; it does not select a second directory.
A Meticulous session resumes above its saved sequence floor after a process
restart. Without persistence, it must re-synchronise with the peer's replay
window. Explicit-file startup selects the store beside that file without a
`ze.config.dir` pin.

Authentication failures increment `ze_bfd_auth_failures_total{mode}` on
every dropped packet. The first failure of a session, and the first after
each minute, is also logged at Warn under the doctor code
`doctor-bfd-auth-failed`, naming the peer, the check that failed and the
profile to fix, and raised in `show warnings` (source `bfd`). The warning
clears when a packet verifies again, when the session's authentication
changes, when the session is removed, or when no packet has failed for two
minutes: a peer that fails and then falls silent sends no packet that could
verify, and its warning would otherwise stay for as long as the session is
configured. A packet that verifies does not restart the minute, so bad
packets mixed with the peer's good ones give one warning a minute. The secret
is never logged.
<!-- source: internal/component/bfd/engine/problems.go -- warnAuthFailedLocked, clearAuthWarning, expireQuietWarnings -->
<!-- test: internal/component/bfd/engine/failure_report_test.go TestAuthFailureIsCountedWarnedOnceAndClearedOnRecovery -->
<!-- test: internal/component/bfd/engine/failure_report_test.go TestInterleavedAuthFailuresWarnAndRaiseOncePerWindow -->
<!-- test: internal/component/bfd/engine/failure_report_test.go TestAuthWarningIsWithdrawnOnceTheFailuresStop -->

When the state store refuses to save the sequence number, the first refusal
of each run is logged at Warn under `doctor-bfd-auth-seq-unsaved` and raised
in `show errors`, and so is a session whose authentication closes with its
last write refused: after a restart such a session starts from an older
number, and a meticulous peer drops its packets until the number passes the
one it last accepted. `ze doctor` reports why the store cannot be written.
<!-- source: internal/component/bfd/auth/persist.go -- flushIfChanged, Close -->
<!-- source: internal/component/bfd/engine/problems.go -- closeAuth, reportSeqUnsaved -->
<!-- test: internal/component/bfd/auth/persist_test.go TestSeqPersistWriteFailure -->
<!-- test: internal/component/bfd/engine/failure_report_test.go TestSeqUnsavedIsReportedWhenASessionIsRemovedAndWhenTheLoopStops -->

### Enabling BFD on a BGP peer

Adding a `bfd { ... }` container inside a BGP peer's
`connection { ... }` block opts that peer into BFD. On session
Established, the reactor calls the BFD plugin's `api.Service.EnsureSession`
with the peer's local / remote address and the configured mode; on
session teardown the handle is released. When BFD reports the
forwarding path Down, the reactor tears the BGP session with RFC 9384
Cease NOTIFICATION (subcode 10, "BFD Down") without waiting for the
hold timer.

A reload or a commit that adds, removes, disables or edits the opt-in of a
peer without `strict true` keeps the BGP session: an Established peer opens
its BFD session at once, a removed or disabled opt-in releases it, and an
edited one (another profile or mode) releases it and opens one under the new
request. The same holds for a dynamic group's template, on every running
dynamic peer of the group. A change with `strict true` before or after
restarts the BGP session, because strict mode is announced in the OPEN
(`docs/guide/config-reload.md`).

<!-- source: internal/component/bgp/reactor/peer_bfd.go -- Peer.applyBFDOptInChange -->

A released session does not leave `show bfd` at once when it has
heard from its peer. It stays there in `admin-down` for three of its
Detection Times, because RFC 5880 Section 6.8.1 says its state "MUST be
preserved for at least one Detection Time" and Section 6.8.16 asks for
AdminDown Control packets for at least as long. A client that asks for
the same session inside that window revives it, discriminator included.

<!-- source: internal/component/bfd/engine/engine.go -- ReleaseSession, retireReleasedLocked, reviveReleasedLocked -->
<!-- source: internal/component/bfd/session/fsm.go -- AdminDown, adminDownTransmitDetectionTimes -->

With `strict true`, the peer opens its BFD session before the BGP FSM starts
and keeps it across every retry, releasing it only when the peer itself stops
(draft-ietf-idr-bgp-bfd-strict-mode Section 7). "BFD strict mode" below
carries the whole difference.

BFD AdminDown does NOT tear the BGP session down, in either mode, whether BFD
was switched off here or on the neighbor. RFC 5882 Section 4.2 says a client
"SHOULD NOT take any control protocol action" on that transition, because
Section 3.2 makes AdminDown say nothing about the data path. AdminDown on either
side does not hold a new BGP session back either: Section 4.1 says the
establishment of the adjacency "MUST be allowed". Ze knows of the neighbor's
AdminDown once it has heard it in a BFD packet. A neighbor that sends no BFD
packet at all looks like a failed path, and a strict peer keeps waiting.

Switching BFD on again does not close an Established BGP session. Ze closes it
only when the BFD session was Up and goes Down, not when a BFD session that is
still coming up fails to do so. OSPF treats a full neighbor the same way.
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- bfdClientState, bfdSessionState, runBFDSubscriber -->

Authenticate the BFD session of an EBGP peer. RFC 5882 Section 10.2 says
"BFD authentication SHOULD be used and is strongly encouraged" for a BFD
session that advises an EBGP session. The peer's `bfd` container carries no
key of its own: name a `profile` whose `auth` block configures the
authentication (see "Authentication" above), and the BFD plugin applies it to
the peer's session. The neighbor must be configured with the same type, key ID
and secret. A neighbor with a different secret, or one that sends no
authentication, never brings the session Up, so a strict-mode peer stays out
of Established. A peer that names no profile, or a profile with no `auth`
block, runs its BFD session unauthenticated, which the SHOULD permits. When an
EBGP peer enables BFD and names a profile with no `auth` block, the commit is
accepted and Ze logs one warning naming the peer and the profile. Its `fix`
field gives the `auth { type ...; key-id ...; secret ...; }` block to add under
that `bfd profile`, or the alternative of naming an authenticated profile in
the peer's `connection { bfd { profile <name>; } }`. When an EBGP peer enables
BFD and names no profile, the commit is accepted and Ze logs one warning naming
the peer, with no profile. Its `fix` field gives the profile with an `auth`
block to define and the `connection { bfd { profile <name>; } }` line that
names it. An IBGP peer, a profile with an
`auth` block, and a static next-hop's `bfd` block draw no warning, because
the recommendation covers the BFD session of an EBGP peer only.
The saved-configuration check in `ze doctor` shows the profile edits together.
Enter the type, key ID and hexadecimal key agreed with the neighbor in one candidate.
Changing a shared profile changes every session that uses it. A peer with no
profile also needs `set bgp peer <name> connection bfd profile <profile>`. If
an existing profile matches the neighbor's credentials and session mode, that
single command attaches it.
<!-- source: internal/component/bgp/reactor/doctor_config_findings.go -- BFDEBGPNoAuthFinding, bfdProfileAuthFix -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go — verifyPeerBFDProfiles warns for an EBGP peer's unauthenticated or absent profile -->
<!-- source: internal/component/bfd/config.go — checkClientProfile answers whether the resolved profile authenticates -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go — startBFDClient, runBFDSubscriber -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go — bfdRequestFor carries the profile name, never a key -->
<!-- source: internal/component/bfd/config.go — resolveProfile, profileConfig.applyTo copies the profile's auth into the request -->
<!-- source: internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang — grouping bgp-bfd-config, peer connection bfd container -->

```ze
bfd {
    profile fast-link {
        desired-min-tx 50000
        required-min-rx 50000
        detect-multiplier 3
    }
}
bgp {
    peer peer1 {
        connection {
            local {
                ip 192.0.2.1
            }
            remote {
                ip 192.0.2.2
            }
            bfd {
                enabled true
                mode single-hop
                profile fast-link
            }
        }
        session {
            asn {
                local 65001
                remote 65002
            }
            router-id 192.0.2.1
            family {
                ipv4/unicast { prefix { maximum 1000 } }
            }
        }
        filter {
            import { final accept }
            export { final deny }
        }
    }
}
```

`peer1` is an external peer. RFC 8212 rejects every route in a direction that
has no explicit policy, so the `filter` block states both. This example accepts
the peer's routes and announces nothing. To announce your own prefixes, name
them in an [export policy](../bgp-policy/index.md).
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

All three protocol clients — BGP (`connection { bfd { ... } }`), OSPF
(`interface <name> { bfd { ... } }`), and static routes
(`next { hop <addr> { bfd { ... } } }`) — use the same `bfd` presence
container with `enabled` (default `true`) and optional `profile`
(`ze:reference "bfd-profile"`). Its mere presence opts the client into BFD
using the engine defaults, and `enabled false` suspends the opt-in without
removing the config (useful during maintenance). BGP adds peer-specific
leaves (`mode`, `min-ttl`, `interface`, `strict`, `hold-down`, `hold-time`)
inside the same block.
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- grouping bfd-client-leaves -->
<!-- source: internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang -- grouping bgp-bfd-config -->
<!-- source: internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang -- grouping ospf-bfd-config -->
<!-- source: internal/component/bfd/client/static/yang/ze-bfd-static-conf.yang -- grouping static-bfd-config -->

The profile name references a profile defined under the
top-level `bfd { profile ... }` block; the BFD plugin resolves it when
it receives `EnsureSession`, so the session runs at the profile's timers,
role and authentication. The running daemon checks the name against the
`bfd` block at startup, at a commit and at a SIGHUP reload alike: a
profile that is not defined, a passive profile on a single-hop client,
and an echo profile on a multi-hop BGP peer are each refused there, naming
the client. An edit that touches only the `bfd` block is checked too, so
deleting a profile a client still names is refused. At startup the check
stops the daemon, so a file whose client names an undefined profile never
boots. `ze config validate` refuses a BGP peer, OSPF interface, or static
next-hop profile that is not defined, naming the profiles that exist,
because all three `profile` leaves name the `bfd-profile` reference source;
the editor completes the same names. It does not run the passive and echo
checks for a BGP peer: only the daemon refuses those. An OSPF interface's
or static next-hop's passive profile is checked by both.

A client that opts into BFD needs BFD running. A config in which a BGP
peer's `connection bfd`, an OSPF interface's `bfd`, or a static next-hop's
`bfd` block is enabled while the config has no top-level `bfd` block or sets
`bfd { enabled false; }` is refused at commit, at reload, and at startup, so
the daemon does not boot with it. The refusal names every client still opting
in:

```
bfd: bfd { enabled false } is set, so no client may opt into BFD; remove the bfd opt-in of peer 192.0.2.1 first
```

In a custom build compiled without the BFD component, neither the top-level
`bfd` block nor any client `bfd` container exists in the schema, so the
parser refuses them directly and reports that BFD is not compiled into that
binary. Standard builds include BFD by default.
<!-- source: internal/component/config/compiled_out_root.go -- KeywordHint -->
<!-- source: internal/component/plugin/registry/gated_plugins.go -- GatedAddedNodeRequirements -->

BFD therefore cannot be removed or disabled from under a protected
client. Remove the opt-ins first, in the same commit or an earlier one:
a strict-mode peer then restarts, and a peer outside strict mode stays
up. If a session is still refused at start for another reason, the
peer logs the refusal and runs without BFD unless it is in strict mode,
where it stays down.
<!-- source: internal/component/bgp/reactor/peer_bfd.go — verifyPeerBFDProfiles, checkPeerBFDOptIns -->
<!-- source: internal/component/bfd/api/opt_in_check.go — CheckOptIns -->
<!-- source: internal/component/bfd/config.go — checkClientsEnabled -->
<!-- source: internal/component/bfd/api/profile_check.go — CheckProfile refuses when no BFD registered a checker -->
<!-- source: internal/component/config/plugin_verify.go — VerifyPluginConfigMapTransition runs only a registration's InProcessConfigVerifier, which BGP does not set -->
<!-- source: internal/component/plugin/server/reload_compensation.go — reloadConfigSections -->
<!-- source: internal/component/bfd/api/registry.go — SetService / GetService -->

### Multi-hop

For iBGP between loopbacks or any peering that crosses more than one IP
hop:

```ze
bfd {
    profile ibgp-loopback {
        desired-min-tx 300000
        required-min-rx 300000
        detect-multiplier 5
    }
}
bgp {
    peer loop4 {
        connection {
            local {
                ip 10.255.255.1
            }
            remote {
                ip 10.255.255.4
            }
            bfd {
                enabled true
                mode multi-hop
                min-ttl 250
                profile ibgp-loopback
            }
        }
        session {
            asn {
                local 65000
                remote 65000
            }
            router-id 10.255.255.1
            family {
                ipv4/unicast { prefix { maximum 1000 } }
            }
        }
    }
}
```

`mode multi-hop` tells the plugin to use UDP port 4784 and skip GTSM.
`min-ttl` is a weaker replacement for GTSM. Packets arriving with a
TTL below the configured value are discarded. Choose `min-ttl` to be
`256 - max-hops`; for example, `min-ttl 250` allows a peer up to 6 hops
away, with 5 routers between the two ends. `min-ttl` must be non-zero for multi-hop; the
parser rejects zero at config-validate time.

### Strict mode

Plain BFD is a failure detector. It opens after the BGP session is up, so a
peer whose control plane answers while its forwarding path is broken still
establishes BGP and blackholes traffic until something else notices.

Strict mode closes that window. It is
`draft-ietf-idr-bgp-bfd-strict-mode`, and it holds the BGP session out of
Established until the BFD session to that neighbour is Up.

```ze
bfd {
    profile fast-link {
        desired-min-tx 50000
        required-min-rx 50000
        detect-multiplier 3
    }
}
bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    peer peer1 {
        connection {
            local  { ip 192.0.2.1 }
            remote { ip 192.0.2.2 }
            bfd {
                enabled   true
                mode      single-hop
                profile   fast-link
                strict    true
                hold-time 30
            }
        }
        session {
            asn { remote 65001 }
            family { ipv4/unicast { prefix { maximum 1000 } } }
        }
        filter {
            import { final accept }
            export { final deny }
        }
    }
}
```

`strict true` does three things.

| What | Detail |
|------|--------|
| Advertises capability 74 | The BFD Strict-Mode Capability, code 74, length 0, in every OPEN. Draft Section 6 makes this a MUST for a speaker with strict mode enabled |
| Opens the BFD session early | Before the BGP FSM starts, and keeps it open while BGP is down. Draft Section 7 asks for both, so the BFD handshake is not serialized behind the BGP one |
| Withholds KEEPALIVE while BFD is pending | When both OPENs negotiate strict mode, BFD is not Up and neither side is AdminDown, Ze waits in OpenSent, or in Connect/Active if the OPEN arrived during DelayOpen. `show bgp peer` carry the corresponding `bfd-sub-state` while it waits |

A fourth leaf, `hold-down`, is optional and described below.

To combine this with delayed OPEN, add `timer { delay-open 5; }` inside the
same peer. An early remote OPEN still makes Ze send its OPEN, but not its
KEEPALIVE while BFD is pending. The displayed sub-state is
`CONNECT-DELAYOPEN-BFD-UP-PENDING` or `ACTIVE-DELAYOPEN-BFD-UP-PENDING`.
BFD Up, AdminDown or Disabled releases that wait to OpenConfirm. The bounds
below apply in those states too; DelayOpen does not introduce an unbounded
strict-mode wait. With `delay-open 0`, the existing OpenSent path is unchanged.
<!-- source: internal/component/bgp/fsm/delay_open.go -- EnterDelayOpenBfdUpPending, releaseDelayOpenBfdPending -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- advanceAfterOpen, handleBFDEvent -->

**Both speakers must advertise it.** Against a peer whose OPEN carries no
capability 74, Ze establishes on the normal path and BFD stays a failure
detector. That is deliberate: a one-sided strict mode is a session that never
comes up.

`hold-time` bounds the wait, and only when the negotiated BGP hold time is
zero. A non-zero BGP hold time already bounds it, so the timer does not run.
On expiry Ze sends a NOTIFICATION with Cease and subcode 10 ("BFD Down"), and
the peer returns to Idle and retries. The default is 30 seconds, which is the
draft's own.

**The wait for the first BFD Up is bounded.** Where the negotiated BGP hold time is non-zero, the
ordinary RFC 4271 hold timer is what ends a wait for a BFD session that never
comes up: Ze arms it at the negotiated value on the way into the wait, and its
expiry sends NOTIFICATION code 4 (Hold Timer Expired) and returns the peer to
Idle. That is why the draft arms its own BfdHoldTimer only for a negotiated
hold time of zero.

`hold-down` damps a flapping link. It is how long the BFD session must stay Up
before Ze lets the BGP session establish, in milliseconds, and it is zero by
default: without it Ze establishes on the first BFD Up, which is what a peer
did before the leaf existed. A BFD session that goes down again inside the
interval never completes it, so a link that flaps carries no BGP session.
The interval counts from the last time BFD came Up. A neighbor that switches BFD
off inside the interval does not end the BGP session, which establishes when the
running interval ends. If the neighbor switches BFD on again before that, Ze
counts the interval from the new BFD Up. With a negotiated BGP hold time of zero
no hold timer runs, and the session establishes when the interval ends. If BFD is
in Init at that moment, the interval starts again, so with a hold time of zero
the session waits for as long as BFD stays in Init.
`show bgp peer` shows `state-reason` `bfd-wait` with
`reason-detail` `hold-down` during the interval.
draft-ietf-idr-bgp-bfd-strict-mode Section 10 recommends the BFD hold-down and
BGP hold time "use similar values", but keep the interval shorter than the
negotiated BGP hold time. Ze sends KEEPALIVEs during the interval, so the far end
does not time out. It leaves an UPDATE from the peer unread until the interval
ends, and the KEEPALIVEs behind that UPDATE too, so Ze's own hold timer can end
the session. Ze refuses a `hold-down` that is not shorter than the hold time you
configure, but it cannot check the hold time the peer offers. When the peer
offers one shorter than the interval, the session establishes only if the peer's
KEEPALIVEs keep arriving and no UPDATE stands in front of them. Otherwise the
hold timer ends the session with NOTIFICATION code 4 (Hold Timer Expired).

Two operational notes, both from the draft.

- **Give the BGP hold time room** (Section 10). It has to cover the time
  between OpenConfirm, the BFD hold-down interval, and the delay before the
  BFD session starts. Too short and a hold timer ends the session before both
  sides are Established.
- **Authenticate BFD** (Section 12). A BGP session now depends on a BFD
  session, so anything that can stop BFD coming Up can stop BGP. The `auth`
  block above is the answer.

**The BFD plugin must be loaded.** A strict peer with no BFD plugin is held
down rather than run without the check: establishing would deliver the
opposite of what was configured. Ze logs an error naming the peer.
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go — advanceAfterOpen, bfdStrictHolds, handleBFDEvent -->
<!-- source: internal/component/bgp/fsm/state.go — BfdSubState, EventBfdUp -->

## Standalone sessions

Some paths have no protocol client. For those, pin the session explicitly
in the top-level `bfd` block. It exists for the lifetime of the config.

Here `uplink` is an interface that you declare under `interface`:

```ze
bfd {
    profile gateway {
        desired-min-tx      200000;
        required-min-rx     200000;
        detect-multiplier   3;
    }

    single-hop-session 192.0.2.254 {
        local       192.0.2.1;
        interface   uplink;
        profile     gateway;
    }

    multi-hop-session 198.51.100.7 {
        local       10.0.0.1;
        profile     gateway;
        min-ttl     254;
    }
}
```

Standalone sessions are useful for monitoring a default gateway, a tunnel
endpoint, or any path whose liveness a script or external tool wants to
react to via the event stream.

`local` is the source address of every Control packet the session sends,
and it must be an address the host holds: on Linux a send from any other
address is refused and logged. On a single-hop session that names an interface
it must also be in a subnet of that interface that holds the peer (RFC 5881
§6), or, on a loopback interface, in any subnet of it. Two sessions to the same peer from two local
addresses stay two sessions (RFC 5883 §4.1), and each sends from its own
address, so the peer can tell them apart. A client that names no local address
shares the one session to its peer, whatever address that session names; the
shared session then sends from the `local` a client did name, for as long as
that client holds it. While that address is refused (a typing error, or a VRRP
address another router holds), the shared session sends from the address the
other client would have used, and `show warnings` names the refused one. Off
Linux the kernel chooses the source address, and ze logs that once.

One shared session answers one session of the neighbor. If the neighbor is
configured with a BFD session to each of two Ze addresses, and Ze's clients
share one session, one of the neighbor's two stays Down, and
`ze_bfd_first_packets_ignored_total` counts its packets. Configure the neighbor
with one session, to the address `show bfd` prints as `local`, or name a
different `local` on each of Ze's clients.

## Administrative shutdown

`shutdown true;` on a session puts it into `AdminDown` (RFC 5880 §6.8.16)
without removing the config. The peer sees AdminDown via the State field
and, per RFC 5882, clients with their own liveness signal keep running
while clients without one treat it as Down. This example uses the `gateway`
profile from [Standalone sessions](#standalone-sessions).

```ze-bfd
bfd {
    single-hop-session 192.0.2.254 {
        local       192.0.2.1;
        interface   uplink;
        profile     gateway;
        shutdown true;
    }
}
```

Remove `shutdown true;` or set `shutdown false;` to re-enable the session. It transitions through Down and completes the
three-way handshake normally.

## Session sharing

When multiple clients ask for the same path, the BFD plugin creates one
underlying session and refcounts subscribers. The session runs with the
timers of the client that asks for the shortest Detection Time, whichever
client came first, and they are chosen again when a client joins or leaves.
For example, if BGP asks for a 50 ms session and OSPF asks for a 300 ms
session to the same peer, they share the 50 ms session.

One session carries one authentication configuration. A client whose
profile resolves to a different authentication (another Auth Type, Key ID
or secret, or authentication where the session has none, or none where it
has some) is refused rather than joined: the session keeps the
authentication it was built with, and the refused client logs the error,
which names the peer, interface and VRF, says what differs, explains that one
session per neighbor runs one authentication (RFC 5882 Section 4.4) so the
client gets no BFD session, and gives the one fix for that case. A BGP peer
then runs without BFD, a strict-mode BGP peer is held down, a static route's
next-hop runs without BFD, a pinned session fails the apply of the commit that
asked for it, and an OSPF neighbor runs on its hello and dead timers. Two
profiles with the same auth block under different names share the session.

An OSPF interface selects its BFD timers and authentication through
`bfd { profile <name>; }`, the same way BGP peers and static next-hops do.
To share an authenticated BFD session between OSPF, BGP, static routes, or a
pinned session to the same neighbor, reference the same profile (or profiles
with identical `auth` blocks) on every client. An OSPF interface with bare
`bfd { }` runs unauthenticated with engine defaults and can share only with
other unauthenticated clients.

No fix the error names edits a profile. An edit to a profile reaches every
client that names it, on any neighbor, at the commit: removing the auth block
from a profile many BGP peers share, to fix one refused peer, would drop
authentication for all of them. Each fix instead names a profile on the
refused client, or copies an auth block into a profile only that client names,
so it changes the refused client alone and takes effect when that client next
asks for the session (see "Editing live"). The exception is a session whose
profile was edited or removed after every client naming it had released the
session, while clients of other profiles still hold it: it keeps running the
authentication it was built with, and there only a release by every client
helps:

| Live session | Refused client | Fix the error names |
|--------------|----------------|---------------------|
| No authentication | Profile with an auth block | Name the profile the session was built from, or another profile with no auth block, on this client. When no client's profile built the session (a client naming none), or that profile has since gained an auth block, been removed, or set an option the session's hop mode refuses, the error names only the second |
| Authentication | Profile with no auth block | Name the profile the session was built from on this client, or copy that profile's auth block into a profile only this client names |
| Authentication | No profile (a BGP peer, OSPF interface, static next-hop, or pinned session naming none) | Name the profile the session was built from on this client, or set `bfd { enabled false; }` |
| Authentication | Profile with a different auth block | Name the profile the session was built from on this client, or copy that profile's auth block into a profile only this client names |
| Either | The profile the live session was built from, edited since | Release the session from every client (see "Editing live"), so the next client to ask builds it from the edited profile |
| Authentication | Any client, while the profile the session was built from has been edited or removed since, or now sets an option the session's hop mode refuses (`passive` on single-hop, `echo` on multi-hop) | Release the session from every client (see "Editing live"). The error never names that profile then: copying it, or naming it, would give the client an authentication the session does not run, or a name the commit refuses |

The other way round, changing every other client to match the refused one,
also works, but a live session keeps its authentication until every client has
released it, so it needs the release in "Editing live" too.
<!-- source: internal/component/bfd/engine/auth_join.go -- joinAuthCheck, authMismatchCase, sourceCurrent -->
<!-- source: internal/component/bfd/bfd.go -- profileAuthFor, loopFor -->
<!-- source: internal/component/bfd/engine/engine.go -- EnsureSession -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- startBFDClient -->
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked -->
<!-- source: internal/plugins/ospf/bfd_client.go -- startBFDSession, bfdRequestForNeighbor -->

## Editing live

BFD configuration is reachable through the standard `ze config edit` CLI:

```
operator@router> configure
operator@router# edit bfd profile fast-link
operator@router# set desired-min-tx 100000
operator@router# show
profile fast-link {
    desired-min-tx     100000;
    required-min-rx    50000;
    detect-multiplier  3;
}
operator@router# commit now
```

On `commit now`, the plugin receives the new `bfd` section and applies it.
A new pinned session starts, a removed one is released, and a change to a
pinned session's `shutdown` leaf takes effect at once. An edit to a profile
reaches at once, in place, every live session a client holds under it: a
pinned session, a BGP peer, an OSPF interface, or a static route next-hop. The session keeps
running, keeps its discriminator, and takes the edited timers (an Up session
through a Poll Sequence, so it stays Up). It takes an edited `passive` at once:
the role decides only whether the session may transmit before it has heard from
the neighbor, so a Down session that has not heard from it stops sending when
made passive and sends at once when made active, and an Up session keeps
sending either way. It takes an edited echo interval at once too: the next
Control packet advertises the new interval, a pending Echo packet moves to the
new cadence, an interval of zero stops Echo, and a nonzero one on a session
that ran none starts Echo as on a new session. It takes an edited auth block too,
when every client of the session asks for the same authentication after the
edit. When one does not, because it names another profile or none, the commit
is refused and none of its `bfd` changes is applied: the edited profile keeps
its previous auth block, every client keeps the session with its request, its
timers and its current authentication, and the error names the two clients by
profile. A client asking after the refusal gets the profile as it was before
the commit. Give both profiles the same auth block. When the other client
names no profile, restore the edited profile's auth block, or name the edited
profile on that client. Or release the other client first, as the
table below says, commit that, and then commit the edit again: with the other
client gone, the edit reaches the session. The release needs its own earlier
commit when the other client is a BGP peer, because a commit's BGP peer changes
are applied after its `bfd` changes.

A commit that deletes a profile together with the BGP peers, OSPF interfaces,
and static routes naming it applies: a client still holding a session under the
deleted profile keeps it as it runs until the client releases it in the same
commit.

A session shared by several clients runs the fastest timers among them: those
giving the shortest Detection Time (Detect Mult times Required Min RX). They
are chosen again whenever a client joins or leaves, or the profile of any of
its clients is edited, so a fast client speeds the session up and its departure
slows it down again.

Changing which profile an OSPF interface names reconciles its session at commit.
A released session that a client revives inside its Detection Time takes
that client's authentication as the profile holds it then, and its timers too.

To release the client that a refused edit names, or to make an edit to a
profile the session no longer follows take effect, release the session from
the clients that hold it, then let them ask again:

| Client | Releases the session when | Asks again when |
|--------|---------------------------|-----------------|
| Pinned `single-hop-session` or `multi-hop-session` | It is removed from the config and committed | It is added back and committed. A refused pinned session asks again at each commit that changes the `bfd` section, and its refusal fails that commit's apply |
| BGP peer | Its session leaves Established, for instance after `request peer <address> teardown 4` (Cease subcode 4, administrative reset) | Its session next reaches Established, which a torn-down peer reaches again by itself |
| Strict-mode BGP peer | It is removed from the config, or deleted at runtime with `delete bgp peer <address>` (the only way for a peer made by `create bgp peer`) | It is added back, at its first connection attempt. A refused strict-mode peer asks again at each connection attempt |
| Static route next-hop with `bfd` | Its route is removed or changed | Its route is added back, or at once when it was changed |
| OSPF interface | `bfd { enabled false; }` is set on it, or its `bfd` block is deleted, and committed | BFD is enabled again and committed (a neighbor already Full asks at once), or the neighbor next reaches Full. A refused interface also asks again at any commit that changes the `ospf` config |

Release the BGP peers last. A non-strict peer that is torn down reconnects by
itself, and can join the old session again before the other clients have let
go of it; if that happens, tear it down again once they have.

A client refused because its authentication differs from the live
session's asks again at the same moments, so a fix to its own config
takes effect then.
<!-- source: internal/component/bfd/bfd.go -- applyPinned, reprofileClients -->
<!-- source: internal/component/bfd/config_tx.go -- commitConfig, rollbackConfig -->
<!-- source: internal/component/plugin/server/reload.go -- reactor ApplyConfigDiff after the transaction -->
<!-- source: internal/component/bfd/engine/shared_session.go -- UpdateSession, Reprofile, reprofileEntryLocked, retimeLocked, fastestRequest -->
<!-- source: internal/component/bfd/session/timers.go -- ApplyRole, ApplyEcho -->
<!-- source: internal/component/bfd/engine/engine.go -- EnsureSession, reviveReleasedLocked, createSessionLocked -->
<!-- source: internal/component/bfd/engine/auth_join.go -- authMismatchCase -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- startBFDClient and stopBFDClient callers -->
<!-- source: internal/component/bgp/reactor/peer_up_delivery.go -- startEstablishedSession, the startBFDClient caller on Established -->
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked, releaseBFDLocked -->
<!-- source: internal/plugins/ospf/bfd_client.go -- bfdNeighborFull, startBFDSession, reconcileBFD -->
<!-- source: internal/plugins/ospf/instance.go -- reconcileBFD caller on every ospf apply -->
<!-- source: internal/plugins/static/inject.go -- applyRouteLocked -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- teardown cease-subcode -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections -->

## Observing state

The BFD commands show the engine's live session state and configured
profiles. Their handlers return JSON payloads for scripts, which the
interactive CLI can also render.
<!-- source: internal/component/bfd/cmd/bfd.go — handleShowBFD, handleShowProfile -->
<!-- source: internal/component/bfd/engine/snapshot.go — Loop.Snapshot, Loop.SessionDetail -->

The terminal lab starts with an established FRR BGP peer and no BFD binding.
It loads the profile and peer opt-in through one live SSH candidate, then
checks Up, packet exchange and unchanged connection counts on both Ze and
FRR. FRR's counters also detect a reconnect hidden by recreating Ze's peer
object. Cutting `frr0` exercises the detection-expired diagnostic and BGP's BFD notification
before its negotiated hold timer. The lab also checks released-session
retirement and restores the link without replacing the shown Ze process.
<!-- source: internal/le/site/terminaldemo/validate_topic_bfd.go -- checkTopicBFD -->

### Demo: Spot a failed link quickly

Two routers exchange routes using the Border Gateway Protocol (BGP). We’ll add Bidirectional Forwarding Detection (BFD) to check the path, then cut the link and see how quickly the routers notice.

[Download the asciicast recording](../../../../assets/demos/bfd-failover.cast?v=7c1912d8d3) · [Plain-text transcript](../../../../assets/demos/bfd-failover.txt?v=eb3e2aca46)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 15 seconds.

```console
BFD live opt-in and link-failure walkthrough

Lab: one running Ze router and its established FRR BGP peer at 172.29.0.2.
$ ze-demo card topic-bfd overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show bfd | no-more'
$ ip netns exec showcase-frr vtysh -c 'show bgp neighbor 172.29.0.1 json'

Load: profile fast and peer frr BFD binding, section by section in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/bfd/1-profile.conf
ze# show | compare
ze# load file absolute merge topics/bfd/2-peer.conf
ze# show | compare
ze# commit now

Proof: show bfd/profile/session and BGP detail expose Up, real packet counts and the negotiated hold timer.
$ ze-demo card topic-bfd proof
$ ze cli -c 'show bfd profile | limit name fast | no-more'
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | no-more'
$ ip netns exec showcase-frr vtysh -c 'show bgp neighbor 172.29.0.1 json'

Failure: bring frr0 down; inspect detection-expired transition, BFD Down notification and BGP history before hold expiry.
$ ze-demo card topic-bfd failure
$ ze-demo run showcase-lab control frr down
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | history | no-more'

Fix: observe released-session retirement, restore frr0, require BFD Up and BGP Established, and print the same shown PID.
$ ze-demo card topic-bfd fix
$ ze cli -c 'show bfd | no-more'
$ ze-demo run showcase-lab control frr up
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show bgp peer | limit peer 172.29.0.2 | no-more'
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-bfd recap
```


### List all sessions

```
operator@router> show bfd | raw
{"sessions": [
  {"peer":"192.0.2.2","network-instance":"default","mode":"single-hop","state":"up","diag":"no-diagnostic","local-discriminator":1,"remote-discriminator":2147518038,"tx-interval":50000000,"rx-interval":50000000,"detection-interval":150000000,"detect-multiplier":3,"profile":"fast-link","tx-packets":2312,"rx-packets":2310,"refcount":1,...},
  {"peer":"198.51.100.7","network-instance":"default","mode":"multi-hop","state":"down","diag":"control-detection-time-expired","tx-interval":200000000,"rx-interval":200000000,"detection-interval":600000000,"detect-multiplier":3,"profile":"gateway",...}
]}
```

`show bfd` answers one object whose `sessions` list holds a row for each
session. Rows are sorted stably by `(mode, network-instance, peer)` so successive scrapes
produce diff-able output. `| raw` prints that answer as the daemon sends it;
the default format renders the rows as a table, and `| json` unwraps the
single `sessions` list into a bare array.

### Session detail

`show bfd | limit address <peer>` answers the same `sessions` envelope with
every session to that address, one row for each network instance and link that
has one. A row carries the most recent state transitions, kept in a bounded
in-memory ring (eight entries by default -- see `api.TransitionHistoryDepth`):

```
operator@router> show bfd | limit address 192.0.2.2 | raw
{"sessions": [{
  "peer": "192.0.2.2",
  "local": "192.0.2.1",
  "interface": "eth0",
  "network-instance": "default",
  "mode": "single-hop",
  "state": "up",
  "diag": "no-diagnostic",
  "profile": "fast-link",
  "local-discriminator": 1,
  "remote-discriminator": 2147518038,
  "tx-interval": 50000000,
  "rx-interval": 50000000,
  "detection-interval": 150000000,
  "detect-multiplier": 3,
  "tx-packets": 2312,
  "rx-packets": 2310,
  "refcount": 1,
  "transitions": [
    {"when":"2026-04-11T09:14:22Z","from":"down","to":"init","diag":"no-diagnostic"},
    {"when":"2026-04-11T09:14:23Z","from":"init","to":"up","diag":"no-diagnostic"}
  ]
}]}
```

### List profiles

`show bfd profile` lists the profiles after Ze applies defaults.
Use `| limit name <name>` to show one profile. An unknown name returns an
error. The JSON fields retain the `-us` suffix for clients that read them.
<!-- source: internal/component/bfd/api/snapshot.go -- ProfileState -->

```
operator@router> show bfd profile | limit name fast-link | raw
{"name":"fast-link","detect-multiplier":3,"desired-min-tx-us":50000,"required-min-rx-us":50000,"passive":false}
```

### Refused sends

When the transport refuses a packet of a session (a Control packet, an Echo
packet, or the return of an Echo packet the peer sent), every refusal is
counted in `ze_bfd_send_failures_total{mode,packet}`. The first refusal of
each packet kind, and the first after each minute, is also logged at Warn
under the doctor code `doctor-bfd-send-failed` and raised in `show warnings`
(source `bfd`), naming the peer, the packet kind, the transport's reason and
what the refusal does to the session:

| Packet | What happens next |
|--------|-------------------|
| `control` | The peer hears nothing and takes the session Down when its Detection Time passes |
| `echo` | No Echo packet returns, and this router takes the session Down with Echo Function Failed |
| `echo-reflect` | The peer's echo function fails, and the peer takes the session Down with Echo Function Failed |
| `control-source` | The packet was refused from the preferred local address of the session, which a client names as `local` or Ze derived from the link, and left from another address of this router. The session keeps running, and the warning stays until that address is accepted |

The transport refuses a single-hop packet whose interface no longer resolves,
or whose peer is on none of that interface's subnets, or whose local address is
in no such subnet that holds the peer (RFC 5881 §6). The fix of
a session bound to an interface is therefore
`ze cli -c "show interface | limit name <interface> | extensive"`, which shows the addresses the
peer must share a subnet with; the fix of any other session is
`ze show bfd | limit address <peer>`. Each packet kind is raised on its own,
and its warning clears when a packet of that kind is sent again, when the
session is removed, or when no packet of that kind has been refused for two
minutes.
<!-- source: internal/component/bfd/engine/problems.go -- warnSendFailedLocked, clearSendWarning, expireQuietWarnings, sendFailedFix -->
<!-- test: internal/component/bfd/engine/failure_report_test.go TestControlSendFailureIsRaisedWithItsFixAndClearedWhenASendLands -->
<!-- test: internal/component/bfd/engine/failure_report_test.go TestEchoReflectWarningIsWithdrawnOnceTheFailuresStop -->

### Prometheus metrics

The plugin registers the metric families below via
`internal/component/bfd/metrics.go`. The families appear on the
telemetry endpoint when `telemetry { prometheus { enabled true } }`
is set.
<!-- source: internal/component/bfd/metrics.go — bindMetricsRegistry, metricsHook, sessionCounts -->

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `ze_bfd_sessions` | gauge | state, mode, network_instance | Live session count. It changes when a session is made, changes its state or is removed. A state that no session has any more stays at 0 |
| `ze_bfd_transitions_total` | counter | from, to, diag, mode | Every session state change |
| `ze_bfd_detection_expired_total` | counter | mode | Detection-timer expirations (RFC 5880 §6.8.4) |
| `ze_bfd_tx_packets_total` | counter | mode | Control packets transmitted |
| `ze_bfd_rx_packets_total` | counter | mode | Control packets received (after the TTL gate) |
| `ze_bfd_auth_failures_total` | counter | mode | Received Control packets dropped because they failed authentication |
| `ze_bfd_send_failures_total` | counter | mode, packet | Packets the transport refused to send; `packet` is `control`, `echo`, `echo-reflect` (an echo of the peer's that Ze could not send back) or `control-source` (a Control packet refused from the preferred local address of the session, then sent from another) |
| `ze_bfd_first_packets_ignored_total` | counter | mode | Received Control packets with Your Discriminator zero that Ze dropped because another session of the same neighbor sent them. A count that keeps rising means the neighbor has a BFD session to each of two Ze addresses, and one of them stays Down ("Standalone sessions") |
| `ze_bfd_echo_tx_packets_total` | counter | mode | Echo packets transmitted |
| `ze_bfd_echo_rx_packets_total` | counter | mode | Echo packets received |
| `ze_bfd_echo_rtt_us` | histogram | mode | Echo round-trip time in microseconds |


## Operational guidance

### Picking timers

| Situation | TX / RX | Mult | Detection |
|-----------|---------|------|-----------|
| LAN between routers | 50 ms / 50 ms | 3 | 150 ms |
| Metro eBGP | 100 ms / 100 ms | 3 | 300 ms |
| iBGP over IGP | 300 ms / 300 ms | 5 | 1.5 s |
| WAN over uncertain media | 500 ms / 500 ms | 5 | 2.5 s |

Err on the slow side. A session that runs too fast on a link with jitter
produces false-positive failures that tear down routing state. BFD is
worse than useless in that mode: it amplifies instability instead of
damping it.

### TTL security on single-hop

Single-hop BFD enforces GTSM (RFC 5082): packets are sent with `TTL=255`
(`IP_TTL` socket option applied at `Start`) and received packets with any
other TTL are silently discarded by the engine. There is nothing for the
operator to configure -- ze sets the TTL automatically and the engine's
TTL gate fails closed when the kernel cannot extract the received TTL
(for example, when running on a platform without `IP_RECVTTL`).

Multi-hop sessions have no GTSM equivalent; instead each `multi-hop-session`
carries a `min-ttl` leaf (default 254). Packets arriving with a TTL below
that floor are discarded before reaching the FSM. Pick `min-ttl` to be
`256 - max-hops`.
<!-- source: internal/component/bfd/engine/loop.go — passesTTLGate -->

### Network instances and interface binding

A single-hop session to an IPv6 link-local peer (`fe80::/10`) must name its
link in `interface`, in the default network instance and in any other: the same address can
be in use on every link, and the interface is what says which one. One peer on
two links is two entries:

```ze
bfd {
    single-hop-session fe80::b { interface peering-a; }
    single-hop-session fe80::b { interface peering-b; }
}
```

Ze refuses a link-local entry with no `interface`, and refuses a `peer` or
`local` written with a zone (`fe80::b%peering-a`): write the address without the
zone and the link in `interface`. A global IPv6 or an IPv4 peer needs no
`interface`.
<!-- source: internal/component/bfd/config.go -- parseSingleHopSession -->

Any IPv6 peer also needs `bfd { bind-v6 true; }`. The leaf defaults to false,
and then each session loop holds only an IPv4 socket. A protocol that asks for
a session to an IPv6 neighbour (OSPFv3, a BGP peer over IPv6) is then refused
with an error that names the leaf, rather than given a session that can never
send. An IPv4-mapped address (`::ffff:192.0.2.1`) travels on the IPv4 socket
and needs no IPv6 one.
<!-- source: internal/component/bfd/bfd.go -- pluginService.EnsureSession, newTransport -->

Single-hop pinned sessions may specify an `interface` leaf. When every
pinned session in the same network instance names the same
interface, the plugin binds the socket to that interface via
`SO_BINDTODEVICE` so egress and ingress are guaranteed to traverse the
named device. If a pinned set mixes interfaces in the same instance, the
bind-to-device fallback is disabled (a warning is logged) and the
engine-side TTL gate remains the sole protection.

The `network-instance` of a session names a network instance of the config: `default`, or
an entry of `network { instance <name> { ... } }`. Any other name is refused by
`ze config validate`, at a commit and at a start, also when a VRF device of that
name exists because somebody made it by hand.
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- grouping session-network-instance -->
<!-- test: internal/component/bfd/vrf_instance_test.go TestBFDVRFNamesInstance -->

The `interface` of a session belongs to the instance of that session. Ze refuses
a session with `network-instance red` on an interface that is not in `red`, and a session of
the default instance on an interface that is in `red`.
<!-- source: internal/component/bfd/register_interface_use.go -- instanceSessionInterfaces, defaultSessionValues -->
<!-- test: internal/component/bfd/interface_outside_instance_test.go TestBFDInterfaceIsInTheInstanceOfItsSession -->

Non-default VRFs bind the socket to the VRF device name (Linux's
`SO_BINDTODEVICE` accepts VRF masters as device names). Both paths
require `CAP_NET_RAW` at daemon startup on Linux.

A socket stays on the VRF device it was opened on. When Ze makes that device
again, for example because the `table` of the instance changed, the old socket
reaches nothing, so Ze closes it and opens a new one on the new device. You do not
restart Ze. The sessions of that instance stay: each one keeps its
`local-discriminator`, its counters and its `shutdown`. A session goes `down` when the device is
absent for longer than its Detection Time, and comes up again through the normal
handshake. If the new socket cannot be opened, Ze warns under the doctor code
`doctor-bfd-instance-loop` and tries again, after one second at first and then at
least every minute.

When the VRF device does not exist, at the start or because somebody deleted it,
the sessions of that instance are `down` in `show bfd` and send nothing, so their
`tx-packets` stay the same. Ze warns under the doctor code
`doctor-bfd-instance-loop`, and opens the socket when the device appears. The other
sessions are not affected. `ze show warnings` lists both warnings until the socket is
open, or until nothing uses BFD in that instance.

BFD that runs in a process of its own does the same, but it is not told that a
device was made or deleted. It looks by itself, so the warning, and the sessions
after the device appears, can take up to a minute.

A single-hop socket of the default instance that is bound to an interface does the
same. When the interface is deleted, for example because a VLAN is made again, the
sessions go `down`, and the warning `doctor-bfd-instance-loop` names the interface.
When an interface with that name is there again, the same sessions come up on it. You
do not restart Ze. An interface that only goes down keeps its socket. A socket that is
bound to no interface is not replaced, because it still receives.

One thing is different in the default instance: a commit that opens the socket on an
interface that does not exist is refused. Make the interface first.
<!-- source: internal/component/bfd/bfd.go -- loopFor -->
<!-- source: internal/component/bfd/reopen.go -- openOnDevice, startReopener, boundLoopKeys -->
<!-- source: internal/core/vrffollow/follower.go -- Follower, FollowRetryMax -->
<!-- source: internal/component/bfd/problems.go -- settleWaitingLoops, clearFailedLook -->
<!-- test: internal/component/bfd/reopen_test.go TestInstanceLoopReopensOnANewDevice, TestBoundLoopReopensOnRecreatedDevice -->
<!-- test: internal/component/bfd/rfc5880_instance_sockets_test.go TestInstanceLoopKeepsItsClients, TestClientGetsSessionWithoutDevice -->
<!-- test: internal/component/bfd/instance_device_missing_test.go TestOwnProcessFollowsTheDevice -->
<!-- test: internal/component/bfd/default_loop_device_test.go TestDefaultLoopFollowsItsInterface, TestInterfaceThatGoesDownKeepsTheSockets, TestUnboundDefaultLoopKeepsItsSockets, TestDefaultLoopWithNoInterfaceAtTheCommit -->

On a forced VPP restart (`vpp/reconnected`), any VPP-backed BFD session still
in `up` or `init` transitions to `down` with diagnostic `forwarding-plane-reset`
(code 4, RFC 5880 §6.8.15) and notifies its clients immediately, while
`admin-down` and non-VPP sessions stay untouched. When Ze adopts the same
running VPP process without restarting it (`vpp/adopted`), forwarding continues
and live BFD sessions remain `up`. Bound loops automatically reopen on
recreated VPP TAP devices without restarting Ze.
<!-- source: internal/component/bfd/bfd.go -- runtimeState.startVPPWatcher, runtimeState.handleVPPReconnected, defaultIsVPPBacked -->
<!-- source: internal/component/bfd/session/fsm.go -- Machine.ForwardingPlaneReset -->
<!-- test: internal/component/bfd/bfd_test.go TestBFDForwardingPlaneResetOnFormTwoRestart, TestBFDAdoptedDoesNotResetForwardingPlane -->

`SO_BINDTODEVICE` can only name one device per socket, so under a
non-default VRF the session `interface` leaf is ignored -- the socket
binds to the VRF master and receives packets from every slave device
in that VRF. Ze logs an `Info` line naming the dropped interface leaves
whenever this override fires so the operator can correlate a reload
with the behaviour change. If you need per-interface pinning in a
non-default VRF, stand up separate sessions per slave device outside
the shared VRF.

Only a PINNED session binds the socket to a device. A session a protocol
asks for at runtime, which is every BGP peer and every OSPF neighbor,
never does: one socket serves every session of a (VRF, mode) pair, so a
device chosen for the first request would decide where every later session
in that VRF transmits from. The binding is resolved across the whole pinned
set of one apply instead, and a loop that is already running keeps the device
it was made with. A reload that asks for a different device
therefore does not get one: Ze logs a `Warn` naming both devices and the
effect, and every session on that loop keeps transmitting from the device
the loop was created with. The loop also waits for that device when it is deleted.
Restart Ze to rebind. This is about the default VRF:
the sessions of any other instance follow its VRF device, as described above.

A session's own `interface` leaf keeps its two other jobs whatever the
socket is bound to: it is part of the session key, and the RFC 5881
Section 5 TTL gate is applied per session.

The socket also asks the kernel for `IP_PKTINFO` and `IPV6_RECVPKTINFO`.
Those are what tell Ze which of its own addresses a packet was sent to and
which link it arrived on, which is how a Control packet carrying no
discriminator finds its session (RFC 5880 Section 6.8.6). They are Linux
control messages: on any other platform that lookup has neither field.
<!-- source: internal/component/bfd/bfd.go — resolveLoopDevices, loopDeviceFor, loopFor, newUDPTransport -->
<!-- source: internal/component/bfd/transport/udp_linux.go — applySocketOptions, parseReceivedPktinfo -->

### Transmit jitter

RFC 5880 §6.8.7 requires the TX interval to be reduced by 0-25% on each
packet, and the reduction must be at least 10% when `detect-multiplier`
is 1 so the receiver cannot detect before the next packet arrives. Ze
implements both bands via `engine.Loop.applyJitter`; operators do not
configure it.
<!-- source: internal/component/bfd/engine/engine.go — applyJitter -->
<!-- source: internal/component/bfd/engine/loop.go — tick -->


### GC pause sensitivity

At 50 ms intervals with `mult=3`, a 150 ms GC pause looks indistinguishable
from a real failure. Ze's BFD plugin uses pool-backed buffers to minimise GC
pressure. The sessions of one VRF and hop mode share one goroutine (the
"express loop"). On a heavily loaded ze instance, watch for detection-timer
expirations that coincide with high allocation rates elsewhere in the daemon.
The Prometheus counter `ze_bfd_detection_expired_total` counts them for each
hop mode, not for each session.
<!-- source: internal/component/bfd/engine/engine.go -- Loop, Start -->
<!-- source: internal/component/bfd/metrics.go -- bindMetricsRegistry, OnStateChange -->

### Interop

The [BFD interop scenarios](https://github.com/ze-software/ze/blob/main/features/bfd-liveness-detection.md)
cover individual configurations with FRR and BIRD. Check the scenario for
the particular combination of protocol, authentication and timers you need.
<!-- source: features/bfd-liveness-detection.md -- Interop -->

## What is not yet supported

| Feature | RFC | Status |
|---------|-----|--------|
| Demand mode | 5880 §6.6 | Not implemented; rarely deployed. |
| Seamless BFD (S-BFD) | 7880, 7881 | Not implemented. |
| Micro-BFD on LAG | 7130 | Not implemented. |
| Multipoint BFD | 8562 | Not implemented. |
| Data-plane offload | FRR `bfddp_packet.h` | Future work. |

The [BFD architecture](https://github.com/ze-software/ze/blob/main/docs/architecture/bfd.md) describes the engine and
how protocol clients share sessions.

## Reference

- Protocol details: `standards/rfc/short/rfc5880.md`, `rfc5881.md`, `rfc5882.md`, `rfc5883.md`
- Internal architecture: `docs/architecture/bfd.md`
- Implementation research: `docs/research/bfd-implementation-guide.md`


## Related tasks

- [BGP peer configuration](https://ze-software.net/release/master/guides/bfd/#enabling-bfd-on-a-bgp-peer) — Attach a BFD profile to a neighbor.
- [Choose timers](https://ze-software.net/release/master/guides/bfd/#picking-timers) — Compare example intervals for LAN, metro and WAN links.
- [Inspect sessions](https://ze-software.net/release/master/guides/bfd/#observing-state) — Use show bfd to check peers, timers and state transitions.
- [Diagnose send failures](https://ze-software.net/release/master/guides/bfd/#refused-sends) — Trace warnings to a peer, packet type and cause.


## Feature overview

- [BFD](https://ze-software.net/release/master/features/#feature-bfd) — Detect a broken forwarding path before routing timers expire.


## Implementation evidence

- [BFD Liveness Detection](https://ze-software.net/release/master/reference/feature-status/#feature-bfd-liveness-detection) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
