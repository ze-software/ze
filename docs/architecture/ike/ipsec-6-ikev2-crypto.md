# IKEv2 cryptographic primitives

A pure-Go primitives layer with no network input or output:
Diffie-Hellman key exchange, PRF-based key derivation, encryption and integrity,
and proposal negotiation. It maps the config algorithm names to IANA transform
IDs and to Go standard library implementations.

<!-- source: internal/component/ike/crypto/transform.go -- LookupEncryption, EncryptionTransform, PRFTransform, IntegrityTransform, DHGroupTransform -->
<!-- source: internal/component/ike/crypto/dh.go -- NewDHExchange, DHExchange.SharedSecret -->
<!-- source: internal/component/ike/crypto/prf.go -- PRF, PRFPlus -->
<!-- source: internal/component/ike/crypto/keys.go -- DeriveSKEYSEED, DeriveSKKeys, DeriveChildSAKeys, DeriveChildSAKeysPFS -->
<!-- source: internal/component/ike/crypto/cipher.go -- DecryptAESCBCRaw, ComputeIntegrity, VerifyIntegrity -->
<!-- source: internal/component/ike/engine/auth.go -- buildSKMessageCBCWithMsgID, decryptSKPayload -->
<!-- source: internal/component/ike/crypto/aead.go -- aeadTransforms, AEADICVOctets, SealIKEAEAD, OpenIKEAEAD -->
<!-- source: internal/core/ccm/ccm.go -- New, the CCM mode of RFC 3610 -->
<!-- source: internal/component/ike/crypto/proposal.go -- IKEProposal, ESPProposal, acceptEncryption, acceptPRF, acceptIntegrity -->

## RFC obligations carried by this code

- RFC 7296 Section 2.13 caps `prf+` at 255 iterations. `PRFPlus` fails
  explicitly when a derivation asks for more key material than that allows.
- The MODP 2048 prime is RFC 3526 Group 14. It must be transcribed exactly. A
  single wrong digit produces a silent key-agreement failure, which is why the
  two-peer shared-secret test exists.

<!-- source: internal/component/ike/crypto/dh.go -- modp2048Prime, modp2048Generator -->

## Decisions

**Standard library crypto only, no CGo and no external library.** The packages
used are `crypto/ecdh`, `crypto/aes`, `crypto/cipher`, `crypto/hmac` and
`math/big`.

**AES CCM is written in `internal/core/ccm`, because the standard library has no
CCM.** RFC 5282 Section 3.2 obliges an IKEv2 implementation that negotiates AES
CCM to produce its ICV, and `crypto/cipher` carries GCM alone. The mode is CTR
encryption over a CBC-MAC, specified in RFC 3610 and NIST SP 800-38C, and it is
driven by the twenty-four packet vectors of RFC 3610 Section 8 in both
directions. It sits in `internal/core` rather than beside the IKE code because
it holds no config, registers nothing, and keeps no state.

**One table decides every AEAD property, keyed on the wire Transform ID.**
`aeadTransforms` (`aead.go`) carries the salt, ICV and installable ESP IV size
for each AEAD transform, and a software mode constructor only for the IKE ciphers. Membership in it IS the
AEAD property that `EncryptionID.IsAEAD` answers. ChaCha20-Poly1305 is ESP-only:
its entry has no IKE mode, and `newIKEAEAD` refuses it. The nonce length is derived
rather than stored: the salt precedes the eight-byte IV, giving AES GCM and
ChaCha20 twelve octets and AES CCM eleven.

`EncryptionID.ESPWireSizes` projects this metadata for ESP admission and MTU
advice. The fixed-key registry carries NULL/3DES framing; AES-CBC uses the AES
implementation's block size. There is no separate MTU cipher table. AES-CCM
has no installable ESP IV size, so the same metadata refuses it at config parse
and refuses to size an inventory row naming it.

