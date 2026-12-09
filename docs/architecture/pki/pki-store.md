# The PKI certificate store

Shared certificate infrastructure: CA certificates and device certificates
loaded from config, validated at load time, and served to any consumer that
needs X.509 material. IPsec is the first consumer; TLS, SSH host certificates
and managed-device authentication can use the same store.

The package also runs the local certificate authority. It keeps one signing
pair for the life of the daemon and issues short-lived leaf certificates for
Ze's own listeners. A listener with a named certificate uses its certificate
from the store. The `pki local-ca` block selects the issuer for listeners that
use locally issued certificates.

A TLS listener that serves one of these certificates with its full chain is
[`tls-listeners.md`](tls-listeners.md).

<!-- source: internal/component/pki/store.go -- Load, Validate, Snapshot, GetCA, GetCertificate, CertCN, CAEntriesFor -->
<!-- source: internal/component/pki/tls.go -- ServerTLSMaterial, chainPEM -->
<!-- source: internal/component/pki/ca.go -- RootStore, Root, LoadOrGenerateRootFor, Root.IssueLeaf, Root.IssueLeafFor, Root.CertificatePEM, loadedRoot -->
<!-- source: internal/component/pki/local_ca_config.go -- ParseLocalCASource, LocalCASource -->
<!-- source: internal/component/pki/local_ca_source.go -- LocalCASource.Inspect, LocalCAInspection.Activate -->
<!-- source: internal/component/pki/local_ca_directory_unix.go -- readLocalCAFile, publishLocalCAFile -->
<!-- source: internal/component/pki/local_ca_legacy_unix.go -- CheckLegacyLocalCA -->
<!-- source: internal/component/pki/local_ca_issuer.go -- checkLocalCAProfile, sameCAName, Root.verifyLocalCALeaf -->
<!-- source: internal/component/pki/config.go -- ParseConfig, parseCACert, parseDeviceCert, parsePrivateKey, certificateDER, privateKeyDER, revocationListDER, verifyKeyMatchesCert -->
<!-- source: internal/component/plugin/leaf.go -- ServingLeaf, ServingLeaf.Certificate, renewalDeadline -->
<!-- source: internal/component/pki/types.go -- CACertEntry, CertificateEntry, PKIConfig, CertSummary -->
<!-- source: internal/component/pki/store.go -- CACertEntry.CRLPEM -->
<!-- source: internal/component/pki/show.go -- handleShowPKICertificates, handleShowPKICertificate, handleShowPKICertificatePEM, handleShowPKICertificateBundlePEM, handleShowPKICertificateFingerprint, handleShowPKILocalCAPEM -->
<!-- source: internal/component/pki/doctor.go -- caRootDoctorCheck, checkCARoot -->
<!-- source: internal/component/pki/register.go -- the doctor check registration -->
<!-- source: internal/component/pki/yang/ze-pki-conf.yang -- the pki config module -->

## Decisions

**A consumer names an entry, and the config checks the name.** Every leaf that
names a store entry (web, looking glass, plugin, IPsec, RPKI, geodns and AS112)
declares `ze:reference "pki-certificate"` or `ze:reference "pki-ca"`, the two
sources `internal/component/pki/pkiref/reference.go` registers. The editor completes
the entries the candidate's `pki` block defines, and a commit naming any other
is refused with the defined names. Each consumer's module can leave the build,
so a leafref from each would tie it to the pki module; one source declares
each reference once.
<!-- source: internal/component/pki/pkiref/reference.go -- certificateReference, caReference -->

**Each output form of `show pki certificate` is its own command.** The
detail, `pem`, `bundle pem` and `fingerprint` forms take structurally different
tails, so one command reading them from its arguments states its grammar in a
handler switch where no operator and no catalog can read it. Four sibling
containers, each with its own `ze:command` and its own handler, put the grammar
in the model instead, and each narrows to one entry through `| limit name <name>`.

