// Design: docs/architecture/config/yang-config-design.md -- hash-indexed local schema bundle cache.

package cli

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/opererr"
)

type schemaCacheMockBackend struct {
	helloResp     protocol.HelloResponse
	schemaGetFn   func() (protocol.SchemaGetResponse, error)
	schemaGetHits atomic.Int32
}

func (b *schemaCacheMockBackend) Hello(_ context.Context, _ protocol.HelloRequest) (protocol.HelloResponse, error) {
	return b.helloResp, nil
}

func (b *schemaCacheMockBackend) SchemaGet(_ context.Context, _ protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	b.schemaGetHits.Add(1)
	if b.schemaGetFn != nil {
		return b.schemaGetFn()
	}
	return protocol.SchemaGetResponse{}, nil
}

func (b *schemaCacheMockBackend) ExecCommand(context.Context, protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	return protocol.CmdExecResponse{Status: "ok"}, nil
}

func (b *schemaCacheMockBackend) Complete(context.Context, protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	return protocol.CmdCompleteResponse{}, nil
}

func (b *schemaCacheMockBackend) History(context.Context, protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	return protocol.CmdHistoryResponse{}, nil
}

func (b *schemaCacheMockBackend) Editor() protocol.EditorController { return nil }
func (b *schemaCacheMockBackend) Streams() protocol.StreamOpener    { return nil }

func makeTestSchemaBundle(t *testing.T) (protocol.SchemaGetResponse, string) {
	t.Helper()
	yangJSON, err := json.Marshal(yangSchemaRootJSON{
		Nodes: []yangSchemaNodeJSON{
			{
				Name:      "bgp",
				Kind:      "container",
				ShortHelp: "BGP routing",
				Children: []yangSchemaNodeJSON{
					{Name: "router-id", Kind: "leaf", Type: "ipv4", ShortHelp: "Router ID"},
				},
			},
		},
	})
	require.NoError(t, err)

	bundle := protocol.SchemaGetResponse{
		Commands: []protocol.CommandDescriptor{
			{Path: "show bgp", ShortHelp: "Show BGP status", Description: "Show BGP summary.", ReadOnly: true},
		},
		YANGSchema: json.RawMessage(yangJSON),
		StaticCompletions: []protocol.CompletionItem{
			{Text: "show", ShortHelp: "Show operational state", Type: completionCommand},
		},
	}
	hash, err := ComputeSchemaBundleHash(bundle)
	require.NoError(t, err)
	bundle.SchemaHash = hash
	return bundle, hash
}

func writeGzipCacheFile(t *testing.T, dir, hash string, payload []byte) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, err := gz.Write(payload)
	require.NoError(t, err)
	require.NoError(t, gz.Close())

	path := filepath.Join(dir, hash+".json.gz")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
}

