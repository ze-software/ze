// Design: docs/architecture/cli/command-completion.md -- offline-first local completion with dynamic cmd.complete fallback.
// Related: remote_completer_config.go -- config-mode YANG and shadow-tree completion for RemoteCompleter.
// Related: schema_cache.go -- SchemaGetResponse bundle and yangSchemaNodeJSON representation.
// Related: completer_command.go -- CommandCompleter and CommandGhostText.

package cli

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	remoteCompleteTimeout  = 2 * time.Second
	remoteCompleteCacheTTL = 3 * time.Second
	remoteCompleteCacheMax = 64

	schemaKindLeaf       = "leaf"
	schemaKindContainer  = "container"
	schemaKindList       = "list"
	schemaKindInlineList = "inline-list"
	schemaKindFlex       = "flex"
	remotePipeLimit      = "limit"
)

type remoteSchemaNode struct {
	raw      yangSchemaNodeJSON
	children map[string]*remoteSchemaNode
	order    []string
}

type remoteCompleteCacheEntry struct {
	items     []Completion
	expiresAt time.Time
}

type shadowTreeNode struct {
	children map[string]*shadowTreeNode
	lists    map[string]*shadowList
}

type shadowList struct {
	keys  []string
	items map[string]*shadowTreeNode
}

// RemoteCompleter serves static operational, pipe, explanation, and YANG
// configuration completions locally from a SchemaGetResponse bundle and shadow
// candidate mirror, falling back to cmd.complete only at dynamic runtime
// argument positions.
//
// Safe for concurrent use across goroutines.
type RemoteCompleter struct {
	ctx           context.Context
	client        *protocol.ClientSession
	cmdTree       *command.Node
	treeCompleter *command.TreeCompleter
	staticTop     []Completion
	schemaRoot    *remoteSchemaNode
	localCfg      *Completer
	regOnce       sync.Once
	reg           *yang.ValidatorRegistry
	shadowLinesFn func() []string
	now           func() time.Time

	cacheMu sync.Mutex
	cache   map[string]remoteCompleteCacheEntry
}

var (
	_ CommandModeCompleter     = (*RemoteCompleter)(nil)
	_ ConfigCompletionProvider = (*RemoteCompleter)(nil)
)

// NewRemoteCompleter constructs an offline-first completer backed by bundle
// and client. When useLocalSchema is true, compiled local YANG metadata
// enriches the operational and config trees alongside bundle.
func NewRemoteCompleter(
	ctx context.Context,
	client *protocol.ClientSession,
	bundle protocol.SchemaGetResponse,
	useLocalSchema bool,
) (*RemoteCompleter, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	schemaRoot, schemaErr := decodeRemoteSchemaRoot(bundle.YANGSchema)
	if schemaErr != nil {
		return nil, opererr.Wrap(
			schemaErr,
			"failed to decode remote YANG schema bundle",
			"the schema bundle returned by the daemon contains invalid YANG metadata",
			"ze ssh",
		)
	}

	cmdTree := buildRemoteCommandTree(bundle.Commands, useLocalSchema)
	treeCompleter := command.NewTreeCompleter(cmdTree)

	var staticTop []Completion
	if len(bundle.StaticCompletions) > 0 {
		staticTop = itemsToCompletions(bundle.StaticCompletions)
	}

	var localCfg *Completer
	if useLocalSchema {
		if cfgComp, err := NewCompleter(); err == nil {
			localCfg = cfgComp
		}
	}

	rc := &RemoteCompleter{
		ctx:           ctx,
		client:        client,
		cmdTree:       cmdTree,
		treeCompleter: treeCompleter,
		staticTop:     staticTop,
		schemaRoot:    schemaRoot,
		localCfg:      localCfg,
		now:           time.Now,
		cache:         make(map[string]remoteCompleteCacheEntry),
	}
	if client != nil {
		rc.shadowLinesFn = func() []string {
			lines, _, _, _ := client.ConfigMirror()
			return lines
		}
	}
	return rc, nil
}