<!-- source: internal/component/ike/crypto/transform.go -- EncryptionID.ESPWireSizes -->

**AES CCM is offered for the IKE SA and refused for ESP.** RFC 5282 carries AES
CCM into the IKE SA's Encrypted payload, which Ze seals and opens in software.
An ESP SA is installed into a dataplane instead, and neither backend names an AES
CCM transform, so `EncryptionImplementedESP` (`ipsec/algorithm_support.go`)
refuses one at config parse rather than letting the Linux backend install it as
AES GCM. The `ike-aes-ccm16` interop scenario holds that split against strongSwan:
the IKE SA negotiates AES CCM and the Child SA negotiates AES GCM
(`docs/architecture/testing/interop.md`).

**ENCR_NULL is offered for ESP and refused for the IKE SA.** RFC 4303 Section 1
requires integrity-only ESP to be "negotiable in SA management protocols", and RFC 7296
Section 5 forbids ENCR_NULL as the IKE encryption algorithm. The null cipher therefore
lives in `espOnlyEncryptionRegistry` (`transform.go`), which only `LookupESPEncryption`
reads, so no IKE proposal can resolve it, and `specifiedEncryption` still leaves it out,
so `matchIKE` refuses it on the wire. `acceptESPEncryption` admits it for a Child SA
when local policy names it too and the offer carries no Key Length attribute, and
`espProposalComplete` refuses it beside AUTH_NONE (RFC 4303 Section 3.2). The
`esp-integrity-only-null` interop scenario negotiates it with strongSwan.

<!-- source: internal/component/ike/crypto/transform.go -- espOnlyEncryptionRegistry, LookupESPEncryption -->
<!-- source: internal/component/ike/crypto/proposal.go -- acceptESPEncryption, espProposalComplete -->

**ChaCha20-Poly1305 and legacy 3DES/SHA-1 are ESP-only choices.** The owner
approved both ESP combinations on 2026-10-26 without expanding the IKE control
channel. `espOnlyEncryptionRegistry` holds IDs 28 and 3 with fixed cipher key
sizes of 32 and 24 octets. Their wire Key Length is zero (attribute absent);
`FixedKeyOctets` supplies the actual derivation size, and the wire parser rejects
even a zero-valued Key Length attribute on a fixed-key transform (RFC 7296
Section 3.3.5). ChaCha20 KEYMAT adds four salt octets and uses a 16-byte tag
(RFC 7634 Section 2). 3DES keys are normalized to odd parity and rejected if
adjacent effective DES keys are equal (RFC 2451 Sections 2.2 and 2.3).

`LookupESPIntegrity` resolves SHA-1 as ID 2 with a 20-byte key and 12-byte ICV
(RFC 2404 Sections 2 and 3). Neither `LookupIntegrity` nor `LookupPRF` admits
SHA-1. Initial Child SAs and PFS rekeys read the same ESP transforms, while IKE
negotiation continues to refuse both ciphers and SHA-1 integrity.

<!-- source: internal/component/ike/crypto/keys.go -- encKeyMaterialLen, prepareChildCipherKeys, prepare3DESKey -->
<!-- source: internal/component/ike/wire/payload_sa.go -- Transform.keyLengthAllowed -->


**A flat map registry, not the registration pattern.** The algorithm set is
small and fixed: ten IKE encryption choices, three ESP-only ciphers, three PRFs,
three IKE integrity transforms, one additional ESP integrity transform and three
DH groups. A registry with `init()` hooks buys nothing at that size.

**`crypto/ecdh` for the ECP groups 19 and 20, not `crypto/elliptic`.** The ecdh
package gives the correct API directly.

**DH construction rejects unsupported group numbers before creating an exchange.**
The current production callers create exchanges through `NewDHExchange` and do
not change `GroupID` afterward, so an unnamed group reaching `SharedSecret` is a
programmer error and raises a `BUG` panic. The exported field remains mutable;
this invariant depends on those callers rather than on field encapsulation.
Nil and cleared exchanges still return `ErrClearedExchange` before group dispatch,
and the constructor still returns `ErrUnsupportedGroup` for an unsupported group.