**Private-key export requires an explicit RBAC grant and `confirm`.**
`ze-pki:show-certificate-bundle-pem` registers `NotReadOnly`,
`RequireExplicitAuthz`, and `AuditAction: audit.ActionPKIPrivateKeyExport`.
`ze-pki-cmd.yang` adds a mandatory `type empty` `confirm` leaf on `bundle/pem`.
The daemon dispatcher denies callers without an explicit `edit` grant, even
when RBAC is unconfigured or a profile sets `default-action allow`.

The handler checks `validated.Flag("confirm")` again before it reads or
marshals any key. Both allowed exports and refused attempts write a redacted
`pki-private-key-export` audit entry with zero private-key bytes.
Certificate-only `show pki certificate pem | limit name <name>` stays unguarded.
<!-- source: internal/plugins/pki-cmd/yang/ze-pki-cmd.yang -- confirm leaf on bundle pem -->
<!-- source: internal/core/audit/action_pki_private_key.go -- ActionPKIPrivateKeyExport -->

**Certificate values are PEM or base64-encoded DER.** A leaf that opens
`-----BEGIN` is read as PEM and a broken one is refused as PEM, so a truncated
paste is never reported as a base64 error. Base64 DER is the compact form and
every config written before this still loads. PEM is what the operator has:
`ze show pki local-ca pem` prints it, a `.crt` file holds it, and a leaf that
refused it made the operator strip the armor and rejoin the lines by hand.

**A CA carries the revocation lists it issued, in a `crl` leaf-list.** The list
belongs to the CA that signed it, so it lives in the `ca` block rather than in a
store of its own, and `parseCACert` refuses one another CA signed: a list pasted
under the wrong `ca` would otherwise read as a working revocation source while
answering nothing. It is a leaf-list because one CA can publish several, a
segmented CRL or a fresh one beside the outgoing one during a rollover. The
values take the same two forms every other certificate leaf takes, PEM or
base64-encoded DER.

**A CA with no list and a list that revokes nothing are different answers, and
`CACertEntry.CRLPEM` keeps them apart by answering nil for the first.** The
consumer turns on the distinction: an EAP-TLS session on TLS 1.3 refuses a peer
whose revocation status nothing can answer, and completes for one a current list
says nothing about. RFC 9190 Section 5.4 is what makes the check mandatory, and
`internal/core/eap/revocation.go` performs it for both EAP-TLS roles.