// VALIDATES: SchemaCache hash validation, atomic save on miss, cache hit
// skipping schema.get, corrupt/wrong-hash fallback re-fetch, decompression
// limit enforcement, wire integrity refusal, and read-only cache resilience.
// PREVENTS: stale or tampered schema caches, path traversal via schema-hash,
// decompression bombs, and session startup failures on unwritable $XDG_CACHE_HOME.
func TestSchemaCacheHitMissAndCorruptFallback(t *testing.T) {
	t.Run("validate_schema_hash_rejects_traversal_and_non_hex", func(t *testing.T) {
		_, validHash := makeTestSchemaBundle(t)
		assert.True(t, validateSchemaHash(validHash))
		assert.False(t, validateSchemaHash(""))
		assert.False(t, validateSchemaHash("short"))
		assert.False(t, validateSchemaHash("../"+validHash[3:]))
		assert.False(t, validateSchemaHash(validHash[:63]+"/"))
		assert.False(t, validateSchemaHash(validHash[:63]+"\\"))
		assert.False(t, validateSchemaHash(validHash[:63]+"G"))
		assert.False(t, validateSchemaHash(validHash[:63]+"A"))
	})

	t.Run("miss_saves_atomically_and_hit_skips_schema_get", func(t *testing.T) {
		bundle, hash := makeTestSchemaBundle(t)
		cacheDir := t.TempDir()

		backend := &schemaCacheMockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      hash,
				SchemaMatch:     false,
				LoginMode:       "command",
			},
			schemaGetFn: func() (protocol.SchemaGetResponse, error) {
				return bundle, nil
			},
		}

		client1 := openTestProtocolPair(t, backend)
		sess1, err := NewRemoteModelSession(t.Context(), client1, RemoteSessionOptions{
			Mode:               "command",
			SchemaCacheDir:     cacheDir,
			SchemaHashOverride: "0000000000000000000000000000000000000000000000000000000000000000",
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess1.Close() })
		assert.Equal(t, int32(1), backend.schemaGetHits.Load())

		entries, err := os.ReadDir(cacheDir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, hash+".json.gz", entries[0].Name())

		// Second session hits the local cache and skips schema.get completely.
		client2 := openTestProtocolPair(t, backend)
		sess2, err := NewRemoteModelSession(t.Context(), client2, RemoteSessionOptions{
			Mode:               "command",
			SchemaCacheDir:     cacheDir,
			SchemaHashOverride: "0000000000000000000000000000000000000000000000000000000000000000",
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess2.Close() })
		assert.Equal(t, int32(1), backend.schemaGetHits.Load(), "cache hit must skip schema.get")
	})

	t.Run("corrupt_and_wrong_hash_files_trigger_refetch_and_overwrite", func(t *testing.T) {
		bundle, hash := makeTestSchemaBundle(t)
		cacheDir := t.TempDir()
		cachePath := filepath.Join(cacheDir, hash+".json.gz")

		// Write corrupt non-gzip bytes.
		require.NoError(t, os.WriteFile(cachePath, []byte("not-gzip"), 0o600))

		backend := &schemaCacheMockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      hash,
				SchemaMatch:     false,
				LoginMode:       "command",
			},
			schemaGetFn: func() (protocol.SchemaGetResponse, error) {
				return bundle, nil
			},
		}

		client1 := openTestProtocolPair(t, backend)
		sess1, err := NewRemoteModelSession(t.Context(), client1, RemoteSessionOptions{
			Mode:           "command",
			SchemaCacheDir: cacheDir,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess1.Close() })
		assert.Equal(t, int32(1), backend.schemaGetHits.Load())

		// Overwrite with valid gzipped JSON whose contents hash differently.
		tampered := bundle
		tampered.Commands = append(tampered.Commands, protocol.CommandDescriptor{Path: "show tampered"})
		tamperedRaw, err := json.Marshal(tampered)
		require.NoError(t, err)
		writeGzipCacheFile(t, cacheDir, hash, tamperedRaw)

		cache := NewSchemaCache(cacheDir)
		_, ok := cache.Load(hash)
		assert.False(t, ok, "tampered bundle must fail hash verification on Load")

		client2 := openTestProtocolPair(t, backend)
		sess2, err := NewRemoteModelSession(t.Context(), client2, RemoteSessionOptions{
			Mode:           "command",
			SchemaCacheDir: cacheDir,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess2.Close() })
		assert.Equal(t, int32(2), backend.schemaGetHits.Load())

		reloaded, ok := cache.Load(hash)
		assert.True(t, ok, "schema.get re-fetch must overwrite corrupt cache entry")
		assert.Equal(t, bundle.Commands, reloaded.Commands)
	})

	t.Run("oversized_gzip_payload_is_rejected_cleanly", func(t *testing.T) {
		_, hash := makeTestSchemaBundle(t)
		cacheDir := t.TempDir()
		oversized := bytes.Repeat([]byte("a"), protocol.MaxDecompressedBytes+64)
		writeGzipCacheFile(t, cacheDir, hash, oversized)

		cache := NewSchemaCache(cacheDir)
		_, ok := cache.Load(hash)
		assert.False(t, ok, "payload exceeding MaxDecompressedBytes must be rejected")
	})

	t.Run("corrupted_wire_bundle_returns_opererr", func(t *testing.T) {
		bundle, hash := makeTestSchemaBundle(t)
		bundle.Commands = append(bundle.Commands, protocol.CommandDescriptor{Path: "show extra"})

		backend := &schemaCacheMockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      hash,
				SchemaMatch:     false,
				LoginMode:       "command",
			},
			schemaGetFn: func() (protocol.SchemaGetResponse, error) {
				return bundle, nil
			},
		}

		client := openTestProtocolPair(t, backend)
		_, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "command",
			SchemaCacheDir: t.TempDir(),
		})
		require.Error(t, err)
		_, isOperErr := errors.AsType[*opererr.Error](err)
		assert.True(t, isOperErr, "corrupted wire bundle must return *opererr.Error: %v", err)
	})

	t.Run("unwritable_cache_dir_keeps_bundle_in_memory", func(t *testing.T) {
		bundle, hash := makeTestSchemaBundle(t)
		// Point SchemaCacheDir at an existing regular file so MkdirAll fails
		// deterministically regardless of process privileges.
		blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
		require.NoError(t, os.WriteFile(blockingFile, []byte("x"), 0o600))

		backend := &schemaCacheMockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      hash,
				SchemaMatch:     false,
				LoginMode:       "command",
			},
			schemaGetFn: func() (protocol.SchemaGetResponse, error) {
				return bundle, nil
			},
		}

		client := openTestProtocolPair(t, backend)
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "command",
			SchemaCacheDir: filepath.Join(blockingFile, "schemas"),
		})
		require.NoError(t, err, "unwritable cache dir must not fail session startup")
		t.Cleanup(func() { _ = sess.Close() })
		assert.Equal(t, int32(1), backend.schemaGetHits.Load())
		assert.Equal(t, hash, sess.bundle.SchemaHash)
	})

	t.Run("schema_match_skips_schema_get_and_cache", func(t *testing.T) {
		localBundle, localHash, err := LocalSchemaBundle()
		require.NoError(t, err)
		require.NotEmpty(t, localHash)
		require.NotEmpty(t, localBundle.Commands)

		backend := &schemaCacheMockBackend{
			helloResp: protocol.HelloResponse{
				ProtocolVersion: protocol.ProtocolVersion,
				User:            "operator",
				SchemaHash:      localHash,
				SchemaMatch:     true,
				LoginMode:       "command",
			},
		}

		client := openTestProtocolPair(t, backend)
		sess, err := NewRemoteModelSession(t.Context(), client, RemoteSessionOptions{
			Mode:           "command",
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })
		assert.Equal(t, int32(0), backend.schemaGetHits.Load())
	})
}
