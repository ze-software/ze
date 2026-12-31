// Design: docs/architecture/config/yang-config-design.md -- hash-indexed local schema bundle cache.
// Design: docs/architecture/cli/command-completion.md -- schema bundle canonicalization for ze cli.
// Related: remote_session.go -- negotiates schema-hash in hello and populates SchemaCache on miss.
// Related: remote_completer.go -- consumes SchemaGetResponse for offline-first CLI completion.

package cli

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	schemaHashHexLen  = 64
	schemaCacheDirMod = 0o750
	schemaCacheFilMod = 0o600
)

var (
	schemaCacheLog         = slogutil.LazyLoggerWithDesc("cli.schema_cache", "CLI schema bundle cache")
	schemaCacheSaveLogOnce sync.Once
)

type yangSchemaNodeJSON struct {
	Name        string               `json:"name"`
	Kind        string               `json:"kind"`
	Type        string               `json:"type,omitempty"`
	Default     string               `json:"default,omitempty"`
	Enums       []string             `json:"enums,omitempty"`
	KeyName     string               `json:"key-name,omitempty"`
	ShortHelp   string               `json:"short-help,omitempty"`
	Description string               `json:"description,omitempty"`
	Hidden      bool                 `json:"hidden,omitempty"`
	Sensitive   bool                 `json:"sensitive,omitempty"`
	Presence    bool                 `json:"presence,omitempty"`
	Children    []yangSchemaNodeJSON `json:"children,omitempty"`
}

type yangSchemaRootJSON struct {
	Nodes []yangSchemaNodeJSON `json:"nodes,omitempty"`
}

// ComputeSchemaBundleHash computes the canonical lowercase SHA-256 hex digest
// of a SchemaGetResponse over its commands, yang-schema, and static-completions.
func ComputeSchemaBundleHash(bundle protocol.SchemaGetResponse) (string, error) {
	hashInput := struct {
		Commands          []protocol.CommandDescriptor `json:"commands,omitempty"`
		YANGSchema        json.RawMessage              `json:"yang-schema,omitempty"`
		StaticCompletions []protocol.CompletionItem    `json:"static-completions,omitempty"`
	}{
		Commands:          bundle.Commands,
		YANGSchema:        bundle.YANGSchema,
		StaticCompletions: bundle.StaticCompletions,
	}
	rawCanonical, err := json.Marshal(hashInput)
	if err != nil {
		return "", fmt.Errorf("canonicalize schema bundle: %w", err)
	}
	sum := sha256.Sum256(rawCanonical)
	return hex.EncodeToString(sum[:]), nil
}

// LocalSchemaBundle builds a canonical SchemaGetResponse and its SHA-256 hash
// from the compiled-in YANG command tree and config schema. When no local YANG
// modules are available, it returns an empty bundle and empty hash.
func LocalSchemaBundle() (protocol.SchemaGetResponse, string, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return protocol.SchemaGetResponse{}, "", err
	}
	if resolved == nil {
		return protocol.SchemaGetResponse{}, "", nil
	}
	if len(resolved.ModuleNames()) == 0 {
		return protocol.SchemaGetResponse{}, "", nil
	}

	cmdTree := yang.BuildCommandTree(resolved)
	command.WireValueHints(cmdTree)
	filteredTree := command.WithoutCommandPaths(cmdTree, localStreamingPathsOff(command.SurfaceSSH))
	commands := collectLocalCommandDescriptors(filteredTree)

	schema, err := zeconfig.YANGSchema()
	if err != nil {
		return protocol.SchemaGetResponse{}, "", err
	}
	yangJSON, err := encodeLocalYANGSchemaTree(schema)
	if err != nil {
		return protocol.SchemaGetResponse{}, "", err
	}

	staticCompletions := localCompletionsToItems(NewCommandCompleter(filteredTree).Complete(""))
	bundle := protocol.SchemaGetResponse{
		Commands:          commands,
		YANGSchema:        yangJSON,
		StaticCompletions: staticCompletions,
	}
	hash, err := ComputeSchemaBundleHash(bundle)
	if err != nil {
		return protocol.SchemaGetResponse{}, "", err
	}
	bundle.SchemaHash = hash
	return bundle, hash, nil
}

