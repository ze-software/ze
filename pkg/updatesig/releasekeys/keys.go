// Design: docs/architecture/appliance/self-update.md -- compiled-in Ze release signing keys.
// Related: pkg/updatesig/verify.go -- ECDSA P-384 and ML-DSA-87 SSHSIG verification.

// Package releasekeys holds the compiled-in OpenSSH public keys
// (ecdsa-sha2-nistp384 or ssh-mldsa-87) used to verify official Ze binary
// update statements when no operator trusted-key is configured.
package releasekeys

import (
	"sync"

	"github.com/ze-software/ze/pkg/updatesig"
)

// compiledKeys parses the compiled-in official Ze release public keys once.
// It remains empty until official releases publish their signing keys; callers
// fail closed whenever no trusted key is available.
var compiledKeys = sync.OnceValue(func() []updatesig.PublicKey {
	rawKeys := [...]string{}
	keys := make([]updatesig.PublicKey, 0, len(rawKeys))
	for _, line := range rawKeys {
		key, err := updatesig.ParsePublicKey(line)
		if err != nil {
			panic("BUG: releasekeys: invalid compiled-in release key: " + err.Error())
		}
		keys = append(keys, key)
	}
	return keys
})

// Keys returns a fresh copy of the compiled-in Ze release public keys.
// An empty slice means no official release keys are compiled into this build;
// callers MUST fail closed unless operator trusted keys are configured.
func Keys() []updatesig.PublicKey {
	src := compiledKeys()
	out := make([]updatesig.PublicKey, len(src))
	copy(out, src)
	return out
}