**The crypto package names its own `IKEProposal` and `ESPProposal`.** These
shadow the config types of the same name on purpose: the package qualifier
disambiguates, and the crypto proposals are resolved transforms rather than
config references.

**An unacceptable transform is dropped, and its siblings stay on offer.** RFC 7296
Section 3.3.6 makes a transform unacceptable when the responder does not understand
it or one of its Transform Attributes. The wire parser keeps an attribute of any type
(only Key Length is defined), and the two readers of a peer's offer apply the rule:
`appendIKECombinations` for an IKE offer and `espProposalMatches` for an ESP offer drop
a transform carrying an attribute Ze does not understand and keep the other transforms
of its type. A type whose every transform was dropped refuses the proposal
(`ErrTransformUnacceptable` for IKE), because its empty list would otherwise read as a
type the peer omitted. A transform with an unknown ID stays among the alternatives and
fails its own comparison (`ErrTransformUnspecified`).

<!-- source: internal/component/ike/engine/initiator.go -- appendIKECombinations -->
<!-- source: internal/component/ike/engine/responder.go -- espProposalMatches -->
<!-- source: internal/component/ike/wire/payload_sa.go -- Transform.AttrsUnderstood -->

**An ESP offer missing a mandatory Transform Type is refused.** RFC 7296 Section
3.3.3 makes ENCR and ESN mandatory for ESP, and Section 3.3.6 makes a proposal
missing a mandatory type unacceptable. `espProposalMatches` compares the types left
after the drop above with `MandatoryTransformTypesESP`, which reads the Section 3.3.3
table in `protocolTransformTypes`, so an ESP proposal with no Extended Sequence
Numbers transform does not match. The responder then tries the peer's next proposal,
on IKE_AUTH (`selectResponderESP`), a new Child SA (`selectNewChildESP`) and a Child
SA rekey alike, and answers NO_PROPOSAL_CHOSEN when none is left. An offer that
carries ESN but not value 0 is refused too, because value 0 is the only one Ze keys.
The two refusals stay apart: the mandatory-type mask owns the presence of ESN
(Sections 3.3.3 and 3.3.6), and the value check, which runs only when the offer
carries an ESN transform, owns its value (Section 3.3.2).

<!-- source: internal/component/ike/crypto/proposal.go -- MandatoryTransformTypesESP, protocolTransformTypes -->
<!-- source: internal/component/ike/engine/responder.go -- espProposalMatches, selectResponderESP -->
<!-- source: internal/component/ike/engine/create_child.go -- selectNewChildESP -->

**The AES-CBC Encrypted payload is sealed in the engine and opened here.**
`buildSKMessageCBCWithMsgID` (`engine/auth.go`) writes a fresh IV, the IKEv2
padding and its Pad Length, encrypts in place with `crypto/cipher`'s CBC mode and
appends the integrity checksum. `decryptSKPayload` verifies that checksum first,
then `DecryptAESCBCRaw` decrypts and the Pad Length is read. IKEv2 encrypts then
MACs (RFC 7296 Section 3.14), so a peer without SK_a never reaches the padding
read, and no padding oracle is reachable. The AEAD ciphers seal and open through
`SealIKEAEAD` and `OpenIKEAEAD` (`aead.go`).

## Traps this code exists to avoid

**Key material must be cleared through the whole chain.** `SKKeys.Clear` and
`ChildSAKeys.Clear` zero their buffers and callers invoke them through `defer`.
Any new path that derives keys inherits that obligation.

**`DHExchange.Clear` cannot guarantee erasure.** It zeroes the `big.Int`, but Go
gives no secure memory wipe and the garbage collector may already hold a copy.
Treat the clear as best effort, not as a guarantee.

