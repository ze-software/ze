# RADIUS admin AAA

Ze authenticates operator logins (SSH, web, and `auth-mode user` on gNMI and the
looking glass) against RADIUS servers
(RFC 2865) when the `system.authentication.radius` block is present. Local
bcrypt users keep working as the fallback so an unreachable server cannot lock
you out of the device.

MCP is not on this path. The MCP server authenticates a request against a
bearer-token digest or an OAuth JWT and never builds an AAA request, so a
RADIUS operator cannot log in to it.

<!-- source: internal/component/mcp/bearer.go -- bearerAuthenticator.Authenticate -->
<!-- source: internal/component/mcp/oauth.go -- oauthAuthenticator.Authenticate -->

This is the operator/admin login path. It is separate from the L2TP
**subscriber** RADIUS path (`l2tp.auth.radius`), which authenticates PPP
sessions and lives under the `l2tp` config root. That path also does subscriber
accounting and CoA/DM; see [L2TP](../l2tp/index.md#l2tp-auth-radius) for the attributes an
Accounting-Request carries.

## What it does

| Function | Status | Notes |
|----------|--------|-------|
| Authentication | Experimental | PAP (RFC 2865 User-Password, hidden per §5.2 with the shared secret), CHAP (§5.3 CHAP-Password with a §5.40 CHAP-Challenge), or EAP with MD5-Challenge or MS-CHAPv2 inside EAP-Message attributes (RFC 3579 §3.1). `auth-method` selects one; the default is `pap`. |
| Authorization | Via profiles | An Access-Accept reply attribute (default Filter-Id) maps the user to local RBAC profiles. |
| Accounting | Not in MVP | Admin-session accounting is deferred; subscriber accounting stays in the L2TP path. |

<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.Authenticate -->
<!-- source: internal/component/radius/aaa.go -- radiusBackend.Build -->

## Minimal config

```ze-security-radius-pair
system {
    authentication {
        radius {
            server 10.0.0.1 { port 1812; key "$9$encrypted-key"; source-address auto; }
            server 10.0.0.2 { port 1812; key "$9$encrypted-key"; source-address 192.0.2.1; }
            timeout 3
            retries 3
            auth-method pap
            profile-attribute filter-id
            default-profile read-only
        }
    }
    authorization {
        profile admin     { run { default-action allow; } edit { default-action allow; } }
        profile read-only { run { default-action allow; } edit { default-action deny;  } }
    }
}
```

| Leaf | Type | Default | Notes |
|------|------|---------|-------|
| `radius.server <ip>` | list, ordered-by-user | - | IPv4 only (shared udp4 client); tried in declaration order on failure; a server that is down is [skipped](#server-order) |
| `radius.server <ip>.port` | uint16 (1-65535) | 1812 | UDP authentication port |
| `radius.server <ip>.key` | string, length 1..max (`ze:sensitive`) | required | Shared secret. Ze writes it as a `$9$` value, which is reversible obfuscation (see [Operational notes](#operational-notes)). RFC 2865 §3 forbids an empty secret, so a zero-length key is refused at config load and the RADIUS backend is not built |
| `radius.server <ip>.require-message-authenticator` | boolean | `true` | Discard an answer from this server that carries no Message-Authenticator. Set `false` only for a server that cannot sign its answers |
| `radius.server <ip>.source-address` | ipv4-address or `auto` | required | Local IPv4 source address for outbound RADIUS UDP to this server, or `auto` to let the OS choose. An explicit address is sent as `NAS-IP-Address`; `auto` sends `NAS-Identifier` alone. Unspecified (`0.0.0.0`), IPv6, and `listener` are refused |
| `radius.server <ip>.network-instance` | string | `default` | Network instance whose VRF device sends packets to this server (`SO_BINDTODEVICE` without falling back to `default`). Determines which instance owns `source-address` |
| `radius.timeout` | uint16 (1-60) | 3 | Per-server request timeout in seconds |
| `radius.retries` | uint8 (0-10) | 3 | Transmit attempts per server before failover |
| `radius.auth-method` | enum `pap`, `chap`, `eap-md5`, `eap-mschapv2` | `pap` | Credential the Access-Request carries. `chap` and `eap-md5` need the server to hold the password in cleartext; `eap-mschapv2` needs the NT hash (see below) |
| `radius.profile-attribute` | enum `filter-id` | `filter-id` | Access-Accept reply attribute carrying profile name(s) |
| `radius.default-profile` | leaf-list | none | Profiles applied when the Access-Accept carries no `profile-attribute` |
| `radius.login-service` | leafref | none | Optional `system authorization login-service` set restricting which login doors RADIUS logins can use |

<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- system.authentication.radius -->
<!-- source: internal/component/radius/config.go -- ExtractConfig -->
<!-- source: internal/component/radius/register_interface_use.go -- init -->

## Authentication flow

1. An SSH or web client connects with username + password.
2. The daemon's AAA chain calls the RADIUS backend first (priority 50; TACACS+
   is priority 100, local bcrypt is priority 200).
3. The backend builds an Access-Request with User-Name, the credential
   `auth-method` selects, Service-Type=Login, NAS-Identifier (hostname),
   NAS-Port-Id carrying the registered login-service name (`ssh` for an SSH or
   `ze cli` login, `web` for a web login, RFC 3579 §3, or omitted when unnamed), and
   (when that server has a concrete IPv4 `source-address`) NAS-IP-Address. Under
   `source-address auto`, no NAS-IP-Address is sent and NAS-Identifier identifies
   the router (RFC 2865 §4.1, §5.4). A login that carries no username
   sends no User-Name attribute, because RFC 2865 §5 forbids sending text of
   length zero. It sends to the first server of the [server order](#server-order),
   retransmitting with exponential backoff and failing over to the next server
   (RFC 2865 §2.5).
   Each server gets a new Identifier and, with it, a new Request Authenticator
   and a re-encoded User-Password (RFC 2865 §4.1).
4. **Access-Accept** -- the login succeeds, unless the reply names a
   Service-Type other than Login-User. Admin login is the one service this path
   provides, so any other Service-Type is treated as an Access-Reject (RFC 2865
   §5.6 and §1.1). Profiles come from the configured reply attribute (see
   below), and the session is tagged `source=radius`. If `radius.login-service`
   is set, Ze checks the door locally after Access-Accept and changes no RADIUS
   wire packet. An excluded door fails terminally with `ErrAuthRejected` and
   never falls through to local accounts.
5. **Access-Reject** -- explicit rejection. The chain stops here; local bcrypt
   is NOT tried. This prevents a wrong password against RADIUS from succeeding
   via a stale local hash.
   With `pap`, Ze gives the same answer to a password longer than 128 octets,
   the longest User-Password RFC 2865 §5.2 permits. It asks no server, does not
   try TACACS+ or local accounts, and logs `RADIUS admin auth rejected` at INFO
   with the username and never the password. `chap` and the EAP methods send a
   digest and have no such limit.
   <!-- source: internal/component/radius/authenticator.go -- AuthenticateWith -->
   <!-- source: internal/component/radius/attr.go -- MaxUserPasswordLen -->
6. **Access-Challenge** -- the answer depends on `auth-method`.
   - With `pap` or `chap` it is treated as an Access-Reject and the chain stops.
     Those two send one Access-Request and read one answer, so ze does not
     support challenge/response for them (RFC 2865 §4.4). This is how the
     transports are wired, not a limit of SSH: ze registers password and
     public-key auth only, and SSH keyboard-interactive, which does have a round
     trip back to the operator, is not registered.
   - With `eap-md5` or `eap-mschapv2` it is a round of the EAP conversation. Ze
     answers as the EAP peer, using the password the operator already typed, and
     sends a new Access-Request carrying the peer's EAP-Response and the
     challenge's State attribute unchanged (RFC 2865 §5.24). No round trip to
     the operator is needed, which is why EAP works over SSH password auth and
     the web login form alike. See [EAP](#eap) below.
7. **No usable answer from any server** (timeout, unreachable, or every answer
   discarded) -- treated as an infrastructure error, so the chain falls through
   to the next backend (local bcrypt). The error names each server and why its
   answer was not used.

The total time one login spends talking to RADIUS is bounded, so a slow or
unreachable server falls through to local rather than hanging the login. With
the default `timeout` and `retries`, a silent server costs the first login
3 + 6 + 12 = 21 seconds, and one login never spends more than 2 minutes on
RADIUS. Ze then marks the server down, and the next logins
[skip it](#server-order). Lower the two values to shorten that first wait. Ten
logins from one address that arrive before the server is marked down all wait,
and use up the refused-login limit of that address. Until they end, Ze refuses a
correct local password from there. See
[refused-login rate limiting](../authentication/index.md#refused-login-rate-limiting) for
the ways in that still work.

### Server order

Ze tries the servers in the configured order. A server that does not answer one
login is marked down, and the next logins skip it. A server whose answers Ze
discarded because they carried no Message-Authenticator is treated the same way.
So is a server with another shared secret, because Ze cannot tell its answer from
a forged one. There is nothing to configure.

- While another RADIUS server is up, logins go to that server.
- When every RADIUS server is down, a login goes straight to the next login
  method: TACACS+ when it is configured, then the local user list.
- When there is no other method, for example because Ze has no local user, each
  login still asks the servers that are down. It asks each server once, and all
  of them together within its 2 minutes. The super-admin that `ze init` creates
  counts as a local user.
- An Access-Reject still ends the login, whatever the state of the other servers.
- An EAP login that already started stays with the server that sent the
  challenge.
<!-- source: internal/component/radius/silent_server.go -- Client.route, Client.noteResult -->
<!-- source: internal/component/aaa/server_monitor.go -- ServerMonitor, OrderServers -->
<!-- source: internal/component/aaa/server_choice.go -- LoginRounds -->
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers -->

Accounting always keeps the configured order. Subscriber RADIUS marks its own
servers down in the same way and keeps its own state. It asks the servers that
are up first. It has no other method, so it still asks the ones that are down.
<!-- source: internal/component/radius/silent_server.go -- Client.route, Client.newServerMonitor -->

Ze checks a server as soon as it is marked down, then every 30 seconds, and uses
it again when it answers. The check is an Access-Request for the user
`ze-server-check` with a random password, so the log of the server shows a
refused login for that user. Do not create this user on the server.

RFC 2865 section 2.6 advises against test requests:

> Some implementers have adopted the practice of sending test RADIUS requests to
> see if a server is alive. This practice is strongly discouraged, since it adds
> to load and harms scalability without providing any additional useful
> information.

Ze sends a test request only to a server that already failed to answer, and stops
when it answers. A server that answers never gets one.
<!-- source: internal/component/radius/silent_server.go -- Client.checkServer -->
<!-- source: internal/component/aaa/server_monitor.go -- ServerCheckInterval, ServerCheckUser -->
<!-- source: standards/rfc/full/rfc2865.txt -- Section 2.6 -->

To see the servers, their state and why one is down:

```
ze show aaa servers
```

Ze writes the warning `AAA server is down` to the log when a server goes down,
with its cause. When the server returns, it writes `AAA server is up: it
answered, so Ze uses it again` at the info level. The
[command reference](../command-reference/index.md#ze-show-aaa-servers) describes the
columns.
<!-- source: internal/component/aaa/cmd/show.go -- handleShowAAAServers -->
<!-- source: internal/component/aaa/server_states.go -- ServerStates -->

<!-- source: internal/component/aaa/types.go -- ChainAuthenticator.Authenticate -->
<!-- source: internal/component/aaa/aaa.go -- ErrAuthRejected -->
<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.result, authBudget -->

## Shared UDP transport

Admin and subscriber RADIUS use the same IPv4 UDP client, which opens one
`udp4` socket per distinct `(network-instance, source-address)` pair and keys
pending requests by socket, server address, and Identifier so an answer matches
only the socket that sent its request. Admin `system.authentication.radius`
server entries default to `"default"`, or name a `network-instance` whose VRF
device binds the socket via `SO_BINDTODEVICE` without falling back to
`default` when the device is absent; `source-address` is validated against that
same instance. A server entry whose `source-address` is missing or unusable
stays in the configured list at startup without opening a socket, is never
contacted, and is never checked in the background as silent; a server whose
named VRF device is absent counts as unreachable and fails over to the next
configured server, including servers in other network instances.
`Client.Exchange` retries one server, and `Client.SendToServers` tries the
servers in the [server order](#server-order) until one gives a usable response.
The request context controls hostname resolution and response waits.
Every RADIUS server written as a hostname resolves strictly through Ze's own
DNS client (never `/etc/resolv.conf`), so named servers require
`system name-server` (with an explicit `source-address`) or a learned DNS
server. If the context ends, the client stops retries and server failover.

For subscriber CoA/Disconnect-Request (`l2tp auth radius`), named RADIUS
servers resolve through Ze's DNS client within a 750 ms budget and refresh
every minute (`runCoARefreshLoop`). On a failed refresh, a server retains its
last resolved addresses rather than widening or emptying the allow list; when
an address changes, the listener updates in place or opens once the first
address resolves. Each resolved address is verified against the shared secret
of its own configured server entry.

An Accounting-Request completes only with an authenticated
Accounting-Response (Code 5) for its pending request. A reply with another
code is discarded even when its authenticator is valid. The original
response wait and retry timer remain active.
<!-- source: internal/component/radius/client.go -- Client.exchange, Client.sendToServers, vrfBindError -->
<!-- source: internal/component/radius/client_write.go -- resolveRequestAddress -->
<!-- source: internal/component/radius/aaa.go -- radiusBackend.Build -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- activateRadiusConfig, runCoARefreshLoop, resolveCoAServers -->

The client checks cancellation again after it gets the socket lock, before it
writes. Each write has a finite deadline, bounded by the configured timeout
or an earlier context deadline. The client clears that deadline before it
releases the lock, so another request cannot inherit it.
<!-- source: internal/component/radius/client_write.go -- Client.sendRequest -->

A temporary send failure uses one of the configured tries. For example, if
the router has no route to the server and the socket accepts no bytes, Ze
waits for the usual retry interval. With the defaults, Ze tries the same
server again after 3 seconds, then after another 6 seconds. If all three
sends fail, Ze moves on immediately and reports the last send error for
that server. A local send failure alone never marks the server down.
<!-- source: internal/component/radius/client.go -- Client.exchange, Client.askChosen -->
<!-- source: internal/component/radius/client_write.go -- Client.sendRequest, transientSendFailure -->
<!-- source: internal/component/radius/silent_server.go -- Client.requestEnded, Client.noteResult -->

If the operating system denies permission to send, Ze tries the next
eligible server immediately. Ze also stops trying that server if the
socket accepts only part of the packet or Ze cannot clear its write deadline.
<!-- source: internal/component/radius/client_write.go -- Client.sendRequest, transientSendFailure -->
<!-- source: internal/component/radius/client.go -- Client.exchange, Client.askChosen -->

For callers that need the first write outcome,
`Client.SendToServersObserved` calls its observer once across retries and
server failover, after the first actual UDP write attempt. A request that
never attempts a write calls no observer. The observer runs synchronously
outside the socket lock and must return promptly because the request waits
for it. If the first write fails and a retry succeeds, the observer still
reports the first failure.
<!-- source: internal/component/radius/client_observed.go -- Client.SendToServersObserved -->
<!-- source: internal/component/radius/client_write.go -- Client.sendRequest -->

`RequestWrite.Server()` identifies the resolved destination.
`Bytes()` reports the bytes the local socket accepted, and `Err()` reports
the write failure. Those values do not confirm server receipt or successful
accounting. A zero `RequestWrite` has no observed write attempt, and `Err()`
returns an error.
<!-- source: internal/component/radius/client_observed.go -- RequestWrite.Server, RequestWrite.Bytes, RequestWrite.Err -->

`Client.Close` prevents new requests, closes the UDP socket, and waits for
the answer reader to stop. It also ends the checks of servers that are down
and waits for them. Concurrent and repeated calls each wait for the same
reader and the same checks before they return.
<!-- source: internal/component/radius/client.go -- Client.Close, Client.readLoop -->
<!-- source: internal/component/aaa/server_monitor.go -- ServerMonitor.Close -->

## Choosing the credential

`auth-method` selects what the Access-Request carries. RFC 2865 §4.1 permits one
credential and never two, and RFC 3579 §3.3 Note 1 extends the same exclusion to
EAP: "An Access-Request that contains either a User-Password or CHAP-Password or
ARAP-Password or one or more EAP-Message attributes MUST NOT contain more than
one type of those four attributes." Ze sends exactly one, and the client refuses
before the socket any Access-Request carrying two of the four types. That check
recognizes ARAP-Password (type 70) by its number, although Ze builds no ARAP
attribute.
<!-- source: internal/component/radius/client.go -- oneCredentialType, credentialTypeARAPPassword -->

| | `pap` (default) | `chap` | `eap-md5` | `eap-mschapv2` |
|---|---|---|---|---|
| Attribute | User-Password (2) | CHAP-Password (3) plus CHAP-Challenge (60) | EAP-Message (79) | EAP-Message (79) |
| What travels | The password, XORed with MD5(secret + Request Authenticator) (§5.2) | MD5(identifier, password, challenge) (§5.3) | MD5(identifier, password, challenge), inside EAP (RFC 3748 §5.4) | The MS-CHAPv2 NT-Response (RFC 2759 §4) |
| Recoverable from a capture | Yes, by anyone holding the shared secret: the §5.2 hiding is a reversible XOR | No | No | No |
| Longest password | 128 octets (§5.2); a longer one is rejected before any request | No limit from RADIUS | No limit from RADIUS | No limit from RADIUS |
| Server must store | A hash or the cleartext | The cleartext | The cleartext | The NT hash |
| RADIUS round trips | 1 | 1 | 2 or more | 3 or more |

**The cost of `chap` is at the server.** RFC 2865 §2.2: "CHAP requires that the
user's password be available in cleartext to the server so that it can encrypt
the CHAP challenge and compare that to the CHAP response. If the password is not
available in cleartext to the RADIUS server then the server MUST send an
Access-Reject to the client." A server that stores password hashes rejects every
`chap` login, which the `radius-admin-chap-hashed-freeradius` interop scenario
proves against a real FreeRADIUS rather than asserting. Check how your server
stores operator passwords before you select it. Your local bcrypt account is a separate credential and still works, so a
wrong choice is recoverable.

Ze is the NAS and holds the operator's password, so it generates the challenge
and the CHAP Identifier itself, from `crypto/rand`, freshly per login. §5.3 and
§5.40 describe both as coming from a PPP peer; admin login has no PPP peer, and
nothing on the wire differs, because the server verifies the same digest over
the same three inputs. The challenge goes in CHAP-Challenge (60) rather than the
Request Authenticator, which §5.40 permits as a MAY, because the Request
Authenticator already carries the reply verification ze checks on the way back.
A challenge that cannot be generated fails the login as an infrastructure error,
so the chain falls through to the next backend rather than sending a predictable
one.

`ze doctor` probes with a fixed PAP credential whatever `auth-method` says. The
probe tests reachability and the shared secret, and an Access-Reject answers
both.

<!-- source: internal/component/radius/chap.go -- chapCredential, chapResponse -->
<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.credential -->

## EAP

`eap-md5` and `eap-mschapv2` run a full RADIUS/EAP conversation (RFC 3579).
**Ze answers EAP itself, as the peer.** The operator types a password into SSH or
the web login, ze holds it, and ze runs the EAP method against the server on the
operator's behalf. Nothing in the login transport changes and no EAP frame
reaches the operator's client, so both methods work over every login surface.

One login is a sequence of Access-Requests:

1. Ze sends its own EAP-Request/Identity to its peer half, and puts the
   EAP-Response/Identity that comes back into EAP-Message attributes. The
   User-Name attribute carries the Type-Data of that Response (RFC 3579 §2.1).
2. The server answers Access-Challenge, carrying its EAP-Request and usually a
   State attribute.
3. Ze feeds the EAP-Request to its peer and sends the peer's EAP-Response in a
   new Access-Request, with the State copied byte for byte. Ze never reads
   State: RFC 2865 §5.24 says "the client MUST NOT interpret the attribute
   locally". A State with no value rejects the login and stops the chain, with
   the same code as an [empty Filter-Id](#profile-mapping), because §5.24 gives
   State at least one octet. A challenge without a State is answered normally.
4. The exchange ends on Access-Accept or Access-Reject. Profiles map exactly as
   they do for PAP.

Each round is a **new** Access-Request with its own Identifier and Request
Authenticator, not a retransmission of the previous one.

**Every Access-Request is signed, and unsigned answers are discarded
(BlastRADIUS, CVE-2024-3596).** Whatever the auth method, Ze puts a
Message-Authenticator (80) as the FIRST attribute of every Access-Request, at
octets 20 to 37, keyed with the secret of the server it goes to, as
draft-ietf-radext-deprecating-radius Section 4.2 requires; this is not
configurable. Each server row carries `require-message-authenticator`, default
`true`: an Access-Accept, Access-Reject, Access-Challenge or Protocol-Error from
that server without a Message-Authenticator is silently discarded before any
authenticator is checked (Section 4.6), counted on
`ze_radius_unsigned_response_discards_total{server}`, and logged at most once a
minute per server with the `set` command that accepts that server. When every retry ends that way, the error and
`ze doctor` (`doctor-radius-admin-unsigned-response`) name the server and the
fix. A server that predates 2024 and cannot sign gets
`set system authentication radius server <address> require-message-authenticator false`.
The flag never applies to accounting.
<!-- source: internal/component/radius/client.go -- insertMessageAuthenticatorFirst, dispatchResponse, discardUnsignedResponse -->

**Every EAP packet is protected.** RFC 3579 §3.1: "the Message-Authenticator
attribute MUST be used to protect all Access-Request, Access-Challenge,
Access-Accept, and Access-Reject packets containing an EAP-Message attribute."
Ze signs each request with HMAC-MD5 over the whole packet, keyed with the shared
secret and with the signature field taken as sixteen zero octets (§3.2). A reply
whose Message-Authenticator does not verify is **silently discarded**, not
rejected: the Access-Request stays outstanding and the client retransmits, so a
forged packet cannot end a login. A reply that carries an EAP-Message and no
Message-Authenticator at all is discarded the same way (RFC 3579 §3.1), logged
with that reason and counted on `ze_radius_unsigned_eap_discards_total` (see
[Metrics](#metrics)); a
reply with neither attribute is accepted only from a server whose
`require-message-authenticator` is `false`. If the conversation then runs out of retries
the login fails as an infrastructure error and the chain tries the next backend.

**The EAP header is checked in both directions** (RFC 3579 §2.2). A packet from
the server whose Length does not fit the octets carried, or an Access-Challenge
whose EAP packet is not a Request (Code 1), never reaches the peer: the login
ends as an infrastructure error and the chain tries the next backend. The
peer's answer is forwarded only when it is a Response (Code 2) carrying the
Identifier of the server's Request.

An EAP packet longer than 253 octets is split across consecutive EAP-Message
attributes, and the values of a reply's attributes are concatenated back into
one packet (§3.1). One RADIUS packet carries exactly one EAP packet.

**Two bounds end a conversation the server will not conclude,** and the server
can disable neither. The EAP peer counts every round against its own cap of 20,
and the login carries the same time budget every `auth-method` carries. Either
one ends the login with an infrastructure error, so the chain falls through to
local rather than hanging.

**Choosing between them.** `eap-md5` carries the same cleartext-password
requirement as `chap`, for the same reason: the server recomputes an MD5 over the
password. `eap-mschapv2` needs the NT hash instead, which is what a server backed
by Active Directory or by a `samba` password database holds. EAP-TLS is
implemented in ze's EAP peer and is **not** offered here: it needs an operator
certificate and key, which is a different credential model and a later feature.
Ze does not negotiate among several methods either. It NAKs toward the one
`auth-method` names, so a server that offers something else ends the login.

### Configuring FreeRADIUS for `eap-mschapv2`

A FreeRADIUS 3.2 server needs one `authenticate` section that an operator does
not expect, and the conventional spelling of it is never reached.
`rlm_eap_mschapv2` runs the peer's NT-Response through the `mschap` module as an
inner request. It resolves the section to run with
`dict_valbyname(PW_AUTH_TYPE, 0, "MSCHAP")`, and falls back to `"MS-CHAP"` only
when that lookup misses
(`src/modules/rlm_eap/types/rlm_eap_mschapv2/rlm_eap_mschapv2.c:83` in
`release_3_2_7`). FreeRADIUS registers an Auth-Type value for every module
instance it loads, so `mschap` is already registered and the case-insensitive
first lookup takes it. Name the section after the module instance:

```text
authenticate {
    Auth-Type mschap {
        mschap
    }
    eap
}
```

A section written `Auth-Type MS-CHAP { mschap }` loads without complaint and is
never run. The server then answers a correct NT-Response with
`Auth-Type sub-section not found.  Ignoring.` in its log and an EAP-Failure on
the wire, which reads like a wrong password and is not one. Measured on
2026-09-04 against `docker.io/freeradius/freeradius-server:3.2.7`. The lab's
whole virtual server, with the reasoning beside the section, is
`test/interop-radius/site-default`.

<!-- source: test/interop-radius/site-default -- the authenticate sections the lab server runs -->
<!-- source: internal/component/radius/authenticator_eap.go -- authenticateEAPWith, eapCredential -->
<!-- source: internal/component/radius/eap.go -- appendEAPMessage, eapPacketFrom -->
<!-- source: internal/component/radius/packet.go -- SignMessageAuthenticator -->
<!-- source: internal/core/eap -- NewPeerSession, PeerSession.Process -->

## Profile mapping

Ze's authorization model is name-based, so a RADIUS-accepted user must be
mapped to one or more local profiles: a `system.authorization.profile` entry,
or one of the built-in profiles `admin` and `read-only`, which need no local
definition ([Authorization](../authorization/index.md#built-in-profiles)).

- The backend reads the configured `profile-attribute` from the Access-Accept.
  With the default `filter-id`, each Filter-Id attribute (RFC 2865 §5.11)
  supplies one profile name; multiple Filter-Id attributes yield multiple
  profiles. Filter-Id is the only value: RFC 2865 §5.25 says of the Class
  attribute that "the client MUST NOT interpret the attribute locally", so ze
  reads no profile name out of it.
- When the Access-Accept carries no such attribute, the `default-profile`
  leaf-list applies. Commit validates it: each name must be a defined profile
  or a built-in one, and any other is refused with the profiles it may name.
- A Filter-Id with no value rejects the login, for every `auth-method`, even
  beside a valid Filter-Id or with a `default-profile`. RFC 2865 §5.11 gives
  Filter-Id at least one octet, and §5 has Ze treat an Access-Accept with an
  invalid attribute length as an Access-Reject. The chain stops, so TACACS+ and
  local accounts are not tried. The usual cause is an empty string in the user's
  reply on the RADIUS server. The log shows the warning `RADIUS admin auth
  rejected: the RADIUS server sent Filter-Id (RFC 2865 Section 5.11) with no
  value, and its RFC gives it at least 1 octet`, with the user and the fix: give
  Filter-Id the name of a Ze profile, or remove it from the user's reply. The
  warning carries the code `doctor-radius-admin-attribute-invalid`, and
  `ze show errors` lists the refusal, at most once a minute for each user.
  <!-- source: internal/component/radius/empty_attribute.go -- refusesAttributeLength -->
- Any other attribute whose length its RFC does not allow rejects the login in the
  same way, in an Access-Accept and in the Access-Challenge of an EAP login. This
  applies to every attribute type Ze knows, also when the operator login does not
  use it: for example an empty EAP-Message, a Session-Timeout that is not four
  octets, or a Vendor-Specific of fewer than five. An attribute type Ze does not
  know rejects nothing, and neither does Chargeable-User-Identity, whose length Ze
  does not check. The fix in the warning says what length to give the attribute.
  <!-- source: internal/component/radius/attribute_length.go -- InvalidAttributeLength, attributeLengths -->
- When neither is present the login resolves to no profile and is **rejected**,
  with a `RADIUS admin auth rejected: no profiles resolved` warning naming the
  user. Ze never authorizes a user it cannot attach a profile to: an
  authenticated login always carries at least one profile name. The rejection
  stops the chain, exactly as an Access-Reject does, because the server did
  answer -- this is not the unreachable-server case that falls through to local.

Configure your RADIUS server to return `Filter-Id = admin` or
`Filter-Id = read-only` for operators, which need no local definition, or the
name of a `system.authorization.profile` you define. A Filter-Id arrives at
login, after commit, so nothing validates it: a name that matches no profile
Ze holds grants nothing, and Ze logs it and raises it in `ze show errors`
under `doctor-authz-profile-unknown`, naming the profile and the user. This
holds with no `system authorization` block at all: `Filter-Id = read-only`
stays read-only and an unknown Filter-Id is refused every command
([Authorization](../authorization/index.md#fail-closed-behaviour)). If your server does
not send a profile attribute, set `default-profile` instead; otherwise no
RADIUS user can log in.

<!-- source: internal/component/radius/authenticator.go -- mapProfiles, radiusAuthenticator.result -->
<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- default-profile, ze:reference "authz-profile" -->
<!-- source: internal/component/authz/authz.go -- Store.authorize: only names the store holds count -->

## Restricting login doors

The `system authentication radius` block accepts an optional `login-service`
leafref pointing at a `system authorization login-service` set. This restricts
RADIUS-authenticated operators by door without local shadow accounts:

```ze-security-radius
system {
    authorization {
        login-service ssh-only {
            service [ ssh ]
        }
    }
    authentication {
        radius {
            server 10.0.0.1 {
                port 1812
                key "$9$encrypted-key"
                source-address auto
            }
            default-profile [ read-only ]
            login-service ssh-only
        }
    }
}
```

Omitting `login-service` admits all doors. Referencing a set with no `service`
entries denies every checked door. Ze evaluates this check locally after
Access-Accept and changes no RADIUS wire packet or `NAS-Port-Id`. A refusal
returns terminal `ErrAuthRejected` with no fallback to local accounts.
<!-- source: internal/component/radius/yang/ze-radius-conf.yang -- system.authentication.radius.login-service -->
<!-- source: internal/component/radius/config.go -- ExtractedConfig.LoginSet -->
<!-- source: internal/component/radius/authenticator.go -- radiusAuthenticator.result -->
<!-- source: internal/component/aaa/login_profiles.go -- CheckLoginService -->

## Chain order with TACACS+ and local

When RADIUS, TACACS+, and local users are all configured, the chain is tried in
priority order: RADIUS (50), then TACACS+ (100), then local bcrypt (200). A
reject from any backend stops the chain; an infrastructure error falls through
to the next.

<!-- source: internal/component/radius/aaa.go -- aaaPriority -->
<!-- source: internal/component/tacacs/register.go -- Priority 100 -->

## A config the chain cannot build

The order above is what happens when RADIUS ANSWERS. A RADIUS block the daemon
cannot build a client from is a different case.

**That backend is dropped and the rest of the chain composes without it.** A
user who exists locally still logs in against the local backend, and the local
authorization profiles still govern what they run. The daemon logs the drop at
ERROR.

The order does not change. The remote backend is asked first and a reject stops
the chain. Only a failure to ANSWER reaches the local account, and the local
password must be right.

Where EVERY backend fails to build there is no chain. Nothing authenticates and
ssh is not started. A commit that would produce that is refused while a chain is
already running.

`docs/guide/authentication.md` carries the operator view and
`docs/architecture/aaa-tacacs.md` the mechanism.

<!-- source: internal/component/aaa/types.go -- backendRegistry.Build -->
<!-- source: cmd/ze/hub/main_reload.go -- the reload refusal -->

## Readiness check

`ze doctor` probes every configured RADIUS admin server with an Access-Request
before the daemon starts. When none answers a verifiable response it emits
`doctor-radius-admin-unreachable` (a warning: local fallback still works). A
missing or wrong shared key counts as unreachable.

```
ze doctor config router.conf '|' json
ze show diagnostic doctor-radius-admin-unreachable
```

<!-- source: internal/component/radius/doctor.go -- checkRadiusAdminServers -->

## Verification

The `.ci` tests in `test/plugin/` cover the main behaviors:

| Test | Asserts |
|------|---------|
| `aaa-radius-admin.ci` | Access-Accept + Filter-Id -> admin profile, log shows `source=radius`, no local fallback consulted |
| `aaa-radius-fallback.ci` | Server unreachable -> local bcrypt accepted, log shows `source=local`, RADIUS did not silently succeed |
| `aaa-radius-chap.ci` | `auth-method chap` -> the server verifies ze's digest and accepts; the mock rejects a request carrying both credentials, so a green run also proves no User-Password was sent |
| `aaa-radius-eap.ci` | `auth-method eap-mschapv2` -> the mock challenges, ze answers with the State copied back, and the login completes. The mock computes the Message-Authenticator itself and DISCARDS a request whose signature does not verify, so a signer covering the wrong octets ends this test in a timeout |
| `aaa-radius-unsigned-accept-refused.ci` | The mock runs as a legacy server (`--sign-responses=false`) and answers Access-Accept with no Message-Authenticator. With the server row at its default, ze discards it, warns with the `require-message-authenticator false` fix, and the login succeeds only through the local user (`source=local`) |
| `aaa-radius-unsigned-accept-legacy.ci` | The same unsigned mock with `require-message-authenticator false` on the server row: the login succeeds through RADIUS (`source=radius`) and nothing is discarded |

The mock behaves as a server updated for BlastRADIUS unless told otherwise:
`--require-message-authenticator` (default true) makes it discard an
Access-Request whose Message-Authenticator is missing or does not verify, and
`--sign-responses` (default true) makes it put a signed Message-Authenticator
first in every Access answer. `--sign-responses=false` is the legacy server the
unsigned-answer tests need.

Those six drive `internal/test/mock/radius/radius.go`, which ze wrote. A mock
built beside ze's own encoder agrees with ze by construction, so a second set of
proofs runs the same paths against a real FreeRADIUS server at a pinned tag:

| Interop scenario | Asserts |
|------------------|---------|
| `radius-admin-pap-freeradius` | An operator logs in over ze's SSH listener, FreeRADIUS records `verdict=accept` for the request ze sent, ze's log says `source=radius`, the Filter-Id profile decides which commands run, and the local account's own password is refused rather than accepted by a fall-through |
| `radius-admin-chap-freeradius` | A server ze did not write reproduces ze's CHAP digest from its own `Cleartext-Password` entry, and its record shows a CHAP-Password with no User-Password beside it |
| `radius-admin-chap-hashed-freeradius` | The §2.2 consequence above is real: the same entry stored hashed accepts the same password over PAP and refuses it over CHAP, and ze authenticates the operator through no backend at all |
| `radius-admin-eap-freeradius` | `auth-method eap-mschapv2` completes against a server ze did not write: FreeRADIUS computes the Message-Authenticator, the MS-CHAPv2 challenge and the authenticator response from its own code, and its record shows an EAP-Message with neither password attribute beside it and at least one round that carried the State back |
| `radius-admin-eap-unsigned-freeradius` | On a server row with `require-message-authenticator false`, an EAP answer without a Message-Authenticator is discarded (RFC 3579 §3.1). FreeRADIUS always signs, so a relay in its container removes the attribute from its real answers: with the attribute left in place the same login completes, with it removed ze discards the Access-Challenge, logs the reason, steps `ze_radius_unsigned_eap_discards_total`, and the login fails |
| `radius-admin-pap-unsigned-freeradius` | BlastRADIUS (CVE-2024-3596): on a default server row, an Access-Accept whose Message-Authenticator the relay removed is discarded. The same login through the relay passing the signed answer completes; the stripped one fails, ze logs the discard, and `ze_radius_unsigned_response_discards_total` steps |
| `radius-admin-pap-unsigned-legacy-freeradius` | The same stripped Access-Accept on a server row with `require-message-authenticator false` completes the login |
| `radius-admin-login-service-refused-freeradius` | With `system authentication radius login-service ssh-only`, FreeRADIUS answers Access-Accept with unchanged `NAS-Port-Id` (`ssh` and `web`), Ze admits SSH with the `Filter-Id` profile and refuses Web HTTP 401 terminally with no fallback to a local account, logs the refusal, and steps `ze_aaa_login_service_refused_total{service="web"}` |

Run them with `./le test integration interop-radius`, or one at a time with
`RADIUS_INTEROP_SCENARIO=<name>`. They need Docker and no kernel module.

Unit coverage lives in `internal/component/radius/{rfc2865_config,rfc2865_authenticator,aaa,chap,doctor}_test.go`.
The `auth-method` enum is pinned against the schema by
`internal/component/config/rfc7950_radius_auth_method_enum_test.go`.

For ad-hoc verification, point the daemon at a real RADIUS server and run any
command via `ze cli -c "show bgp peer"` -- the daemon log tags the satisfying
backend on every login, e.g.:

```
INFO SSH auth success subsystem=ssh username=alice remote=10.0.0.1:51408 source=radius
```

`source=radius` confirms the chain consulted RADIUS and returned Access-Accept.
`source=local` means RADIUS was unreachable (or unconfigured) and the local
bcrypt user accepted the credentials.

<!-- source: internal/test/mock/radius/radius.go -- le mock radius for .ci tests -->
<!-- source: internal/test/mock/radius/eap.go -- the mock's EAP branch: buildEAPResponse, verifyRequestSignature -->
<!-- source: internal/le/interoplab/radius/checkers.go -- what each FreeRADIUS scenario asserts -->
<!-- source: test/interop-radius/scenarios/ -- FreeRADIUS interop scenarios -->

## Metrics

- `ze_radius_unsigned_response_discards_total{server}` -- Access-Accept,
  Access-Reject, Access-Challenge and Protocol-Error answers that carried no
  Message-Authenticator, discarded because the server row requires one
  (BlastRADIUS, CVE-2024-3596). The `server` label is the server's address. A
  value that keeps rising names a server that does not sign: configure it to
  sign, or set `require-message-authenticator false` on its row.
- `ze_radius_unsigned_eap_discards_total` -- answers that carried an
  EAP-Message and no Message-Authenticator, discarded under RFC 3579
  Section 3.1. One series serves every RADIUS client in the daemon, the admin
  login backend and the subscriber authentication plugin alike. A discard
  sends nothing to the server, so the client retransmits and the login
  eventually fails as an infrastructure error; this counter and the
  `radius: discarding the answer` warning are how an operator tells that
  apart from an unreachable server. The series appears once telemetry is
  enabled.
<!-- source: internal/component/radius/metrics.go -- bindRadiusMetrics, countUnsignedEAPDiscard -->
- `ze_task_panics_total{component="radius",task="read"}` -- answers whose
  handling met a Ze defect (a Go panic). The client's answer reader recovers
  it, logs it at ERROR with the server's address and the stack, writes a crash
  record that `ze show crashes` lists, and reads on. The answer is dropped as a
  silently discarded packet is, so its request retransmits and fails over as
  on a timeout, and every other request on the client is answered as before.
  Any value above zero is a Ze defect to report with the crash record.
<!-- source: internal/component/radius/panic_guard.go -- readTask -->
<!-- source: internal/component/radius/client.go -- Client.readAnswers -->

## Operational notes

- **Shared secrets** are written as `$9$` values when Ze saves or commits the
  configuration. `$9$` is reversible obfuscation, not encryption: anyone who can
  read the file can recover the secret, so protect it as you protect a password.
  A secret you write in clear in a configuration file stays in clear on disk
  until Ze next rewrites that file. `ze config dump --strip-private` replaces
  secrets with `/* SECRET-DATA */`.
  <!-- source: internal/component/config/secret_text.go -- encodeSecrets -->
- **PAP, CHAP, EAP-MD5 or EAP-MSCHAPv2**, selected by `auth-method`, default
  `pap`. EAP-TLS is not offered: it needs an operator certificate and key. The
  L2TP subscriber path handles CHAP and MS-CHAPv2 for PPP sessions through its
  own code, and this leaf does not affect it.
- **Fail-open on misconfig.** If the RADIUS client cannot start (for example an
  unbindable `source-address`), the backend contributes nothing and logs an
  error rather than failing the whole AAA bundle, so local (and TACACS+) still
  authenticate and you are never locked out.

## RFC reference

- RFC 2865 -- Remote Authentication Dial In User Service (RADIUS).
  Local summary: `standards/rfc/short/rfc2865.md`.


## Related tasks

- [Limit login services](https://ze-software.net/release/master/guides/authentication/#login-service-authorization) — Select which services a user can access.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.


## Feature overview

- [RADIUS Login](https://ze-software.net/release/master/features/#feature-radius) — Authenticate administrators against a RADIUS server.


## Implementation evidence

- [RADIUS admin AAA](https://ze-software.net/release/master/reference/feature-status/#feature-radius-admin-aaa) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