func localStreamingPathsOff(s command.Surface) []string {
	var off []string
	for _, prefix := range plugindispatch.StreamingPrefixes() {
		oneShot, ok := plugindispatch.StreamingOneShot(prefix)
		if !ok {
			continue
		}
		listed, err := command.OffersCommand(command.CommandRegistration{
			Path:          prefix,
			Kind:          command.KindBuiltin,
			Streaming:     true,
			StreamingOnly: oneShot == plugindispatch.OneShotStreamingOnly,
		}, s)
		if err != nil {
			continue
		}
		if !listed {
			off = append(off, prefix)
		}
	}
	return off
}

func collectLocalCommandDescriptors(tree *command.Node) []protocol.CommandDescriptor {
	byPath := make(map[string]protocol.CommandDescriptor)
	walkLocalCommandDescriptors(tree, "", byPath)

	out := make([]protocol.CommandDescriptor, 0, len(byPath))
	for _, desc := range byPath {
		out = append(out, desc)
	}
	slices.SortFunc(out, func(a, b protocol.CommandDescriptor) int {
		return cmp.Compare(a.Path, b.Path)
	})
	return out
}

func walkLocalCommandDescriptors(node *command.Node, prefix string, out map[string]protocol.CommandDescriptor) {
	if node == nil {
		return
	}
	names := make([]string, 0, len(node.Children))
	for name := range node.Children {
		names = append(names, name)
	}
	slices.Sort(names)

	var tb textbuf.Buffer
	for _, name := range names {
		child := node.Children[name]
		path := name
		if prefix != "" {
			path = tb.Reset().Str(prefix).Byte(' ').Str(name).String()
		}
		if child.WireMethod != "" {
			out[strings.ToLower(path)] = protocol.CommandDescriptor{
				Path:        path,
				ShortHelp:   child.ShortHelp,
				Description: child.Description,
				ReadOnly:    plugindispatch.IsReadOnlyPath(path),
				Hidden:      child.Hidden,
			}
		}
		walkLocalCommandDescriptors(child, path, out)
	}
}

