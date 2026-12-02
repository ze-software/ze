// Design: docs/architecture/appliance/self-update.md -- OpenSSH SSHSIG Ed25519 signature creation.
// Related: verify.go, statement.go -- SSHSIG verification and statement schemas.

package updatesig

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	sshsigArmorHeader = "-----BEGIN SSH SIGNATURE-----\n"
	sshsigArmorFooter = "-----END SSH SIGNATURE-----\n"
	sshsigArmorWidth  = 70
)

// SignFunc produces a raw 64-byte Ed25519 signature over data. Callers using
// an external signer such as an SSH agent wrap their agent call in a SignFunc
// so pkg/updatesig stays free of third-party imports.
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
	if len(sigBytes) != ed25519.SignatureSize {
		return nil, fmt.Errorf("signer returned %d signature bytes, want %d", len(sigBytes), ed25519.SignatureSize)
	}

	sigBlob := make([]byte, 0, 4+len(KeyTypeEd25519)+4+ed25519.SignatureSize)
	sigBlob = appendSSHString(sigBlob, []byte(KeyTypeEd25519))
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

// Sign signs message under namespace using priv, returning an OpenSSH-compatible
// armored SSHSIG blob.
func Sign(message []byte, namespace string, priv ed25519.PrivateKey) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("expected %d-byte Ed25519 private key, got %d", ed25519.PrivateKeySize, len(priv))
	}
	edPub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("private key did not yield an Ed25519 public key")
	}
	pub, err := PublicKeyFromEd25519(edPub, "")
	if err != nil {
		return nil, err
	}
	return SignWith(message, namespace, pub, func(data []byte) ([]byte, error) {
		return ed25519.Sign(priv, data), nil
	})
}

// GenerateKey generates a new Ed25519 key pair for signing Ze update statements.
func GenerateKey() (PublicKey, ed25519.PrivateKey, error) {
	edPub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return PublicKey{}, nil, err
	}
	pub, err := PublicKeyFromEd25519(edPub, "")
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
