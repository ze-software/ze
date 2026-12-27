# OPENCONFIG-GNMI-AUTHENTICATION - gNMI Authentication and Encryption

gNMI target authentication and transport encryption. Every requirement listed for OPENCONFIG-GNMI-AUTHENTICATION, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 13 | of 20 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 20 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 20 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 20 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 28 | 28 of 28 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 5 | of 20 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 20 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 20 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 20 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 20 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 20 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 20 | of 24 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 20 mandatory requirements: they add up to 20. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | bad | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | warn | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | gNMI target authentication and transport encryption |
| Automatic checks | Included |
| Requirements | 24 |
| Mandatory requirements (MUST level) | 20 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 5 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 28 |
| Tests linked to requirements | 28 |
| Recorded audit verdicts | 0 |
| Fault test records | 28 |
| Summary | `standards/rfc/short/openconfig-gnmi-authentication.md` |
| Requirement table | `standards/rfc/requirements/openconfig-gnmi-authentication.md` |
| RFC text | `standards/rfc/full/openconfig-gnmi-authentication.txt` |

## Automatic checks

Included in automatic checks: The authentication and encryption contract a gNMI target obeys, and Ze's gNMI server (internal/component/gnmi) is a gNMI target. The text has no numbered sections and states its obligations in lowercase prose and imperative requirement bullets, so every row anchors to `x` and the sign-off is a prose walk. Every MUST-level row is classified. Server TLS material (OPENCONFIG-GNMI-AUTHENTICATION-x-2), the single gNMI service (x-6), gRPC authentication (x-8), TLS 1.2 on the channel (x-9, x-10), no clear-text fallback (x-12), stream-level rather than per-message authentication (x-21) and telemetry on an authenticated channel (x-22) are met on the default configuration with tagged tests in `internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go`. The username and password and AAA rows (x-4, x-5, x-17, x-18, x-19, x-20, x-23) are implemented in default `auth-mode user` with tagged tests in `internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go`; the mutual TLS client certificate and bundle rows (the client certificate half of x-3, and x-13, x-14, x-15, x-16) remain gaps owned by plan/post-release/features/spec-mgmt-mtls-client-certificate.md.

## Published support status

**Area:** gNMI target authentication and transport encryption

**Test verification:** 15 of 20 MUST proven

**Evidence:** unit 15