func encodeLocalYANGSchemaTree(schema *zeconfig.Schema) (json.RawMessage, error) {
	if schema == nil {
		return json.RawMessage("{}"), nil
	}
	root := yangSchemaRootJSON{
		Nodes: collectLocalSchemaChildrenJSON(schema),
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func collectLocalSchemaChildrenJSON(cp zeconfig.ChildProvider) []yangSchemaNodeJSON {
	names := slices.Clone(cp.Children())
	slices.Sort(names)
	out := make([]yangSchemaNodeJSON, 0, len(names))
	for _, name := range names {
		child := cp.Get(name)
		if child == nil {
			continue
		}
		entry := yangSchemaNodeJSON{Name: name}
		switch node := child.(type) {
		case *zeconfig.LeafNode:
			entry.Kind = "leaf"
			entry.Type = node.Type.String()
			entry.Default = node.Default
			entry.Enums = slices.Clone(node.Enums)
			entry.ShortHelp = node.ShortHelp
			entry.Description = node.Description
			entry.Hidden = node.Hidden
			entry.Sensitive = zeconfig.LeafHoldsSecret(node)
		case *zeconfig.ContainerNode:
			entry.Kind = "container"
			entry.Presence = node.Presence
			entry.Hidden = node.Hidden
			entry.ShortHelp = node.ShortHelp
			entry.Description = node.Description
			entry.Children = collectLocalSchemaChildrenJSON(node)
		case *zeconfig.ListNode:
			entry.Kind = "list"
			entry.KeyName = node.KeyName
			entry.Hidden = node.Hidden
			entry.ShortHelp = node.ShortHelp
			entry.Description = node.Description
			entry.Children = collectLocalSchemaChildrenJSON(node)
		default:
			entry.Kind = localSchemaKindName(child.Kind())
			if nested, ok := child.(zeconfig.ChildProvider); ok {
				entry.Children = collectLocalSchemaChildrenJSON(nested)
			}
		}
		out = append(out, entry)
	}
	return out
}

func localSchemaKindName(kind zeconfig.NodeKind) string {
	switch kind {
	case zeconfig.NodeLeaf:
		return "leaf"
	case zeconfig.NodeContainer:
		return "container"
	case zeconfig.NodeList:
		return "list"
	case zeconfig.NodeFreeform:
		return "freeform"
	case zeconfig.NodeFlex:
		return "flex"
	case zeconfig.NodeInlineList:
		return "inline-list"
	default:
		return "node-" + strconv.Itoa(int(kind))
	}
}

func localCompletionsToItems(in []Completion) []protocol.CompletionItem {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.CompletionItem, len(in))
	for i, c := range in {
		out[i] = protocol.CompletionItem{
			Text:        c.Text,
			ShortHelp:   c.ShortHelp,
			Description: c.Description,
			Type:        c.Type,
			Group:       c.Group,
			Suggested:   c.Suggested,
		}
	}
	return out
}

// validateSchemaHash reports whether hash is a valid 64-character lowercase
// hexadecimal SHA-256 digest with no path separators or extraneous characters.
func validateSchemaHash(hash string) bool {
	if len(hash) != schemaHashHexLen {
		return false
	}
	for i := range len(hash) {
		c := hash[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func verifySchemaBundleHash(bundle protocol.SchemaGetResponse, expectedHash string) error {
	if !validateSchemaHash(expectedHash) {
		return opererr.New(
			"daemon returned an invalid schema hash",
			"the schema hash received from the daemon is not a valid 64-character SHA-256 hex digest",
			"ze ssh",
		)
	}
	if bundle.SchemaHash != "" && bundle.SchemaHash != expectedHash {
		return opererr.New(
			"schema bundle hash mismatch",
			"the schema bundle returned by schema.get does not match the hash advertised in hello",
			"ze ssh",
		)
	}
	computed, err := ComputeSchemaBundleHash(bundle)
	if err != nil {
		return opererr.Wrap(
			err,
			"failed to hash received schema bundle",
			"the schema bundle returned by schema.get could not be canonicalized",
			"ze ssh",
		)
	}
	if computed != expectedHash {
		return opererr.New(
			"schema bundle integrity check failed",
			"the computed SHA-256 digest of the received schema bundle differs from hello.schema-hash",
			"ze ssh",
		)
	}
	return nil
}

// SchemaCache persists gzipped JSON SchemaGetResponse bundles keyed by their
// canonical 64-character SHA-256 hex digest.
//
// Safe for concurrent use across goroutines; cache misses and invalid files
// fail closed so callers re-fetch from the daemon.
type SchemaCache struct {
	dir string
}

// NewSchemaCache constructs a SchemaCache rooted at dir. When dir is empty, it
// defaults to $XDG_CACHE_HOME/ze/schemas or $HOME/.cache/ze/schemas.
func NewSchemaCache(dir string) *SchemaCache {
	if dir == "" {
		dir = defaultSchemaCacheDir()
	}
	return &SchemaCache{dir: dir}
}

func defaultSchemaCacheDir() string {
	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome == "" {
		home, err := os.UserHomeDir()
		// refuse-by-default: guards NewSchemaCache -- when home directory lookup fails, cache stays disabled and sessions keep schemas in memory
		if err != nil {
			return ""
		}
		if home == "" {
			return ""
		}
		cacheHome = filepath.Join(home, ".cache")
	}
	return filepath.Join(cacheHome, "ze", "schemas")
}

// Load reads, decompresses within MaxDecompressedBytes, decodes, and verifies
// the cached schema bundle for expectedHash. Corrupt, truncated, oversized, or
// hash-mismatched cache entries return false so callers re-fetch via schema.get.
func (c *SchemaCache) Load(expectedHash string) (protocol.SchemaGetResponse, bool) {
	if c == nil {
		return protocol.SchemaGetResponse{}, false
	}
	if c.dir == "" {
		return protocol.SchemaGetResponse{}, false
	}
	if !validateSchemaHash(expectedHash) {
		return protocol.SchemaGetResponse{}, false
	}

	path := filepath.Join(c.dir, expectedHash+".json.gz")
	f, err := os.Open(path) //nolint:gosec // expectedHash is strictly 64 lowercase hex digits.
	if err != nil {
		return protocol.SchemaGetResponse{}, false
	}
	defer func() {
		_ = f.Close() //nolint:errcheck // Read-only cache file close.
	}()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return protocol.SchemaGetResponse{}, false
	}
	defer func() {
		_ = gz.Close() //nolint:errcheck // Gzip reader close on cache read.
	}()

	limited := io.LimitReader(gz, protocol.MaxDecompressedBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return protocol.SchemaGetResponse{}, false
	}
	if len(raw) > protocol.MaxDecompressedBytes {
		return protocol.SchemaGetResponse{}, false
	}

	var bundle protocol.SchemaGetResponse
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return protocol.SchemaGetResponse{}, false
	}
	if bundle.SchemaHash != "" && bundle.SchemaHash != expectedHash {
		return protocol.SchemaGetResponse{}, false
	}
	computed, err := ComputeSchemaBundleHash(bundle)
	if err != nil {
		return protocol.SchemaGetResponse{}, false
	}
	if computed != expectedHash {
		return protocol.SchemaGetResponse{}, false
	}
	bundle.SchemaHash = computed
	return bundle, true
}

// Save atomically writes bundle to <dir>/<hash>.json.gz via a temporary file,
// chmod 0o600, fsync, close, and rename.
func (c *SchemaCache) Save(bundle protocol.SchemaGetResponse) error {
	if c == nil {
		return errors.New("schema cache directory is not configured")
	}
	if c.dir == "" {
		return errors.New("schema cache directory is not configured")
	}
	computed, err := ComputeSchemaBundleHash(bundle)
	if err != nil {
		return err
	}
	if bundle.SchemaHash != "" && bundle.SchemaHash != computed {
		return errors.New("schema bundle hash does not match canonical digest")
	}
	if !validateSchemaHash(computed) {
		return errors.New("invalid computed schema hash")
	}
	bundle.SchemaHash = computed

	raw, err := json.Marshal(bundle)
	if err != nil {
		return fmt.Errorf("encode schema bundle: %w", err)
	}
	if len(raw) > protocol.MaxDecompressedBytes {
		return fmt.Errorf("schema bundle exceeds %d bytes", protocol.MaxDecompressedBytes)
	}

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(raw); err != nil {
		return fmt.Errorf("compress schema bundle: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finalize compressed schema bundle: %w", err)
	}

	if err := os.MkdirAll(c.dir, schemaCacheDirMod); err != nil {
		return fmt.Errorf("create schema cache dir: %w", err)
	}

	tmp, err := os.CreateTemp(c.dir, ".schema-*.tmp")
	if err != nil {
		return fmt.Errorf("create schema cache temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName) //nolint:errcheck // Best-effort cleanup of failed temp file.
		}
	}()

	if err := tmp.Chmod(schemaCacheFilMod); err != nil {
		_ = tmp.Close() //nolint:errcheck // Closing after chmod failure.
		return fmt.Errorf("chmod schema cache temp file: %w", err)
	}
	if _, err := tmp.Write(gzBuf.Bytes()); err != nil {
		_ = tmp.Close() //nolint:errcheck // Closing after write failure.
		return fmt.Errorf("write schema cache temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() //nolint:errcheck // Closing after sync failure.
		return fmt.Errorf("sync schema cache temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close schema cache temp file: %w", err)
	}

	finalPath := filepath.Join(c.dir, computed+".json.gz")
	if err := os.Rename(tmpName, finalPath); err != nil {
		return fmt.Errorf("rename schema cache file: %w", err)
	}
	cleanup = false
	return nil
}

func logSchemaCacheSaveFailureOnce(err error) {
	if err == nil {
		return
	}
	schemaCacheSaveLogOnce.Do(func() {
		schemaCacheLog().Debug("schema cache write skipped; keeping bundle in memory", "error", err)
	})
}