func buildRemoteCommandTree(descriptors []protocol.CommandDescriptor, useLocalSchema bool) *command.Node {
	var root *command.Node
	if useLocalSchema {
		if resolved, err := yang.DefaultLoader(); err == nil && resolved != nil && len(resolved.ModuleNames()) > 0 {
			built := yang.BuildCommandTree(resolved)
			command.WireValueHints(built)
			root = command.WithoutCommandPaths(built, localStreamingPathsOff(command.SurfaceSSH))
		}
	}
	if root == nil {
		root = &command.Node{Children: make(map[string]*command.Node)}
	}

	for _, desc := range descriptors {
		parts := strings.Fields(desc.Path)
		if len(parts) == 0 {
			continue
		}
		cur := root
		for _, part := range parts {
			if cur.Children == nil {
				cur.Children = make(map[string]*command.Node)
			}
			child, ok := cur.Children[part]
			if !ok {
				child = &command.Node{Name: part, Hidden: cur.Hidden}
				cur.Children[part] = child
			}
			cur = child
		}
		if cur.WireMethod == "" {
			cur.WireMethod = desc.Path
		}
		if cur.ShortHelp == "" {
			cur.ShortHelp = desc.ShortHelp
		}
		if cur.Description == "" {
			cur.Description = desc.Description
		}
		if desc.Hidden {
			cur.Hidden = true
		}
	}

	if !useLocalSchema {
		command.WireValueHints(root)
	}
	return root
}

func decodeRemoteSchemaRoot(raw json.RawMessage) (*remoteSchemaNode, error) {
	if len(raw) == 0 {
		return &remoteSchemaNode{
			raw:      yangSchemaNodeJSON{Kind: schemaKindContainer},
			children: map[string]*remoteSchemaNode{},
		}, nil
	}
	var parsed yangSchemaRootJSON
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	root := &remoteSchemaNode{
		raw:      yangSchemaNodeJSON{Kind: schemaKindContainer},
		children: make(map[string]*remoteSchemaNode, len(parsed.Nodes)),
		order:    make([]string, 0, len(parsed.Nodes)),
	}
	for i := range parsed.Nodes {
		child := indexRemoteSchemaNode(&parsed.Nodes[i])
		root.children[child.raw.Name] = child
		root.order = append(root.order, child.raw.Name)
	}
	slices.Sort(root.order)
	return root, nil
}

func indexRemoteSchemaNode(src *yangSchemaNodeJSON) *remoteSchemaNode {
	node := &remoteSchemaNode{
		raw:      *src,
		children: make(map[string]*remoteSchemaNode, len(src.Children)),
		order:    make([]string, 0, len(src.Children)),
	}
	for i := range src.Children {
		child := indexRemoteSchemaNode(&src.Children[i])
		node.children[child.raw.Name] = child
		node.order = append(node.order, child.raw.Name)
	}
	slices.Sort(node.order)
	return node
}

func itemsToCompletions(items []protocol.CompletionItem) []Completion {
	if len(items) == 0 {
		return nil
	}
	out := make([]Completion, len(items))
	for i, item := range items {
		out[i] = Completion{
			Text:        item.Text,
			ShortHelp:   item.ShortHelp,
			Description: item.Description,
			Type:        item.Type,
			Group:       item.Group,
			Suggested:   item.Suggested,
		}
	}
	return out
}

// Complete returns operational completions for input, merging static local
// candidates with cached or RPC-fetched dynamic runtime arguments only when at
// a dynamic argument position.
func (rc *RemoteCompleter) Complete(input string) []Completion {
	completions, err := rc.CompleteChecked(input)
	if err != nil {
		return []Completion{{Text: err.Error(), Type: command.SuggestionError}}
	}
	return completions
}

// CompleteChecked returns operational completions for input while preserving
// RPC or scan errors so callers can surface completion failures clearly.
func (rc *RemoteCompleter) CompleteChecked(input string) ([]Completion, error) {
	res, err := rc.CompleteCheckedResult(input)
	if err != nil {
		return nil, err
	}
	return res.Candidates, nil
}

// CompleteCheckedResult completes input as an explicit request (Tab / '?').
func (rc *RemoteCompleter) CompleteCheckedResult(input string) (CompletionResult, error) {
	return rc.completeResult(input, true)
}

// CompleteTypingResult completes input while typing without asking
// CompleteOnRequest producers.
func (rc *RemoteCompleter) CompleteTypingResult(input string) (CompletionResult, error) {
	return rc.completeResult(input, false)
}

