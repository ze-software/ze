// Design: docs/architecture/system-architecture.md -- the readiness check this component owns
// Detail: doctor.go -- checkSSHHostKey, storeHolds

package ssh

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestDoctorFindsTheHostKeyTheServerMade starts from the server: it makes its host
// key in a store, and doctor is asked about the same store.
//
// VALIDATES: a running SSH server draws no finding about its host key.
// PREVENTS: "SSH host key not found" while SSH serves logins with that key, because
// the check read the config directory and the server keeps the key in Ze's store.
func TestDoctorFindsTheHostKeyTheServerMade(t *testing.T) {
	dir := t.TempDir()
	store := storage.CreateMemory()
	server, err := NewServer(Config{ConfigDir: dir, Storage: store})
	require.NoError(t, err)
	ctx := diagnostic.DoctorCheckContext{Tree: sshEnabledTree(), ConfigDir: dir, Store: store}

	before := checkSSHHostKey(ctx)
	require.Len(t, before, 1, "the store holds no key yet")
	assert.Contains(t, before[0].Message, "not found")

	_, err = server.resolveHostKeyOption()
	require.NoError(t, err)
	assert.Empty(t, checkSSHHostKey(ctx))
}

// TestDoctorAsksTheStoreForEachName checks the other names the server reads.
//
// VALIDATES: the legacy ed25519 key satisfies the default name and not a
// configured one, and a certificate counts from the store or from the disk.
// PREVENTS: a doctor that asks another place than the server, in either direction.
func TestDoctorAsksTheStoreForEachName(t *testing.T) {
	dir := t.TempDir()
	put := func(t *testing.T, names ...string) storage.Storage {
		t.Helper()
		store := storage.CreateMemory()
		for _, name := range names {
			require.NoError(t, store.WriteFile(name, []byte("content"), 0o600))
		}
		return store
	}
	legacy := filepath.Join(dir, legacyDefaultHostKeyFile)
	key := filepath.Join(dir, defaultHostKeyFile)
	certificate := filepath.Join(dir, "host-cert.pub")

	assert.Empty(t, checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: sshEnabledTree(), ConfigDir: dir, Store: put(t, legacy)}))

	named := sshEnabledTree()
	named.GetContainer("environment").GetContainer("ssh").Set("host-key", filepath.Join(dir, "own_key"))
	found := checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: named, ConfigDir: dir, Store: put(t, legacy)})
	require.Len(t, found, 1, "the server reads the legacy key for the default name only")
	assert.Contains(t, found[0].Message, "own_key")

	certified := sshEnabledTree()
	certified.GetContainer("environment").GetContainer("ssh").Set("host-certificate", certificate)
	missing := checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: certified, ConfigDir: dir, Store: put(t, key)})
	require.Len(t, missing, 1)
	assert.Equal(t, diagnostic.SeverityError, missing[0].Severity)
	assert.Empty(t, checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: certified, ConfigDir: dir, Store: put(t, key, certificate)}))
	require.NoError(t, os.WriteFile(certificate, []byte("content"), 0o600))
	assert.Empty(t, checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: certified, ConfigDir: dir, Store: put(t, key)}))
}

// TestDoctorSaysWhenTheStoreDoesNotAnswer checks a store doctor cannot ask.
//
// VALIDATES: with no store open, and with one that was closed, the finding says
// the check could not be made.
// PREVENTS: "not found" for a key nobody looked for.
func TestDoctorSaysWhenTheStoreDoesNotAnswer(t *testing.T) {
	closed := storage.CreateMemory()
	require.NoError(t, closed.Close())
	for name, store := range map[string]storage.Storage{"no store": nil, "closed store": closed} {
		t.Run(name, func(t *testing.T) {
			found := checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: sshEnabledTree(), ConfigDir: t.TempDir(), Store: store})
			require.Len(t, found, 1)
			assert.Equal(t, diagnostic.SeverityWarning, found[0].Severity)
			assert.Contains(t, found[0].Message, "could not check the SSH host key")
			assert.NotContains(t, found[0].Message, "not found")
		})
	}
}

// TestDoctorJudgesAPathOutsideTheStore checks a host key and a certificate in a
// folder that is not the one of the store, on a store on disk.
//
// VALIDATES: the server starts with neither (it makes no key there, and the
// certificate is absent), so each is an error, and the key names its fix. The
// certificate on disk satisfies the check, as it does the server.
// PREVENTS: "could not check", with doctor itself as the fix, about an SSH server
// that cannot start.
func TestDoctorJudgesAPathOutsideTheStore(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	store, err := storage.Create(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	key := filepath.Join(outside, "own_key")
	server, err := NewServer(Config{ConfigDir: dir, HostKeyPath: key, Storage: store})
	require.NoError(t, err)
	_, err = server.resolveHostKeyOption()
	require.Error(t, err, "prerequisite: the server cannot start with this key")
	keyed := sshEnabledTree()
	keyed.GetContainer("environment").GetContainer("ssh").Set("host-key", key)
	found := checkSSHHostKey(diagnostic.DoctorCheckContext{Tree: keyed, ConfigDir: dir, Store: store})
	require.Len(t, found, 1)
	assert.Equal(t, diagnostic.SeverityError, found[0].Severity)
	assert.Contains(t, found[0].Message, "SSH cannot start with the host key "+key)
	assert.Equal(t, "delete environment ssh host-key", found[0].Fix)

	require.NoError(t, store.WriteFile(filepath.Join(dir, defaultHostKeyFile), []byte("key"), 0o600))
	certificate := filepath.Join(outside, "host-cert.pub")
	certified := sshEnabledTree()
	certified.GetContainer("environment").GetContainer("ssh").Set("host-certificate", certificate)
	ctx := diagnostic.DoctorCheckContext{Tree: certified, ConfigDir: dir, Store: store}
	found = checkSSHHostKey(ctx)
	require.Len(t, found, 1)
	assert.Equal(t, diagnostic.SeverityError, found[0].Severity)
	assert.Contains(t, found[0].Message, "SSH host certificate not found")
	require.NoError(t, os.WriteFile(certificate, []byte("content"), 0o600))
	assert.Empty(t, checkSSHHostKey(ctx))
}