**Unmet:** OPENCONFIG-GNMI-AUTHENTICATION-x-13, OPENCONFIG-GNMI-AUTHENTICATION-x-14, OPENCONFIG-GNMI-AUTHENTICATION-x-15, OPENCONFIG-GNMI-AUTHENTICATION-x-16, OPENCONFIG-GNMI-AUTHENTICATION-x-3


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 13 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 7 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 1 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **20** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (13):** [`OPENCONFIG-GNMI-AUTHENTICATION-x-2`](#openconfig-gnmi-authentication-x-2), [`OPENCONFIG-GNMI-AUTHENTICATION-x-4`](#openconfig-gnmi-authentication-x-4), [`OPENCONFIG-GNMI-AUTHENTICATION-x-5`](#openconfig-gnmi-authentication-x-5), [`OPENCONFIG-GNMI-AUTHENTICATION-x-8`](#openconfig-gnmi-authentication-x-8), [`OPENCONFIG-GNMI-AUTHENTICATION-x-9`](#openconfig-gnmi-authentication-x-9), [`OPENCONFIG-GNMI-AUTHENTICATION-x-10`](#openconfig-gnmi-authentication-x-10), [`OPENCONFIG-GNMI-AUTHENTICATION-x-12`](#openconfig-gnmi-authentication-x-12), [`OPENCONFIG-GNMI-AUTHENTICATION-x-17`](#openconfig-gnmi-authentication-x-17), [`OPENCONFIG-GNMI-AUTHENTICATION-x-18`](#openconfig-gnmi-authentication-x-18), [`OPENCONFIG-GNMI-AUTHENTICATION-x-19`](#openconfig-gnmi-authentication-x-19), [`OPENCONFIG-GNMI-AUTHENTICATION-x-20`](#openconfig-gnmi-authentication-x-20), [`OPENCONFIG-GNMI-AUTHENTICATION-x-22`](#openconfig-gnmi-authentication-x-22), [`OPENCONFIG-GNMI-AUTHENTICATION-x-23`](#openconfig-gnmi-authentication-x-23)

**Annotated (including scoped evidence) (7):** [`OPENCONFIG-GNMI-AUTHENTICATION-x-3`](#openconfig-gnmi-authentication-x-3), [`OPENCONFIG-GNMI-AUTHENTICATION-x-6`](#openconfig-gnmi-authentication-x-6), [`OPENCONFIG-GNMI-AUTHENTICATION-x-13`](#openconfig-gnmi-authentication-x-13), [`OPENCONFIG-GNMI-AUTHENTICATION-x-14`](#openconfig-gnmi-authentication-x-14), [`OPENCONFIG-GNMI-AUTHENTICATION-x-15`](#openconfig-gnmi-authentication-x-15), [`OPENCONFIG-GNMI-AUTHENTICATION-x-16`](#openconfig-gnmi-authentication-x-16), [`OPENCONFIG-GNMI-AUTHENTICATION-x-21`](#openconfig-gnmi-authentication-x-21)

**Derived from other rows (1):** [`OPENCONFIG-GNMI-AUTHENTICATION-x-1`](#openconfig-gnmi-authentication-x-1)

## Figures

- **MUST bar**: Ze verified 15, Not built 5
- **Overview bar**: Ze MUST verified 15, Not assessed 3, Not built 5

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 20 |
| MUST rows kept (the MUST bar) | 20 |
| Ze verified | 15 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 5 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 3 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 3 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/openconfig-gnmi-authentication.json](../../../../../data/rfc/openconfig-gnmi-authentication.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `OPENCONFIG-GNMI-AUTHENTICATION-x-1` | Network devices managed by the gRPC Network Management Interface ([gNMI](https://github.com/openconfig/reference/blob/master/rpc/gnmi/gnmi-specification.md)) must support secure bidirectional communication over a [gRPC](http://www.grpc.io/) channel, along with standard authorization and accounting of all management operations. | MUST | x | **positive:** no positive test. **negative:** no negative test. **{rollup}:** OPENCONFIG-GNMI-AUTHENTICATION-x-9, OPENCONFIG-GNMI-AUTHENTICATION-x-10, OPENCONFIG-GNMI-AUTHENTICATION-x-12, OPENCONFIG-GNMI-AUTHENTICATION-x-18, OPENCONFIG-GNMI-AUTHENTICATION-x-19; the Background sentence states the aim the Encryption and Credentials rows make concrete, so it asserts nothing of its own. **derived:** met |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-2` | Allow installation of an X.509 PEM certificate and private key to enable server authentication for the TLS connection. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthServerCertKeyInstallation`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L144). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthServerCertKeyInstallation`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L145) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-3` | Verify that certificates are valid on both sides and authenticate either with the gRPC-contained user and password, or the CN in the client certificate. | MUST | x | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/component/gnmi/auth.go checkUserAuth authenticates with gRPC metadata username and password, but internal/component/gnmi/tls.go loadTLSCredentials builds a server-only tls.Config with no ClientAuth and no ClientCAs so Ze does not verify client certificates or authenticate by client certificate CN; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-4` | Accept username / password credentials for authentication operations. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthUsernamePassword`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L52). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthUsernamePassword`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L53) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-5` | Accept username to authorize operations against the device's standard AAA (generally, TACACS) mechanisms. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthUsernameAuthorizesOperations`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L95). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthUsernameAuthorizesOperations`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L96) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-6` | Use a single gRPC endpoint service for all operations (with separate RPCs supporting configuration and telemetry operations). | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthSingleServiceEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L226). **negative:** no negative test. **{single-polarity}:** internal/component/gnmi/server.go::Server.Serve registers exactly one gRPC service (gnmi.gNMI) via gpb.RegisterGNMIServer exposing Capabilities, Get, Set, and Subscribe on one endpoint, and no client input can select a second gRPC service to test negatively |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-8` | Leverage [gRPC authentication](http://www.grpc.io/docs/guides/auth.html) support. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthLeveragesGRPCAuth`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L311). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthLeveragesGRPCAuth`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L312) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-9` | All communication between gRPC client and server must be encrypted by TLS (TLS 1.2). | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthTLS12Encryption`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L417). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthTLS12Encryption`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L418) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-10` | The gRPC channel must be in an encrypted state before it is considered usable. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthEncryptedBeforeUsable`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L498). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthEncryptedBeforeUsable`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L499) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-12` | Fallback to unencrypted communication is prohibited. | MUST NOT | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthNoUnencryptedFallback`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L592). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthNoUnencryptedFallback`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L593) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-13` | The network element will perform certificate based validation of the connecting network management system to ensure the endpoint is an authorized entity. | MUST | x | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/component/gnmi/tls.go loadTLSCredentials sets no ClientAuth, so the handshake never asks for a client certificate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-14` | The target must provide a means for the operator to install a certificate bundle on the network element | MUST | x | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/component/gnmi/yang/ze-gnmi-conf.yang holds a server certificate and key and no CA bundle leaf; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-15` | the target must use the supplied bundle to validate incoming connections to the network element. | MUST | x | **positive:** no positive test. **negative:** no negative test. **{gap}:** no bundle exists, and internal/component/gnmi/tls.go loadTLSCredentials sets no ClientCAs to validate an incoming connection against; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-16` | The target must support a process to periodically rotate the keyfile/certificate bundle. | MUST | x | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/component/gnmi/server.go Serve reads the certificate and key once through loadTLSCredentials, so a rotated file takes effect only after a restart of ze, and there is no client bundle to rotate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md, which rotates the listener TLS material the way docs/architecture/pki/tls-listeners.md describes |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-17` | Configuration operations carried over the encrypted connection will carry credentials (username/password) in the metadata of each gRPC message. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthEncryptedConfigMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L161). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthEncryptedConfigMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L162) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-18` | Configuration changes require a user with Read-Write permission. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthConfigChangesRequireReadWrite`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L220). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthConfigChangesRequireReadWrite`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L221) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-19` | The target will use these credentials to authorize the configuration operation using currently available AAA methods on the network element. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthSetAuthorizesViaAAA`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L282). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthSetAuthorizesViaAAA`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L283) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-20` | The network element uses the local AAA configuration to determine where and what type of AAA request to issue. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthUsesLocalAAAConfig`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L345). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthUsesLocalAAAConfig`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L346) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-21` | Each telemetry message will not be authenticated with a username/password, as this is redundant and will not be a performant solution. | MUST NOT | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthNoPerMessageTelemetryAuth`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L641). **negative:** no negative test. **{single-polarity}:** internal/component/gnmi/auth.go::Server.authStreamInterceptor authenticates a Subscribe stream once at stream open and internal/component/gnmi/subscribe.go::Server.handleSubscribeStream delivers every telemetry Notification without calling Authenticator.Authenticate per message, so no client input triggers per-message username/password authentication to test negatively |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-22` | Each telemetry message will only be carried over the encrypted gRPC streaming channel which was previously authenticated. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthTelemetryOverAuthenticatedTLSStream`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L703). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthTelemetryOverAuthenticatedTLSStream`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L704) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-23` | Telemetry <code><em>Subscribe()</em></code> RPCs require a username/password credential inside the metadata. | MUST | x | **positive:** `unit/verify` [`TestOpenConfigGNMIAuthSubscribeRequiresMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L400). **negative:** `unit/verify` [`TestOpenConfigGNMIAuthSubscribeRequiresMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L401) |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-11` | If the client and server are unable to negotiate an encrypted channel, the channel establishment should fail with an error. | SHOULD | x | **positive:** no positive test. **negative:** no negative test |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-24` | The Subscribe and Get RPCs do not make configuration changes to a device and thus should be allowed for users with Read-Only or Read-Write permissions. | SHOULD | x | **positive:** no positive test. **negative:** no negative test |
| `OPENCONFIG-GNMI-AUTHENTICATION-x-7` | Each client (e.g., telemetry collector or configuration system) may open a separate channel with its own authentication credentials. | MAY | x | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`OPENCONFIG-GNMI-AUTHENTICATION-x-1`](#openconfig-gnmi-authentication-x-1) Network devices managed by the gRPC Network Management Interface ([gNMI](https://github.com/openconfig/reference/blob/master/rpc/gnmi/gnmi-specification.md)) must support secure bidirectional communication over a [gRPC](http://www.grpc.io/) channel, along with standard authorization and accounting of all management operations. | no test | no test carries this requirement id; annotated {rollup}: OPENCONFIG-GNMI-AUTHENTICATION-x-9, OPENCONFIG-GNMI-AUTHENTICATION-x-10, OPENCONFIG-GNMI-AUTHENTICATION-x-12, OPENCONFIG-GNMI-AUTHENTICATION-x-18, OPENCONFIG-GNMI-AUTHENTICATION-x-19; the Background sentence states the aim the Encryption and Credentials rows make concrete, so it asserts nothing of its own |
| [`OPENCONFIG-GNMI-AUTHENTICATION-x-3`](#openconfig-gnmi-authentication-x-3) Verify that certificates are valid on both sides and authenticate either with the gRPC-contained user and password, or the CN in the client certificate. | {gap}, no test | internal/component/gnmi/auth.go checkUserAuth authenticates with gRPC metadata username and password, but internal/component/gnmi/tls.go loadTLSCredentials builds a server-only tls.Config with no ClientAuth and no ClientCAs so Ze does not verify client certificates or authenticate by client certificate CN; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| [`OPENCONFIG-GNMI-AUTHENTICATION-x-13`](#openconfig-gnmi-authentication-x-13) The network element will perform certificate based validation of the connecting network management system to ensure the endpoint is an authorized entity. | {gap}, no test | internal/component/gnmi/tls.go loadTLSCredentials sets no ClientAuth, so the handshake never asks for a client certificate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| [`OPENCONFIG-GNMI-AUTHENTICATION-x-14`](#openconfig-gnmi-authentication-x-14) The target must provide a means for the operator to install a certificate bundle on the network element | {gap}, no test | internal/component/gnmi/yang/ze-gnmi-conf.yang holds a server certificate and key and no CA bundle leaf; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| [`OPENCONFIG-GNMI-AUTHENTICATION-x-15`](#openconfig-gnmi-authentication-x-15) the target must use the supplied bundle to validate incoming connections to the network element. | {gap}, no test | no bundle exists, and internal/component/gnmi/tls.go loadTLSCredentials sets no ClientCAs to validate an incoming connection against; plan/post-release/features/spec-mgmt-mtls-client-certificate.md |
| [`OPENCONFIG-GNMI-AUTHENTICATION-x-16`](#openconfig-gnmi-authentication-x-16) The target must support a process to periodically rotate the keyfile/certificate bundle. | {gap}, no test | internal/component/gnmi/server.go Serve reads the certificate and key once through loadTLSCredentials, so a rotated file takes effect only after a restart of ze, and there is no client bundle to rotate; plan/post-release/features/spec-mgmt-mtls-client-certificate.md, which rotates the listener TLS material the way docs/architecture/pki/tls-listeners.md describes |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-1`](#openconfig-gnmi-authentication-x-1)

Network devices managed by the gRPC Network Management Interface ([gNMI](https://github.com/openconfig/reference/blob/master/rpc/gnmi/gnmi-specification.md)) must support secure bidirectional communication over a [gRPC](http://www.grpc.io/) channel, along with standard authorization and accounting of all management operations.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries OPENCONFIG-GNMI-AUTHENTICATION-x-1, so there is no linked test.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-2`](#openconfig-gnmi-authentication-x-2)

Allow installation of an X.509 PEM certificate and private key to enable server authentication for the TLS connection.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthServerCertKeyInstallation`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L145) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthServerCertKeyInstallation`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L144) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-3`](#openconfig-gnmi-authentication-x-3)

Verify that certificates are valid on both sides and authenticate either with the gRPC-contained user and password, or the CN in the client certificate.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries OPENCONFIG-GNMI-AUTHENTICATION-x-3, so there is no linked test.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-4`](#openconfig-gnmi-authentication-x-4)

Accept username / password credentials for authentication operations.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthUsernamePassword`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L53) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthUsernamePassword`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L52) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-5`](#openconfig-gnmi-authentication-x-5)

Accept username to authorize operations against the device's standard AAA (generally, TACACS) mechanisms.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthUsernameAuthorizesOperations`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L96) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthUsernameAuthorizesOperations`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L95) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-6`](#openconfig-gnmi-authentication-x-6)

Use a single gRPC endpoint service for all operations (with separate RPCs supporting configuration and telemetry operations).

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestOpenConfigGNMIAuthSingleServiceEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L226) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-8`](#openconfig-gnmi-authentication-x-8)

Leverage [gRPC authentication](http://www.grpc.io/docs/guides/auth.html) support.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthLeveragesGRPCAuth`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L312) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthLeveragesGRPCAuth`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L311) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-9`](#openconfig-gnmi-authentication-x-9)

All communication between gRPC client and server must be encrypted by TLS (TLS 1.2).

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthTLS12Encryption`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L418) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthTLS12Encryption`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L417) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-10`](#openconfig-gnmi-authentication-x-10)

The gRPC channel must be in an encrypted state before it is considered usable.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthEncryptedBeforeUsable`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L499) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthEncryptedBeforeUsable`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L498) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-12`](#openconfig-gnmi-authentication-x-12)

Fallback to unencrypted communication is prohibited.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthNoUnencryptedFallback`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L593) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthNoUnencryptedFallback`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L592) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-13`](#openconfig-gnmi-authentication-x-13)

The network element will perform certificate based validation of the connecting network management system to ensure the endpoint is an authorized entity.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries OPENCONFIG-GNMI-AUTHENTICATION-x-13, so there is no linked test.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-14`](#openconfig-gnmi-authentication-x-14)

The target must provide a means for the operator to install a certificate bundle on the network element

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries OPENCONFIG-GNMI-AUTHENTICATION-x-14, so there is no linked test.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-15`](#openconfig-gnmi-authentication-x-15)

the target must use the supplied bundle to validate incoming connections to the network element.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries OPENCONFIG-GNMI-AUTHENTICATION-x-15, so there is no linked test.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-16`](#openconfig-gnmi-authentication-x-16)

The target must support a process to periodically rotate the keyfile/certificate bundle.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries OPENCONFIG-GNMI-AUTHENTICATION-x-16, so there is no linked test.

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-17`](#openconfig-gnmi-authentication-x-17)

Configuration operations carried over the encrypted connection will carry credentials (username/password) in the metadata of each gRPC message.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthEncryptedConfigMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L162) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthEncryptedConfigMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L161) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-18`](#openconfig-gnmi-authentication-x-18)

Configuration changes require a user with Read-Write permission.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthConfigChangesRequireReadWrite`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L221) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthConfigChangesRequireReadWrite`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L220) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-19`](#openconfig-gnmi-authentication-x-19)

The target will use these credentials to authorize the configuration operation using currently available AAA methods on the network element.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthSetAuthorizesViaAAA`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L283) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthSetAuthorizesViaAAA`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L282) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-20`](#openconfig-gnmi-authentication-x-20)

The network element uses the local AAA configuration to determine where and what type of AAA request to issue.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthUsesLocalAAAConfig`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L346) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthUsesLocalAAAConfig`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L345) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-21`](#openconfig-gnmi-authentication-x-21)

Each telemetry message will not be authenticated with a username/password, as this is redundant and will not be a performant solution.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestOpenConfigGNMIAuthNoPerMessageTelemetryAuth`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L641) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-22`](#openconfig-gnmi-authentication-x-22)

Each telemetry message will only be carried over the encrypted gRPC streaming channel which was previously authenticated.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthTelemetryOverAuthenticatedTLSStream`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L704) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthTelemetryOverAuthenticatedTLSStream`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_transport_test.go#L703) | unit/verify | revert, verified |

### [`OPENCONFIG-GNMI-AUTHENTICATION-x-23`](#openconfig-gnmi-authentication-x-23)

Telemetry <code><em>Subscribe()</em></code> RPCs require a username/password credential inside the metadata.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenConfigGNMIAuthSubscribeRequiresMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L401) | unit/verify | revert, verified |
| positive | [`TestOpenConfigGNMIAuthSubscribeRequiresMetadata`](https://github.com/ze-software/ze/blob/main/internal/component/gnmi/openconfig_gnmi_authentication_auth_test.go#L400) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-11-29 |
| Register | prose |
| Source | standards/rfc/full/openconfig-gnmi-authentication.txt |
| Source fingerprint | 307f04ebf0f9ed94 |
| Record | standards/rfc/extraction/openconfig-gnmi-authentication.json |
| Mapped sentences | 3 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 3 | reviewed | not stated |

### Excluded sentences

The review of OPENCONFIG-GNMI-AUTHENTICATION excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes OPENCONFIG-GNMI-AUTHENTICATION, so its obligations are stated where they were written.