func (rc *RemoteCompleter) completeResult(input string, onRequest bool) (CompletionResult, error) {
	if rc == nil {
		return CompletionResult{}, nil
	}
	if rc.treeCompleter == nil {
		return CompletionResult{}, nil
	}

	var ans command.CompletionAnswer
	var err error
	if onRequest {
		ans, err = rc.treeCompleter.CompleteCheckedAnswer(input)
	} else {
		ans, err = rc.treeCompleter.CompleteTypingAnswer(input)
	}
	if err != nil {
		return CompletionResult{}, err
	}
	if ans.Pending {
		return CompletionResult{Pending: true}, nil
	}
	completions := commandCompletions(ans.Suggestions)

	words, pipeAt, quoteOpen, _ := command.ScanInvocation(input)
	if pipeAt < 0 && len(rc.staticTop) > 0 && (len(words) == 0 || (len(words) == 1 && !strings.HasSuffix(input, " ") && !quoteOpen)) {
		prefix := ""
		if len(words) == 1 {
			prefix = words[0]
		}
		completions = appendNewCompletions(completions, filterCompletions(rc.staticTop, prefix))
	}

	res := CompletionResult{
		Candidates: completions,
		TailBytes:  ans.TailBytes,
	}
	if rc.client == nil {
		return res, nil
	}
	if !rc.needsRemoteOperational(input, pipeAt, words, quoteOpen, completions) {
		return res, nil
	}

	remoteItems, err := rc.fetchRemoteCompletions(modeNameOperational, nil, input)
	if err != nil {
		return CompletionResult{}, err
	}
	if pipeAt < 0 {
		partial := ""
		if !strings.HasSuffix(input, " ") && len(words) > 0 {
			partial = words[len(words)-1]
		}
		if partial != "" {
			remoteItems = filterCompletions(remoteItems, partial)
		}
	}
	res.Candidates = appendNewCompletions(res.Candidates, remoteItems)
	return res, nil
}

func (rc *RemoteCompleter) needsRemoteOperational(
	input string,
	pipeAt int,
	words []string,
	quoteOpen bool,
	staticCompletions []Completion,
) bool {
	if quoteOpen {
		return false
	}
	if pipeAt >= 0 {
		if len(staticCompletions) > 0 {
			return false
		}
		return pipeNeedsDynamicValue(input, pipeAt)
	}
	if len(words) == 0 {
		return false
	}

	endsWithSpace := strings.HasSuffix(input, " ")
	pathWords := words
	if !endsWithSpace {
		pathWords = words[:len(words)-1]
	}
	if len(pathWords) == 0 {
		return false
	}
	if isInstancePath(pathWords) {
		return true
	}

	current, arguments := rc.resolveCommandWords(pathWords)
	if current == nil {
		return false
	}
	if len(arguments) > 0 {
		return true
	}
	if current.DynamicChildren != nil {
		return true
	}
	if current.ArgumentHints != nil {
		return true
	}
	if current.PathValueHints != nil {
		return true
	}
	if len(current.Children) == 0 && current.ValueHints == nil && current.WireMethod != "" {
		return true
	}
	return false
}

func pipeNeedsDynamicValue(input string, pipeAt int) bool {
	chain := input[pipeAt+1:]
	stage := chain
	if _, after, ok := strings.CutLast(chain, "|"); ok {
		stage = after
	}
	fields := strings.Fields(stage)
	if len(fields) == 0 {
		return false
	}
	if fields[0] != remotePipeLimit {
		return false
	}
	endsWithSpace := strings.HasSuffix(stage, " ")
	if len(fields) == 2 && endsWithSpace {
		return true
	}
	return len(fields) == 3 && !endsWithSpace
}

func isInstancePath(pathWords []string) bool {
	for i := 1; i < len(pathWords); i++ {
		if pathWords[i-1] == "network" && pathWords[i] == "instance" {
			return true
		}
	}
	return false
}

func (rc *RemoteCompleter) resolveCommandWords(words []string) (*command.Node, []string) {
	if rc.cmdTree == nil {
		return nil, nil
	}
	current := rc.cmdTree
	if current.Hidden {
		return nil, nil
	}
	for i, word := range words {
		child, ok := current.Children[word]
		if !ok {
			if current.DynamicChildren != nil {
				continue
			}
			if nodeAcceptsRemoteArgs(current) {
				return current, words[i:]
			}
			return nil, nil
		}
		if child.Hidden {
			return nil, nil
		}
		current = child
	}
	return current, nil
}

