// Design: docs/architecture/appliance/builder.md -- rekey tests for per-instance image signing keys.

package appliance

import (
	"os"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/updatesig"
)

// TestRekeyReencryptsImageSigningKey verifies that `ze appliance rekey`
// re-encrypts secrets/image-signing.key alongside update.token and TLS keys,
// and skips cleanly when an appliance uses an SSH agent key with no local
// private key file.
// VALIDATES: image-signing.key passphrase rotation and agent-key rekey skip.
// PREVENTS: image signing key remaining sealed under an old passphrase after rekey.
func TestRekeyReencryptsImageSigningKey(t *testing.T) {
	t.Run("local key re-encrypted", func(t *testing.T) {
		dir := initTestAppliance(t, "rekey-sig", []byte("old-pass"))
		baseDir = dir

		t.Setenv("ZE_APPLIANCE_PASSPHRASE", "old-pass")
		t.Setenv("ZE_APPLIANCE_NEW_PASSPHRASE", "new-pass")
		env.ResetCache()

		if code := runRekey([]string{"rekey-sig"}); code != exitOK {
			t.Fatalf("rekey returned %d, want 0", code)
		}

		keyPath := secretFilePath(dir, "rekey-sig", imageSigningKeyFile)
		if _, err := readSecret(keyPath, []byte("old-pass")); err == nil {
			t.Error("image-signing.key still decrypts under old passphrase")
		}

		signer, cleanup, err := loadInstanceSigner(dir, "rekey-sig", []byte("new-pass"))
		if err != nil {
			t.Fatalf("loadInstanceSigner with new passphrase: %v", err)
		}
		defer cleanup()

		sig, err := updatesig.SignWith([]byte("rekey-proof"), updatesig.NamespaceImage, signer.pub, signer.signFn)
		if err != nil {
			t.Fatalf("sign after rekey: %v", err)
		}
		trusted, err := loadTrustedImageKeys(AppliancePath(dir, "rekey-sig"), "rekey-sig")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := updatesig.Verify([]byte("rekey-proof"), sig, updatesig.NamespaceImage, trusted); err != nil {
			t.Fatalf("verify signature after rekey: %v", err)
		}
	})

	t.Run("agent key instance skips absent local key cleanly", func(t *testing.T) {
		dir := initTestAppliance(t, "rekey-agent", []byte("old-pass"))
		baseDir = dir

		agentPub, _, err := updatesig.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := configureAgentSigningKey(dir, "rekey-agent", agentPub.AuthorizedKey(), false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(secretFilePath(dir, "rekey-agent", imageSigningKeyFile)); !os.IsNotExist(err) {
			t.Fatalf("expected no local image-signing.key, got stat err = %v", err)
		}

		t.Setenv("ZE_APPLIANCE_PASSPHRASE", "old-pass")
		t.Setenv("ZE_APPLIANCE_NEW_PASSPHRASE", "new-pass")
		env.ResetCache()

		if code := runRekey([]string{"rekey-agent"}); code != exitOK {
			t.Fatalf("rekey on agent-key appliance returned %d, want 0", code)
		}

		if _, err := readSecret(secretFilePath(dir, "rekey-agent", "update.token"), []byte("new-pass")); err != nil {
			t.Fatalf("update.token not re-encrypted under new passphrase: %v", err)
		}
	})
}