**IKE certificate authentication reads the same lists.** For each CA
certificate on a peer chain it verified, the IKE engine asks `CAEntriesFor` for
every `ca` entry holding that certificate, compared on the DER and never on the
subject, and checks the chain against all their lists (RFC 5280 Section 6.1.3).
An intermediate CA the peer sends in its CERT payloads is a revocation source
only when it is also configured as a `ca` entry with its own `crl`. When no `ca`
on the chain holds a list, the peer authenticates and Ze logs that its status
is unchecked; once one does, a revoked certificate or an issuer with no current
list refuses the peer (`docs/architecture/ike/ipsec-6-ikev2-crypto.md`, "Peer
certificate validation"). There is no IKE-level revocation leaf.

<!-- source: internal/component/pki/store.go -- CAEntriesFor, CACertEntry.CRLPEM -->

**A certificate carries the OCSP response that speaks for IT, in an
`ocsp-response` leaf.** A revocation list belongs to the CA that signed it and an
OCSP response answers about one certificate, so the two live in different blocks
and the second is a single leaf rather than a list. `parseDeviceCert` refuses a
response whose serial number is not this certificate's, for the reason the `crl`
leaf refuses another CA's list: a paste under the wrong entry would read as a
working status and answer nothing. It checks no signature, because the issuer is
not resolved at that point and RFC 6960 Section 3.2 makes judging a response the
relying party's job; Ze does that as an EAP-TLS peer
(`eap.CheckCertificateStatus`). The DER the responder signed is what is stored,
because that is what crypto/tls puts on the wire, and re-encoding a parsed
structure would not reproduce the signed bytes. The consumer is the EAP-TLS
authenticator, which RFC 9190 Section 5.4 requires to implement Certificate
Status Requests on TLS 1.3; a certificate with no response answers one with no
status, which RFC 6066 Section 8 permits.

<!-- source: internal/component/pki/config.go -- parseDeviceCert, ocspResponseDER -->

**Private key detection tries PKCS8, then SEC1, then PKCS1.** Real keys arrive
in all three encodings depending on the tool that produced them, so requiring
one format rejects valid input.

**The store is an atomic pointer swap, not a mutex.** Readers are the show
commands and the IPsec consumer; the writer is a config reload. Readers never
block the writer.

**The chain and the expiry are validated at load, not lazily.** Failing at
config load produces a better error and stops the daemon from running with a
broken certificate.

Config verification parses the candidate section through `ParseJSON` without
loading it into the live store. The section is one root-wrapped `pki` object;
an empty object represents removal. `TreeFromPluginMap` reconstructs its keyed
certificate lists and leaf-lists before `ParseConfig` validates the material.
The apply path alone calls `Load`, so a rejected candidate cannot replace the
certificates used by current sessions.
<!-- source: internal/component/pki/config_json.go -- ParseJSON -->

**Consumers read the configured store in memory, and the store writes no
file.** A consumer resolves the entry it names: `GetCertificate` for a device
certificate, `GetCA` for a CA. Where it needs a trust pool, it builds one from
the CA it named, never from every loaded CA, because a store that holds
several CAs for different purposes would otherwise make each one trusted by
every consumer. A TLS listener takes its certificate chain and key as PEM
bytes from `ServerTLSMaterial`. No consumer runs an external daemon that reads
certificate files, so the store exports none: a key written to a file would
outlive the config that held it.

**PKI is its own component, not part of ipsec.** It is shared infrastructure.
Web TLS, SSH host certificates and managed-device authentication are all
plausible consumers.

**The default source is the daemon's live store.** Without a `pki local-ca`
block, the daemon uses the root certificate and key under the ZeFS keys
`meta/ca/cert` and `meta/ca/key`. The live store follows the resolved config
folder even when starts run from different working directories. An imported
artifact can carry this pair. The store's directories are mode `0700` and its
framed files are mode `0600`. The key is unencrypted at rest and omitted from
configuration displays.

**An explicit source requires a type.** `pki local-ca type location` uses
`ca-cert.pem` and `ca-key.pem` in the absolute directory named by `location`.
The boot account must own the directory and both regular files. The reader
uses open directory and file descriptors, refuses symlinks and group or other
access, and limits each file to 1 MiB. `pki local-ca type blob` uses the `blob`
setting for one PEM CA certificate and one matching ECDSA PKCS#8 PEM private
key in either order. The blob has a 1 MiB limit. Configuration displays mask
it and plugin config views omit the whole `local-ca` block. Authorized config
files and backups can carry the reversible `$9$` encoding, so readers with
access to those bytes can recover the key. Ze warns once when startup accepts
an inline authority and tells the operator to restrict access to those files.
<!-- source: internal/component/pki/local_ca_observation.go -- PublishLocalCAObservation -->

**Inspection reads both halves before activation.** A valid pair is reused.
An unreadable or incomplete pair blocks that source and preserves any
surviving material. A genuinely empty default store or configured directory
can generate a first pair. When the location needs initial generation, the
inspection checks create access in the directory or its closest existing
parent without writing. The daemon checks for retired loose CA names under
`<cwd>/meta/ca` before generation. An entry at `cert` or `key`, or an
inconclusive check, requires the operator to verify and install the matching
pair. The check reads names only and leaves them in place.

Default generation is serialized inside the process and uses the live store's
lifetime ownership lock. Directory generation holds an exclusive lock on the
opened directory, creates missing directories at mode `0700`, and publishes
each complete, synced file at mode `0600` without replacing an existing name.
If only one file was published, the next start reports the missing half and
requires the matching backup or a known complete pair.

**The authority borrows the daemon's owned handle through a narrow interface.**
`RootStore` names `ReadFile` and `WriteFile`, which `storage.Storage`
satisfies, so the daemon passes its own handle with no adapter. A certificate
authority has no business reaching a config path, a write lock, or a version
history, so it is given none.

**Storeless stdin can use a process-lifetime authority.** This applies when
the resolved folder genuinely has no store and the config selects the default
source. It uses the same generation and historical-name checks, then retains
the authority in memory for leaf renewal until exit. Startup warns that the
authority changes on restart and names the persistence-dependent features it
cannot offer.
<!-- source: cmd/ze/hub/main.go -- run, runYANGConfig -->

**The export command answers from the active issuer.** The hub publishes the
authority it passes to its listeners and clears it at daemon teardown.
`show pki local-ca pem` presents its certificate, subject and expiry. The root
key stays inside the authority for signing.

**Doctor checks the selected local CA source after parsing.** Offline doctor
inspects it read-only and identifies the effective UID of the caller. An
eligible source with both halves absent reports `doctor-pki-ca-root-missing`.
A partial pair, unsafe permissions or unreadable material reports
`doctor-tls-invalid` with the remedy for that source. Keep any surviving half
and recover its match. Store open failures keep their storage diagnostics.
An absent default store warns that doctor cannot inspect the CA, while an
eligible storeless stdin start can still generate a process-local authority.
Where the configuration is missing, doctor can inspect the default pair if
it has resolved a store.

**The daemon answers from the start it accepted.** Runtime doctor reports the
retained public certificate fingerprint and expiry or the startup failure,
even after privileges have dropped. A diagnostic request that names another
source gets a structural verdict and `doctor-pki-ca-root-status` reports that
host readiness is unverified. Fatal startup failures also reach the last-stop
record. `doctor-pki-ca-root-legacy` names the loose path found during startup,
and `doctor-pki-ca-root-recovery` names a rollback that could not preserve
trust. The legacy guard uses the working directory of the attempted start.

<!-- source: internal/component/pki/doctor.go -- caRootDoctorCheck, checkCARoot, checkCARootWithoutConfig -->
<!-- source: internal/component/pki/local_ca_observation.go -- checkRuntimeCARoot, RecordLocalCAStartupFailure -->
<!-- test: internal/component/pki/doctor_test.go TestDoctorUsesSelectedLocalCASource -->

**The doctor warns 90 days ahead of the root's expiry, where a configured
certificate gets 30.** A configured certificate is replaced on the router that
serves it. The root is replaced on every peer that trusts it, by hand, because
Ze distributes the root manually. Ze holds no revocation for the root it ISSUES:
the `crl` leaf-list is material an external CA published for the certificates it
signed, and the internal authority publishes none.

**Issuance is INJECTED into its consumers, never imported.** This package
already reaches `internal/component/plugin/ipc` (`show.go` imports
`plugin/server`, which imports `plugin/ipc`), so a consumer importing this
package back would close a cycle. `plugin.LeafIssuer` is a plain func field, the
shape `ManagedServerConfig.TLSMaterialResolver` already uses for the same
reason, and `cmd/ze/hub/main.go` is where the two halves meet. A nil issuer is
an error at construction: there is no self-signed fallback, because a
certificate nothing issued is one no peer can validate and no operator can
rotate.

## Consequences worth knowing

- The IKE engine calls `Load` after the config parse. For X.509
  authentication it reads its own certificate with `GetCertificate`, the CA its
  peer config names with `GetCA`, and the revocation lists for a verified peer
  chain with `CAEntriesFor`.
- The YANG module registers through a schema `init()` and a blank import. No
  wiring code is needed in the program entry point.
- The show commands are RPC handlers inside the pki package, not in the shared
  show command package. The component stays self-contained.
- The private key leaf is marked sensitive, so the config parser decodes the
  reversible encoding before the PKI parser sees it. The PKI parser then reads
  the plaintext as PEM or as base64 DER, the same two forms the certificate
  leaves take.
- The health check reports degraded when a certificate expires within 30 days
  and down when one has expired. Expiry warnings are raised on the report bus
  after each load and clear when the certificate is renewed.
- The local CA generates ECDSA P-384 roots and leaves by default, while
  continuing to load existing stored P-256 roots unchanged so upgraded boxes
  preserve their distributed trust anchors.
- The root lives ten years and an issued leaf lives 24 hours. Those are the
  DEFAULTS, taken by every component that RENEWS its leaf, and such a component
  must not pick a lifetime of its own. A caller that mints once and keeps the
  result names its lifetime instead: `LoadOrGenerateRootFor` and `IssueLeafFor`
  each take a validity, and the appliance build host is that caller
  (`architecture/appliance/builder.md`). A validity of zero or less is refused,
  because a certificate that is expired when it is issued reads as a daemon that
  minted it wrong.
- `IssueLeafFor` compares the leaf's CN-only distinguished name with the complete
  CA subject. RFC 5280 Sections 4.1.2.6 and 7.1 require distinct names and use
  RFC 4518 preparation for comparison. A generated root's `Ze Local CA` subject
  collides with `ze local ca` and `Ze  Local CA`. A configured root with the same
  common name as a leaf can issue it when the root subject has another attribute.
  The appliance build host names `identity.hostname` when this guard refuses it.
- An explicit issuer must be a currently valid CA with a matching signing key
  and no unhandled critical extensions. If it carries Key Usage, that usage
  must permit certificate signing. The issuer verifies each issued leaf for TLS
  server use against the actual CA and checks the listener's host names before
  returning the certificate to the caller. The leaf lifetime ends by the CA's
  own expiry.
- A 24-hour leaf is short because it is RENEWED, not because a daemon restarts
  daily. `ServingLeaf` (`internal/component/plugin/leaf.go`) holds the leaf a
  listener presents and reissues it once two thirds of its life is spent, from
  `tls.Config.GetCertificate`, which crypto/tls calls at every handshake. The
  hub acceptor and the managed listener both serve through one. A listener that
  held a fixed certificate would present an expired one from the second day,
  with the operator's config unchanged and nothing naming the cause.
- A certificate the operator NAMED is never reissued. `plugin/hub/server/certificate`
  resolves through the store and is answered unchanged, because that material is
  the operator's and renewing it is a store operation.
- A validity given to `LoadOrGenerateRootFor` applies to a root it GENERATES. A
  root the store already holds keeps the lifetime it was created with, so
  changing the value never shortens a root peers already trust.
- Every certificate the authority issues backdates `NotBefore` by five minutes,
  because a peer whose clock is ahead refuses a freshly issued leaf as not yet
  valid, and a booting router is ahead until its first NTP correction.
- Every certificate draws a random 128-bit serial. There is no ledger:
  uniqueness per issuer is the whole requirement.
- The root signs leaves directly. An intermediate exists so a root can be kept
  offline, and Ze's root is on the machine that signs with it.

<!-- source: internal/component/pki/health.go -- the pki health check and expiry warnings -->

## Traps this code exists to avoid

**A YANG list is built with the list-entry API, not with nested containers.** A
test that builds list entries with the container accessor produces a tree whose
list getter returns nil. Always add list entries as list entries.

**Key size needs an explicit type switch.** RSA, ECDSA, Ed25519, Ed448, and
ML-DSA (`ML-DSA-44`, `ML-DSA-65`, `ML-DSA-87`) public keys have no common size
method. ECDSA reads the curve parameter bit size; ML-DSA reads
`pub.Parameters().PublicKeySize() * 8` and reports the parameter set name via
`pub.Parameters().String()`.

**An Ed25519 private key in Go is a 64-byte seed.** The public key is the second
half of the slice. Do not take the public key through the interface method and
type-assert it for comparison; use the slice directly.