func nodeAcceptsRemoteArgs(node *command.Node) bool {
	if node.WireMethod != "" {
		return true
	}
	if len(node.ArgDefs) > 0 {
		return true
	}
	if node.ArgumentHints != nil {
		return true
	}
	return node.ValueHints != nil
}

// GhostText derives the inline ghost suffix for operational input.
func (rc *RemoteCompleter) GhostText(input string) string {
	res, err := rc.CompleteTypingResult(input)
	// refuse-by-default: guards CommandModeCompleter -- an errored or pending completion produces no inline ghost suffix
	if err != nil {
		return ""
	}
	return CommandGhostTextResult(input, res)
}

// Explain returns the locally stored long explanation for the command named by
// input, issuing zero RPCs.
func (rc *RemoteCompleter) Explain(input string) (string, bool) {
	if rc == nil {
		return "", false
	}
	if rc.treeCompleter == nil {
		return "", false
	}
	return rc.treeCompleter.Explain(input)
}

// RecognizesOperational reports whether input names a registered operational
// command in the remote command bundle without performing I/O.
func (rc *RemoteCompleter) RecognizesOperational(input string) bool {
	if rc == nil {
		return false
	}
	if rc.cmdTree == nil {
		return false
	}
	bare, _ := command.BareLine(input)
	cmdPart, _ := command.ReadCommandPart(bare)
	tokens, _, quoteOpen, err := command.ScanInvocation(cmdPart)
	// refuse-by-default: guards Model.ShouldEnterConfigMode -- a line with an invocation scan error is refused as unrecognized
	if err != nil {
		return false
	}
	if quoteOpen {
		return false
	}
	if len(tokens) == 0 {
		return false
	}

	cur := rc.cmdTree
	for i, word := range tokens {
		child, ok := cur.Children[word]
		if !ok {
			return cur.WireMethod != "" && i > 0
		}
		cur = child
	}
	return cur.WireMethod != "" || plugindispatch.IsInteractiveCommand(cmdPart)
}

func (rc *RemoteCompleter) fetchRemoteCompletions(mode string, path []string, line string) ([]Completion, error) {
	key := cacheKeyForComplete(mode, path, line)
	now := rc.now()

	rc.cacheMu.Lock()
	if entry, ok := rc.cache[key]; ok {
		if now.Before(entry.expiresAt) {
			items := slices.Clone(entry.items)
			rc.cacheMu.Unlock()
			return items, nil
		}
		delete(rc.cache, key)
	}
	rc.cacheMu.Unlock()

	reqCtx, cancel := context.WithTimeout(rc.ctx, remoteCompleteTimeout)
	defer cancel()

	resp, err := rc.client.CmdComplete(reqCtx, protocol.CmdCompleteRequest{
		Line: line,
		Mode: mode,
		Path: slices.Clone(path),
	})
	if err != nil {
		return nil, err
	}

	items := itemsToCompletions(resp.Candidates)
	rc.storeCachedCompletions(key, items, rc.now())
	return items, nil
}

func cacheKeyForComplete(mode string, path []string, line string) string {
	var tb textbuf.Buffer
	tb.Str(mode).Byte(0)
	for i, part := range path {
		if i > 0 {
			tb.Byte('/')
		}
		tb.Str(part)
	}
	tb.Byte(0).Str(line)
	return tb.String()
}

func (rc *RemoteCompleter) storeCachedCompletions(key string, items []Completion, now time.Time) {
	rc.cacheMu.Lock()
	defer rc.cacheMu.Unlock()

	if rc.cache == nil {
		rc.cache = make(map[string]remoteCompleteCacheEntry)
	}

	for k, entry := range rc.cache {
		if !now.Before(entry.expiresAt) {
			delete(rc.cache, k)
		}
	}

	for len(rc.cache) >= remoteCompleteCacheMax {
		var oldestKey string
		var oldestExp time.Time
		first := true
		for k, entry := range rc.cache {
			if first || entry.expiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = entry.expiresAt
				first = false
			}
		}
		if oldestKey == "" {
			break
		}
		delete(rc.cache, oldestKey)
	}

	rc.cache[key] = remoteCompleteCacheEntry{
		items:     slices.Clone(items),
		expiresAt: now.Add(remoteCompleteCacheTTL),
	}
}