**MODP 2048 private keys are drawn from the range 2 to p-2.** Public key
validation rejects 0, 1 and p-1. Degenerate values are the failure this excludes.

## Certificate payload handling

The CERT and CERTREQ surfaces sit in the engine package rather than in crypto,
because they need the SA and the PKI store. RFC 7296 Section 3.6 governs all
three: the bundle encoding, the hash-and-URL form, and the ordering rule that
puts the certificate holding the AUTH key first. The obligations are quoted
inline at each producer, and the fetcher's denied-prefix list names the RFC that
reserves each range. Read the code comments there; this document does not
restate them.

<!-- source: internal/component/ike/engine/certbundle.go -- encodeCertBundle, decodeCertBundle -->
<!-- source: internal/component/ike/engine/certurl.go -- splitHashAndURL, lookupHashAndURL, certURLDenied, certURLFetcher -->
<!-- source: internal/component/ike/engine/cert_payload.go -- CERT and CERTREQ payload construction -->

### Peer certificate validation

`getRemoteCert` is the one producer of a certificate peer's identity. Every
signature method reaches it before its AUTH check. It runs five checks in
order, and any refusal ends IKE_AUTH with AUTHENTICATION_FAILED and installs no
SA:

1. **Path.** `x509.Certificate.Verify` builds the chain from the peer's leaf
   through the intermediates its CERT payloads carry to the `ca-certificate`
   anchor, and checks signatures, validity and name chaining. `KeyUsages` is
   `ExtKeyUsageAny`, because Go cannot name id-kp-ipsecIKE there and RFC 5280
   puts no extended key usage rule on a CA. Verify judges no purpose.
2. **The path rules Verify leaves out, RFC 5280 Sections 4.2.1.3, 4.2.1.10 and
   6.1.** `certpath.Conforming` drops a chain with an issuer whose key usage
   extension does not set keyCertSign, a mail address or a URI host outside the
   constraints of a CA above it, a URI with an unqualified host below a CA that
   constrains URIs, or one certificate twice. The peer is refused when no chain
   is left, and the later checks read only the chains that are
   (`docs/architecture/pki/pki-store.md`, "Certification path rules").
3. **Purpose of the leaf, RFC 4945.** A keyUsage extension that is present
   must set digitalSignature or nonRepudiation (Section 5.1.3.2). An
   extendedKeyUsage extension that is present must name id-kp-ipsecIKE
   (1.3.6.1.5.5.7.3.17) or anyExtendedKeyUsage (Section 5.1.3.12, "Otherwise,
   reject cert."). A leaf with neither extension passes. A leaf whose EKU names
   serverAuth or clientAuth alone is refused, though strongSwan and libreswan
   accept it.
4. **Revocation, RFC 5280 Section 6.1.3 (a)(3).** The source is the `crl`
   leaf-list of every `pki ca` entry whose certificate is on a chain that is
   left, matched by subject and public key (`pki.CAEntriesFor`), so a CA
   certificate the authority reissued under the same name and key still finds
   its entry. When no such entry holds a list, the peer authenticates and Ze logs
   a Warn that names the missing source, as strongSwan's default
   `revocation = relaxed` does. When any entry holds one, the check is strict
   over every chain: a revoked certificate is refused (`was revoked by`), and a
   certificate whose issuer has no current usable list is refused (`no current
   certificate revocation list`). The anchor is never checked. The judgement is
   the one EAP-TLS uses, `eap.VerifyChainsNotRevoked`, so a list one protocol
   refuses the other refuses too (`ipsec-11-interop-eap.md`).
5. **Identity.** `remote-id` binds the certificate to the configured peer.

<!-- source: internal/component/ike/engine/cert_payload.go -- getRemoteCert -->
<!-- source: internal/core/certpath/certpath.go -- Conforming -->
<!-- source: internal/core/eap/revocation.go -- VerifyChainsNotRevoked, crlSet.checkChain -->
