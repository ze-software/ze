// Design: docs/architecture/appliance/self-update.md -- OpenSSH SSHSIG signature creation.
// Related: verify.go, statement.go -- SSHSIG verification and statement schemas.

package updatesig

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
)

const (
	sshsigArmorHeader = "-----BEGIN SSH SIGNATURE-----\n"
	sshsigArmorFooter = "-----END SSH SIGNATURE-----\n"
	sshsigArmorWidth  = 70
)

// SignFunc produces the SSH wire inner signature payload over data (the
// PROTOCOL.sshsig preimage): mpint(r) || mpint(s) for ecdsa-sha2-nistp384, or
// the 4627-byte pure ML-DSA-87 signature for ssh-mldsa-87. Callers using an
// external signer such as an SSH agent return sig.Blob from agent.Sign so
// pkg/updatesig stays free of third-party imports.
type SignFunc func(data []byte) ([]byte, error)

// SignPreimage returns the exact PROTOCOL.sshsig signed-data preimage over
// message for namespace using sha512 and an empty reserved string.
func SignPreimage(message []byte, namespace string) []byte {
	msgHash := sha512.Sum512(message)
	return buildPreimage(namespace, nil, msgHash[:])
}

// SignWith signs message under namespace using pub and signFn, returning an
// OpenSSH-compatible armored SSHSIG blob wrapped at 70 columns.
func SignWith(message []byte, namespace string, pub PublicKey, signFn SignFunc) ([]byte, error) {
	if namespace == "" {
		return nil, errors.New("SSHSIG namespace is required")
	}
	if len(namespace) > MaxSignatureBytes {
		return nil, fmt.Errorf("SSHSIG namespace length %d exceeds maximum %d", len(namespace), MaxSignatureBytes)
	}
	if !pub.IsValid() {
		return nil, fmt.Errorf("%w: signing public key is invalid", ErrMalformedPublicKey)
	}
	if signFn == nil {
		return nil, errors.New("signing callback is nil")
	}

	preimage := SignPreimage(message, namespace)
	sigBytes, err := signFn(preimage)
	if err != nil {
		return nil, err
	}
	if err := pub.impl.validateSignatureBlob(sigBytes); err != nil {
		return nil, fmt.Errorf("signer returned invalid %s signature: %w", pub.Type(), err)
	}

	keyType := pub.Type()
	sigBlob := make([]byte, 0, 4+len(keyType)+4+len(sigBytes))
	sigBlob = appendSSHString(sigBlob, []byte(keyType))
	sigBlob = appendSSHString(sigBlob, sigBytes)

	wireSize := len(sshsigMagic) + 4 +
		4 + len(pub.blob) +
		4 + len(namespace) +
		4 +
		4 + len(sshsigHashSHA512) +
		4 + len(sigBlob)
	wire := make([]byte, 0, wireSize)
	wire = append(wire, sshsigMagic...)
	wire = binary.BigEndian.AppendUint32(wire, sshsigVersion)
	wire = appendSSHString(wire, pub.blob)
	wire = appendSSHString(wire, []byte(namespace))
	wire = appendSSHString(wire, nil)
	wire = appendSSHString(wire, []byte(sshsigHashSHA512))
	wire = appendSSHString(wire, sigBlob)

	return armorSSHSIG(wire), nil
}

// NewSigner validates priv as an accepted update signing private key
// (*ecdsa.PrivateKey on NIST P-384 or *mldsa.PrivateKey on ML-DSA-87) and
// returns its PublicKey (with optional single-line comment) and a SignFunc
// producing SSH wire inner signature bytes over the SSHSIG preimage.
func NewSigner(priv crypto.Signer, comment string) (PublicKey, SignFunc, error) {
	if priv == nil {
		return PublicKey{}, nil, fmt.Errorf("%w: signing private key is nil", ErrMalformedPublicKey)
	}
	switch k := priv.(type) {
	case *ecdsa.PrivateKey:
		pub, err := PublicKeyFromECDSA(&k.PublicKey, comment)
		if err != nil {
			return PublicKey{}, nil, err
		}
		signFn := func(preimage []byte) ([]byte, error) {
			digest := sha512.Sum384(preimage)
			r, s, signErr := ecdsa.Sign(rand.Reader, k, digest[:])
			if signErr != nil {
				return nil, signErr
			}
			var out []byte
			out = appendSSHMPInt(out, r)
			out = appendSSHMPInt(out, s)
			return out, nil
		}
		return pub, signFn, nil
	case *mldsa.PrivateKey:
		pub, err := PublicKeyFromMLDSA87(k.PublicKey(), comment)
		if err != nil {
			return PublicKey{}, nil, err
		}
		signFn := func(preimage []byte) ([]byte, error) {
			// Pure ML-DSA-87 with empty context per draft-sfluhrer-ssh-mldsa-08 Sections 6 and 8.
			return k.Sign(rand.Reader, preimage, nil)
		}
		return pub, signFn, nil
	default:
		return PublicKey{}, nil, &UnsupportedKeyTypeError{KeyType: describeUnsupportedPrivateKey(priv)}
	}
}

func describeUnsupportedPrivateKey(priv crypto.Signer) string {
	switch k := priv.(type) {
	case ed25519.PrivateKey, *ed25519.PrivateKey:
		return "ssh-ed25519"
	case *rsa.PrivateKey:
		return "ssh-rsa"
	default:
		return reflect.TypeOf(k).String()
	}
}

// Sign signs message under namespace using priv (*ecdsa.PrivateKey on P-384 or
// *mldsa.PrivateKey on ML-DSA-87), returning an OpenSSH-compatible armored
// SSHSIG blob.
func Sign(message []byte, namespace string, priv crypto.Signer) ([]byte, error) {
	pub, signFn, err := NewSigner(priv, "")
	if err != nil {
		return nil, err
	}
	return SignWith(message, namespace, pub, signFn)
}

// GenerateKey generates a new ECDSA P-384 key pair for signing Ze update
// statements. ECDSA P-384 is the default because OpenSSH ssh-keygen -Y and
// SSH agents interoperate with ecdsa-sha2-nistp384 today.
func GenerateKey() (PublicKey, *ecdsa.PrivateKey, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return PublicKey{}, nil, err
	}
	pub, err := PublicKeyFromECDSA(&priv.PublicKey, "")
	if err != nil {
		return PublicKey{}, nil, err
	}
	return pub, priv, nil
}

// GenerateMLDSA87Key generates a new FIPS 204 ML-DSA-87 key pair for signing
// Ze update statements.
func GenerateMLDSA87Key() (PublicKey, *mldsa.PrivateKey, error) {
	priv, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		return PublicKey{}, nil, err
	}
	pub, err := PublicKeyFromMLDSA87(priv.PublicKey(), "")
	if err != nil {
		return PublicKey{}, nil, err
	}
	return pub, priv, nil
}

func armorSSHSIG(wire []byte) []byte {
	b64Len := base64.StdEncoding.EncodedLen(len(wire))
	b64 := make([]byte, b64Len)
	base64.StdEncoding.Encode(b64, wire)

	lineCount := (b64Len + sshsigArmorWidth - 1) / sshsigArmorWidth
	out := make([]byte, 0, len(sshsigArmorHeader)+b64Len+lineCount+len(sshsigArmorFooter))
	out = append(out, sshsigArmorHeader...)
	for off := 0; off < b64Len; off += sshsigArmorWidth {
		end := min(off+sshsigArmorWidth, b64Len)
		out = append(out, b64[off:end]...)
		out = append(out, '\n')
	}
	out = append(out, sshsigArmorFooter...)
	return out
}
