# IKEv2 Cryptographic Primitives

## Meta

| Field | Value |
|-------|-------|
| Name | IKEv2 Cryptographic Primitives |
| Kind | library |
| Subsystem | ipsec |
| Scope | complete |
| Level | experimental |
| Components | internal/component/ike/crypto |
| Real-path tests | test/ipsec/ipsec-sa-installed.ci |
| Interop | ipsec/ike-aes-ccm16, ipsec/psk-site-to-site |
| RFCs | rfc7296 |
| Docs | docs/guide/ipsec.md |
| Doc review | 2026-12-31: the encryption, PRF, integrity and DH registries in `transform.go` hold the algorithms described, and the guide keeps the ESP-only ciphers out of the IKE SA. Earlier, 2026-11-28: The ESP-only cipher and integrity registries in crypto/transform.go keep NULL, 3DES and ChaCha20-Poly1305 out of IKE proposals. crypto/keys.go separates IKE and Child SA key derivation. |
| Defect review | 2026-10-07: audit found no open immediate spec against the primitives; the ESN-in-IKE_SA question is held in an open spec not yet confirmed against a peer; journal rows naming a Component, not each re-verified here: feature-test-missing-build-tag.md:4, silent-fall-through.md:58 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

DH groups 14 (MODP 2048), 19 (ECP 256) and 20 (ECP 384), PRF (SHA-256/384/512), integrity (HMAC-SHA-256/384/512), encryption (AES-CBC, AES-GCM-16 128/256, and AES-CCM 8/12/16 for the IKE SA only; for ESP only, NULL encryption with an integrity algorithm, `chacha20poly1305`, and legacy `3des` with `sha1`, none of which the IKE SA accepts), SKEYSEED derivation, key expansion (RFC 7296 Section 2.14). <!-- source: internal/component/ike/crypto/ -- cryptographic primitives -->
