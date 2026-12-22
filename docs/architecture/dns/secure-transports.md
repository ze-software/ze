# DNS Secure Transports and DNSSEC Stub Validation

DNS-over-TLS (RFC 7858) and DNS-over-HTTPS (RFC 8484) extend the shared harness
in `internal/core/dnsserver`, not each DNS plugin. DoT is a TLS-wrapped TCP
`dns.Server`. DoH is a `net/http` handler that drives the same `dns.Handler`
through an in-memory `dns.ResponseWriter`.

<!-- source: internal/core/dnsserver/secure.go -- DoT and DoH listeners -->
<!-- source: internal/core/dnsserver/manager.go -- Manager, Apply -->

## One answer policy across four transports

Per-plugin DoT and DoH would give each plugin its own copy of the answer
policy. With one handler behind all four transports, the `allow-from` decision,
the client-IP selection and the authoritative and recursion guard are identical
on cleartext UDP, cleartext TCP, DoT and DoH.

A denied query is not the same on every transport. Cleartext DNS drops
silently. DoH is request and response, so a denial returns HTTP 403. A hung
connection or a fabricated DNS reply would both be dishonest answers to a
request that was received and refused.

## The listener signature carries the certificate fingerprint

The endpoint signature folds in the leaf certificate fingerprint, so a rotated
certificate rebinds the listener. The self-signed fallback is generated once
and cached. Regenerating it per apply would change the fingerprint and rebind
on every no-op config reload.

TLS material that cannot be loaded is treated by the apply's `BindPolicy`. At
boot (`BindLenient`) the DoT and DoH listeners are left out, logged, and the
cleartext ones serve. On a reload (`BindStrict`) the apply is refused before any
listener stops, naming the certificate and `ze show pki certificates`, so the
running listeners keep serving ([server harness](server-harness.md)). A reload
that leaves the secure listeners unchanged (the same secure config on the same
addresses) is not refused when the running apply holds TLS material: it keeps
that material and logs the load failure. When the running apply holds none,
because its own load failed at boot and no DoT or DoH listener serves, the
reload is refused like any other, so a commit never succeeds with DoT or DoH
configured and not served.

<!-- source: internal/core/dnsserver/secure.go -- ApplyWithSecure, BindPolicy -->
<!-- source: internal/core/dnsserver/tlsmaterial.go -- LoadTLSMaterial -->
<!-- source: internal/core/dnsserver/certcheck.go -- CheckCertMaterial -->

as112 and geodns share `LoadTLSMaterial` and the `CheckCertMaterial` doctor
check, which reuses the registered `doctor-tls-*` codes. A third authoritative
DNS plugin gets secure transports and the certificate doctor check with no new
code.

## TLS policy is BCP 195

Every server TLS configuration comes from `selfcert.NewTLSConfig`, which sets
TLS 1.2 as the floor and leaves the cipher suites to Go's defaults. Those
defaults already meet RFC 9325 section 4.1: no NULL, RC4, export, DES or 3DES
suite, no static RSA or ECDH, no DHE, no TLS compression, and renegotiation_info
in every TLS 1.2 ServerHello. Go's client cannot offer a suite it does not
implement, so the tests prove the refusals with a hand-built ClientHello from
`internal/test/tlsprobe`, for an ECDSA and an RSA certificate. The MCP listener
in `cmd/ze/hub` builds its own configuration with the same floor and is probed
the same way. The idle DoT connection closes after the `miekg/dns` default of 8
seconds.

<!-- source: internal/core/selfcert/selfcert.go -- NewTLSConfig -->
<!-- source: internal/test/tlsprobe/bcp195.go -- AssertBCP195 -->

## Port defaults

A secure listener port that binds the plugin's existing addresses is a scalar
`leaf listen-port { type zt:port; default N }`. `./le config ports check` judges
the defaults of `ze:listener` lists, and a scalar leaf is not one, so the scalar
form stays outside that check. Config parse does not
materialize a YANG default for an absent leaf, so the Go parser applies the
same defaults the YANG states.

<!-- source: internal/core/dnsserver/secure.go -- DefaultSecureConfig, ParseSecureLeaves -->

## Cleartext and TLS never share a port

RFC 7858 Section 3.1 keeps DNS over TLS off port 53 and cleartext DNS off port
853. The YANG type of every port leaf is the plain `zt:port`, so the refusal
is in the Go parse that both the offline verifier and the daemon's verify run,
and it is an operator error with the fix.

| Endpoint | Refused | Producer |
|----------|---------|----------|
| as112 and geodns `tls listen-port` | 53 | `ParseSecureLeaves` |
| dns-resolver `listener` and `forward server` port | 853 | `parseListener`, `parseUpstream` |
| geodns `listener` port | 853, and the `tls listen-port` while DoT is enabled | `parseListeners` |

A DoT listener binds every IP of the cleartext listeners on its own port, so a
geodns cleartext listener on that port would answer cleartext UDP on the DoT
port. as112's cleartext listeners are fixed on 53, which its DoT port cannot
be. The dns-resolver has no DoT listener and no DoT client, so every one of its
endpoints is cleartext.

<!-- source: internal/core/dnsserver/ports.go -- RefuseCleartextOnDoTPort, RefuseCleartextOnConfiguredDoTPort -->

## DoH freshness

Every DoH answer carries an explicit `Cache-Control: max-age`, so no HTTP
cache assigns a heuristic lifetime of its own (RFC 8484 Section 5.1). A reply
with answers takes the smallest Answer TTL. A reply with no answer and an
Authority SOA takes the negative TTL, the smaller of the SOA record's TTL and
its MINIMUM field (RFC 2308 Section 5). A reply with neither, such as a
SERVFAIL, gets `max-age=0`.

<!-- source: internal/core/dnsserver/secure.go -- dohFreshness -->

## DNSSEC is the RFC 4035 stub model

In `permissive` and `strict` mode the ze resolver sets the EDNS0 DO bit, leaves
CD at 0, and relies on a validating upstream to answer SERVFAIL for a broken
chain. It validates no RRSIG itself. The upstream is reached over plain UDP, so
its answer is not authenticated (RFC4035-4.9.3-2).

| Mode | Behavior on a failed chain | Unsigned answer |
|------|----------------------------|-----------------|
| `off` (default) | not treated as a DNSSEC result | accepted |
| `permissive` | logged, then the next server is asked | accepted |
| `strict` | rejected | accepted |

An insecure or unsigned answer with AD=0 is always accepted. The toggle lives
in `system { dns { dnssec-validation } }`, the existing resolver container, not
in a new `service { resolve }` surface.

<!-- source: internal/component/resolve/dns/resolver.go -- DNSSEC stub validation modes -->
<!-- source: internal/component/config/system/system.go -- dnssec-validation leaf -->
