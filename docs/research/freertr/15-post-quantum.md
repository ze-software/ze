# Post-Quantum Cryptography

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr implements the two main NIST post-quantum standards in its own Java code:

- **ML-DSA** (FIPS 204, formerly CRYSTALS-Dilithium): signatures
- **ML-KEM** (FIPS 203, formerly CRYSTALS-Kyber): key encapsulation

Source files, under `src/org/freertr/cry/`:

| File | Lines | Content |
|------|-------|---------|
| `cryKeyMLDSA.java` | 1798 | ML-DSA-44, 65, 87 |
| `cryKeyMLKEM.java` | 1080 | ML-KEM-512, 768, 1024 |
| `cryKeyPQhybrid.java` | 263 | X25519 with ML-KEM-768 |

It uses them in SSH, TLS and IKE. Ze has post-quantum support in SSH, TLS, certificates
and update signing, from Go's standard library and `golang.org/x/crypto`. The two overlap
a lot, and each has something the other lacks.

## ML-DSA in freeRtr

| Parameter set | K x L | NIST level | Signature | Public key |
|---------------|-------|------------|-----------|------------|
| ML-DSA-44 | 4 x 4 | 2 | 2420 bytes | 1312 bytes |
| ML-DSA-65 | 6 x 5 | 3 | 3309 bytes | 1952 bytes |
| ML-DSA-87 | 8 x 7 | 5 | 4627 bytes | 2592 bytes |

`initMagic(int len)` selects the set, with 44, 65 or 87 used as the "key size". Signing
is the standard rejection loop, limited to 1000 attempts:

```java
while (count < 1000) {
    count++;
    y.uniformGamma1(rhoPrime, nonce++);
    // w = A*y, challenge c, z = y + c*s1
    if (z.checkNorm(DilithiumGamma1 - DilithiumBeta)) {
        continue;            // would leak the secret, try again
    }
    // hint checks
    sgn = outSig;
    return;
}
```

## ML-KEM in freeRtr

| Parameter set | K | NIST level | Public key | Ciphertext | Shared secret |
|---------------|---|------------|------------|------------|---------------|
| ML-KEM-512 | 2 | 1 | 800 bytes | 768 bytes | 32 bytes |
| ML-KEM-768 | 3 | 3 | 1184 bytes | 1088 bytes | 32 bytes |
| ML-KEM-1024 | 4 | 5 | 1568 bytes | 1568 bytes | 32 bytes |

The class fits the same generic key exchange interface as DH and ECDH, which is why
adding it to three protocols took little code:

```java
public void keyClntInit() {
    byte[][] k = kemKeygen();
    clntPub = k[0];
    clntPriv = k[1];
}

public void keyServCalc() {
    byte[][] k = kemEncrypt(clntPub);
    common = k[0];
    servPub = k[1];          // the ciphertext
}

public void keyClntCalc() {
    common = kemDecrypt(clntPriv, servPub);
}
```

## Hybrid Exchange

`cryKeyPQhybrid` runs ML-KEM-768 and X25519 together and concatenates the two secrets,
ML-KEM first. The TLS group is `0x11ec` (X25519MLKEM768) and the SSH name is
`mlkem768x25519-sha256`, where the result is hashed with SHA-256. An attacker must break
both.

## Where freeRtr Uses It

### SSH

`pack/packSshInit.java` offers key exchanges in this order: `mlkem1024-sha384`,
`mlkem768-sha256`, `mlkem512-sha256`, `mlkem768x25519-sha256`, `curve25519-sha256`, then
ECDH and DH groups. The pure ML-KEM methods come before the hybrid.

Host keys can be ML-DSA, in all three sizes.

### TLS

`pack/packTlsHndshk.java` offers groups `0x202`, `0x201`, `0x200` (pure ML-KEM, largest
first), then `0x11ec`, then X25519 and the NIST curves. ML-DSA certificates are handled
in `cry/cryCertificate.java`, and `sec/secTls.java` can build a self-signed one.

### IKE

`sec/secTransform.java` maps IKE group numbers to ML-KEM:

```java
case 35: ml.keyMakeSize(512);  return ml;
case 36: ml.keyMakeSize(768);  return ml;
case 37: ml.keyMakeSize(1024); return ml;
case 99: return new cryKeyPQhybrid();
```

ML-KEM is used directly as the only key exchange. There is no RFC 9370 additional key
exchange and no RFC 9242 intermediate exchange in the IKE code, which is how the IETF
combines ML-KEM with a classical group. Group 99 is freeRtr's own number, which only
another freeRtr will understand.

### Routing protocols

PVRP and LSRP, freeRtr's own protocols, can protect an adjacency with an SSH or TLS
session, and `rtrPvrpIface.java` and `rtrLsrpIface.java` accept an ML-DSA key for it. A
signature is made when the session starts.

### Tests

`crypt-ssh05` (SSH with ML-DSA), `crypt-tls09` (TLS with ML-DSA), `rout-pvrp21`,
`rout-pvrp22`, `rout-lsrp13` and `rout-lsrp14`. All run freeRtr against freeRtr.

## What Ze Has

| Area | Path | Post-quantum support |
|------|------|----------------------|
| SSH key exchange | `internal/component/ssh/ssh.go` | `mlkem768x25519-sha256` first |
| SSH user keys | same | ML-DSA-87, 65, 44 accepted, preferred first |
| SSH host key | same | No: the generated key is ECDSA P-384 |
| TLS servers | `internal/core/selfcert/selfcert.go` | SecP384r1MLKEM1024, then X25519MLKEM768, then classical curves |
| Certificates | `internal/component/pki` | Loads and checks ML-DSA-44, 65, 87; what Ze generates is ECDSA P-384 |
| Update signing | `pkg/updatesig` | ECDSA P-384 or ML-DSA-87 |
| IKE | `internal/component/ike/crypto/dh.go` | None: groups 14, 19, 20 only |

The TLS preference covers the web interface, REST and gRPC API, gNMI, looking glass,
fleet management, MCP and plugin connections. No release signing key is compiled in yet
(`pkg/updatesig/releasekeys/keys.go`), so update signing is ready but has no official
key.

ML-KEM and ML-DSA come from Go's standard library (`go 1.27.5`), and the SSH protocol from
`golang.org/x/crypto`, so Ze carries no
lattice code.

## Comparison

| Aspect | freeRtr | Ze |
|--------|---------|----|
| Implementation | Own Java code | Go standard library and `x/crypto` |
| SSH key exchange | Pure ML-KEM (three sizes) and hybrid | Hybrid only |
| SSH host key | ML-DSA | ECDSA P-384 |
| TLS key exchange | Pure ML-KEM and one hybrid | Two hybrids, no pure ML-KEM |
| TLS certificates | ML-DSA, can generate | ML-DSA, load only |
| IKE key exchange | ML-KEM-512, 768, 1024, and its own hybrid | None |
| Signed updates | Not checked | ECDSA or ML-DSA-87 |

## Where Each Design Helps

**freeRtr, on IPsec.** IPsec carries the traffic most exposed to "record now, decrypt
later", and freeRtr can use ML-KEM there, between two freeRtr routers at least. Ze has no
post-quantum exchange in IKE.

**Ze, on construction.** Its post-quantum exchanges are all hybrids, which keep a
classical exchange beside ML-KEM, and the code comes from maintained libraries.

Performance was not measured on either side.
