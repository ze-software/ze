// Design: docs/architecture/cli/command-completion.md -- offline-first config YANG completion for RemoteCompleter.
// Related: remote_completer.go -- RemoteCompleter operational mode, caching, and dynamic cmd.complete fallback.
// Related: schema_cache.go -- yangSchemaNodeJSON representation.

package cli

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/contract"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CompleteConfig completes configuration-mode commands and YANG paths locally
// from the cached/remote YANG tree and shadow candidate lines.
func (rc *RemoteCompleter) CompleteConfig(input string, contextPath []string) []Completion {
	if rc == nil {
		return nil
	}

	trimmed := strings.TrimLeft(input, " ")
	if strings.HasPrefix(trimmed, cmdRun+" ") {
		return rc.Complete(trimmed[len(cmdRun)+1:])
	}

	tokens := tokenize(trimmed)
	if len(tokens) == 0 {
		return commands
	}

	cmd := tokens[0]
	endsWithSpace := strings.HasSuffix(trimmed, " ")

	if len(tokens) == 1 && !endsWithSpace {
		cmdCompletions := filterCompletions(commands, cmd)
		entry := rc.getConfigEntry(contextPath)
		if entry != nil {
			var tb textbuf.Buffer
			for _, name := range entry.sortedVisibleChildren() {
				if !strings.HasPrefix(name, cmd) {
					continue
				}
				cmdCompletions = append(cmdCompletions, Completion{
					Text:      tb.Reset().Str(cmdSet).Byte(' ').Str(name).String(),
					ShortHelp: tb.Reset().Str("Set ").Str(name).String(),
					Type:      completionKeyword,
				})
			}
		}
		return cmdCompletions
	}

	switch cmd {
	case cmdSet, cmdDelete, cmdDeactivate, cmdActivate:
		return rc.completeConfigSetPath(cmd, tokens[1:], contextPath, endsWithSpace)
	case cmdInsert:
		return rc.completeConfigInsertPath(tokens[1:], contextPath, endsWithSpace)
	case cmdRename, cmdCopy:
		if slices.Contains(tokens[1:], "to") {
			return nil
		}
		return rc.completeConfigSetPath(cmd, tokens[1:], contextPath, endsWithSpace)
	case cmdEdit:
		return rc.completeConfigEditPath(tokens[1:], contextPath, endsWithSpace)
	case cmdShow:
		return rc.completeConfigShowPath(tokens[1:], contextPath, endsWithSpace)
	case cmdOption:
		var helper Completer
		return helper.completeOptionPath(tokens[1:], contextPath, endsWithSpace)
	case cmdDiscard:
		return rc.completeConfigDiscardPath(tokens[1:], contextPath, endsWithSpace)
	case cmdResume:
		return completeResume(tokens[1:], endsWithSpace)
	case cmdCommit:
		return completeCommit(tokens[1:], endsWithSpace)
	default:
		return nil
	}
}

// ConfigGhostTextFrom computes inline ghost text from already-computed config
// completions without issuing another completion lookup.
func ConfigGhostTextFrom(input string, completions []Completion) string {
	if input == "" {
		return ""
	}
	if strings.HasSuffix(input, " ") {
		return ""
	}
	if len(completions) == 0 {
		return ""
	}
	tokens := tokenize(input)
	if len(tokens) == 0 {
		return ""
	}
	lastWord := tokens[len(tokens)-1]

	var matches []Completion
	for _, comp := range completions {
		if strings.HasPrefix(comp.Text, lastWord) {
			matches = append(matches, comp)
		}
	}
	if len(matches) == 1 {
		return matches[0].Text[len(lastWord):]
	}
	if len(matches) > 1 {
		common := matches[0].Text
		for _, m := range matches[1:] {
			common = commonPrefix(common, m.Text)
		}
		if len(common) > len(lastWord) {
			return common[len(lastWord):]
		}
	}
	return ""
}

func (rc *RemoteCompleter) completeConfigSetPath(cmd string, tokens, contextPath []string, endsWithSpace bool) []Completion {
	currentPath := append([]string{}, contextPath...)
	tokensAdded := 0
	inBracket := false

	for i, token := range tokens {
		isLast := i == len(tokens)-1

		if inBracket {
			if token == "]" {
				return nil
			}
			if isLast && !endsWithSpace {
				return rc.matchConfigChildren(cmd, currentPath, token)
			}
			continue
		}
		if token == "[" && tokensAdded > 0 && rc.isConfigLeaf(currentPath) {
			inBracket = true
			continue
		}

		if isLast && !endsWithSpace {
			if rc.isConfigListNeedingKey(currentPath) {
				return rc.configListKeyCompletions(currentPath, token)
			}
			return rc.matchConfigChildren(cmd, currentPath, token)
		}

		currentPath = append(currentPath, token)
		tokensAdded++
	}

	if rc.isConfigListNeedingKey(currentPath) && len(currentPath) > 0 && tokensAdded > 0 {
		return rc.configListKeyCompletions(currentPath, "")
	}
	return rc.matchConfigChildren(cmd, currentPath, "")
}

func (rc *RemoteCompleter) completeConfigEditPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	if len(tokens) == 0 {
		return rc.matchConfigEditTargets(contextPath, "")
	}
	if len(tokens) == 1 && !endsWithSpace {
		return rc.matchConfigEditTargets(contextPath, tokens[0])
	}

	prefix := ""
	pathTokens := tokens
	if !endsWithSpace {
		prefix = tokens[len(tokens)-1]
		pathTokens = tokens[:len(tokens)-1]
	}

	path := append(append([]string{}, contextPath...), pathTokens...)
	if rc.isConfigListNeedingKey(path) {
		return rc.configListKeyCompletions(path, prefix)
	}

	if len(tokens) >= 2 {
		listPath := append(append([]string{}, contextPath...), tokens[0])
		if entry := rc.getConfigEntry(listPath); entry != nil && entry.isList() {
			if keyLeaves := strings.Fields(entry.raw.KeyName); len(keyLeaves) > 1 {
				return keyLeafNameCompletions(keyLeaves[1:], tokens[2:], endsWithSpace)
			}
		}
	}

	return rc.matchConfigEditTargets(path, prefix)
}

func (rc *RemoteCompleter) completeConfigShowPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	pipeIdx := -1
	for i, t := range tokens {
		if t == "|" {
			pipeIdx = i
		}
	}
	if pipeIdx >= 0 {
		return completePipeFilter(showPipeFilters, tokens[pipeIdx+1:], endsWithSpace)
	}

	if len(tokens) == 0 {
		completions := rc.matchConfigEditTargets(contextPath, "")
		completions = append(completions,
			Completion{Text: cmdSessions, ShortHelp: helpListEditingSessions, Type: completionKeyword},
			Completion{Text: "|", ShortHelp: helpPipeOutputFilters, Type: completionKeyword},
		)
		return completions
	}
	if len(tokens) == 1 && !endsWithSpace {
		prefix := tokens[0]
		completions := rc.matchConfigEditTargets(contextPath, prefix)
		completions = append(completions, filterCompletions([]Completion{
			{Text: cmdSessions, ShortHelp: helpListEditingSessions, Type: completionKeyword},
		}, prefix)...)
		if prefix == "|" {
			completions = append(completions, Completion{Text: "|", ShortHelp: helpPipeOutputFilters, Type: completionKeyword})
		}
		return completions
	}

	prefix := ""
	if !endsWithSpace {
		prefix = tokens[len(tokens)-1]
		tokens = tokens[:len(tokens)-1]
	}
	path := append(append([]string{}, contextPath...), tokens...)
	if rc.isConfigListNeedingKey(path) {
		return rc.configListKeyCompletions(path, prefix)
	}
	return rc.matchConfigEditTargets(path, prefix)
}

func (rc *RemoteCompleter) completeConfigDiscardPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	complete := len(tokens)
	prefix := ""
	if complete != 0 && !endsWithSpace {
		complete--
		prefix = tokens[complete]
	}
	forced := complete != 0 && tokens[0] == contract.DiscardForce
	if forced {
		tokens = tokens[1:]
		complete--
	}
	if complete == 0 {
		keywords := contract.DiscardKeywords(forced)
		words := make([]Completion, 0, len(keywords))
		for _, keyword := range keywords {
			words = append(words, Completion{Text: keyword.Word, ShortHelp: keyword.Help, Type: completionKeyword})
		}
		return append(filterCompletions(words, prefix), rc.completeConfigSetPath(cmdDiscard, tokens, contextPath, endsWithSpace)...)
	}
	if tokens[0] != contract.DiscardSaved {
		return rc.completeConfigSetPath(cmdDiscard, tokens, contextPath, endsWithSpace)
	}
	if complete != 1 {
		return nil
	}
	return filterCompletions([]Completion{
		{Text: cmdAll, ShortHelp: "Remove what every user saved", Type: completionKeyword},
	}, prefix)
}

func (rc *RemoteCompleter) completeConfigInsertPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	posKeywords := map[string]bool{
		zeconfig.InsertFirst:  true,
		zeconfig.InsertLast:   true,
		zeconfig.InsertBefore: true,
		zeconfig.InsertAfter:  true,
	}
	for i, tok := range tokens {
		if !posKeywords[tok] {
			continue
		}
		if !endsWithSpace && i == len(tokens)-1 {
			return filterCompletions([]Completion{
				{Text: zeconfig.InsertFirst, ShortHelp: "Place first", Type: completionKeyword},
				{Text: zeconfig.InsertLast, ShortHelp: "Place last", Type: completionKeyword},
				{Text: zeconfig.InsertBefore, ShortHelp: "Place before an existing entry", Type: completionKeyword},
				{Text: zeconfig.InsertAfter, ShortHelp: "Place after an existing entry", Type: completionKeyword},
			}, tok)
		}
		if tok != zeconfig.InsertBefore && tok != zeconfig.InsertAfter {
			return nil
		}
		path := append(append([]string{}, contextPath...), tokens[:i-1]...)
		if rc.isConfigList(path) {
			prefix := ""
			if !endsWithSpace && i+1 < len(tokens) {
				prefix = tokens[len(tokens)-1]
			}
			return rc.configListKeyCompletions(path, prefix)
		}
		return nil
	}
	return rc.completeConfigSetPath(cmdInsert, tokens, contextPath, endsWithSpace)
}

func (rc *RemoteCompleter) getConfigEntry(path []string) *remoteSchemaNode {
	if rc.schemaRoot == nil {
		return nil
	}
	if len(path) == 0 {
		return rc.schemaRoot
	}
	cur := rc.schemaRoot
	for i := 0; i < len(path); i++ {
		// refuse-by-default: guards matchConfigChildren -- an unknown path yields nil so completion offers nothing
		if cur == nil {
			return nil
		}
		if cur.children == nil {
			return nil
		}
		child, ok := cur.children[path[i]]
		// refuse-by-default: guards matchConfigChildren -- an unknown schema segment yields nil so completion offers nothing
		if !ok {
			return nil
		}
		if child.raw.Hidden {
			return nil
		}
		cur = child
		if cur.isList() && i+1 < len(path) {
			keyLeaves := strings.Fields(cur.raw.KeyName)
			span := 1
			if len(keyLeaves) > 1 {
				for idx := i + 1; idx+1 < len(path); idx += 2 {
					if slices.Contains(keyLeaves[1:], path[idx]) {
						span += 2
						continue
					}
					break
				}
			}
			if i+span < len(path) {
				i += span
			} else {
				i = len(path) - 1
			}
		}
	}
	return cur
}

func (rc *RemoteCompleter) isConfigLeaf(path []string) bool {
	entry := rc.getConfigEntry(path)
	return entry != nil && entry.raw.Kind == schemaKindLeaf
}

func (rc *RemoteCompleter) isConfigList(path []string) bool {
	entry := rc.getConfigEntry(path)
	return entry != nil && entry.isList()
}

func (rc *RemoteCompleter) isConfigListNeedingKey(path []string) bool {
	if len(path) == 0 {
		return false
	}
	entry := rc.getConfigEntry(path)
	if entry == nil {
		return false
	}
	if !entry.isList() {
		return false
	}
	lastName := path[len(path)-1]
	parent := rc.getConfigEntry(path[:len(path)-1])
	if parent != nil && parent.children != nil {
		if parent.children[lastName] != nil {
			if parent.isList() && parent.raw.KeyName == lastName {
				return false
			}
			return true
		}
	}
	return false
}

func (rc *RemoteCompleter) matchConfigChildren(cmd string, path []string, prefix string) []Completion {
	entry := rc.getConfigEntry(path)
	if entry == nil {
		return nil
	}
	if entry.raw.Kind == schemaKindLeaf {
		return rc.configValueCompletions(cmd, path, entry, prefix)
	}

	skipKey := entry.isList() && !rc.isConfigListNeedingKey(path)
	var completions []Completion
	for _, name := range entry.sortedVisibleChildren() {
		if skipKey && entry.raw.KeyName == name {
			continue
		}
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		child := entry.children[name]
		completions = append(completions, Completion{
			Text:        name,
			ShortHelp:   child.shortHelp(),
			Description: child.raw.Description,
			Type:        completionKeyword,
		})
	}
	return completions
}

func (rc *RemoteCompleter) matchConfigEditTargets(path []string, prefix string) []Completion {
	entry := rc.getConfigEntry(path)
	if entry == nil {
		return nil
	}
	var completions []Completion
	for _, name := range entry.sortedVisibleChildren() {
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		child := entry.children[name]
		completions = append(completions, Completion{
			Text:        name,
			ShortHelp:   child.shortHelp(),
			Description: child.raw.Description,
			Type:        completionKeyword,
		})
	}
	return completions
}

func (rc *RemoteCompleter) configValueCompletions(cmd string, path []string, entry *remoteSchemaNode, prefix string) []Completion {
	if cmd != cmdSet {
		return nil
	}

	if isRemoteBoolType(entry.raw.Type) {
		return filterCompletions([]Completion{
			{Text: boolTrue, ShortHelp: "Enable", Type: completionValue},
			{Text: boolFalse, ShortHelp: "Disable", Type: completionValue},
		}, prefix)
	}

	if len(entry.raw.Enums) > 0 {
		var completions []Completion
		for _, enumVal := range entry.raw.Enums {
			if prefix == "" || strings.HasPrefix(enumVal, prefix) {
				completions = append(completions, Completion{
					Text: enumVal,
					Type: completionValue,
				})
			}
		}
		if len(completions) > 0 {
			return completions
		}
		if entry.raw.Type == "enumeration" {
			return completions
		}
	}

	var localCompletions []Completion
	if rc.localCfg != nil {
		localCompletions = rc.localCfg.Complete(nil, cmdSet+" "+textbuf.Join(path, " ")+" "+prefix, nil)
		if hasConcreteCompletion(localCompletions) {
			return localCompletions
		}
	}

	if rc.client != nil && rc.configLeafNeedsRemote(path) {
		line := cmdSet + " " + textbuf.Join(path, " ") + " " + prefix
		if items, err := rc.fetchRemoteCompletions(modeNameConfig, nil, line); err == nil && len(items) > 0 {
			return filterCompletions(items, prefix)
		}
	}

	if len(localCompletions) > 0 {
		return localCompletions
	}

	hint := remoteTypeHint(entry.raw.Type)
	var tb textbuf.Buffer
	return []Completion{{
		Text:      tb.Byte('<').Str(hint).Byte('>').String(),
		ShortHelp: tb.Reset().Str(hint).Str(" value").String(),
		Type:      completionHint,
	}}
}

func hasConcreteCompletion(items []Completion) bool {
	for _, item := range items {
		if item.Type != completionHint {
			return true
		}
	}
	return false
}

func (rc *RemoteCompleter) validatorRegistry() *yang.ValidatorRegistry {
	if rc.localCfg != nil && rc.localCfg.registry != nil {
		return rc.localCfg.registry
	}
	rc.regOnce.Do(func() {
		reg := yang.NewValidatorRegistry()
		zeconfig.RegisterValidators(reg)
		reg.MergeGlobalCompletions()
		rc.reg = reg
	})
	return rc.reg
}

func (rc *RemoteCompleter) configLeafNeedsRemote(path []string) bool {
	resolved, err := yang.DefaultLoader()
	// refuse-by-default: guards configValueCompletions -- when local YANG is unavailable, static schema hints still answer
	if err != nil {
		return false
	}
	if resolved == nil {
		return false
	}
	if len(resolved.ModuleNames()) == 0 {
		return false
	}
	var temp Completer
	temp.schema = resolved
	node := temp.getEntry(path)
	// The daemon's schema names this leaf and the client's own does not: an
	// external plugin declared it, so only the daemon knows its values.
	if node == nil {
		return true
	}
	if yang.IsReferenceLeaf(node) {
		return true
	}
	arg := yang.GetValidateExtension(node)
	if arg == "" {
		return false
	}
	reg := rc.validatorRegistry()
	if reg == nil {
		return false
	}
	for _, name := range yang.SplitValidatorNames(arg) {
		cv := reg.Get(name)
		if cv != nil && cv.CompleteFn != nil {
			return true
		}
	}
	return false
}

func isRemoteBoolType(typ string) bool {
	if typ == typeNameBool {
		return true
	}
	return typ == typeNameBoolean
}

func remoteTypeHint(typ string) string {
	switch typ {
	case "":
		return typeHintAny
	case "uint8":
		return "0-255"
	case "uint16":
		return "0-65535"
	case "uint32":
		return "0-4294967295"
	case typeNameBool:
		return typeNameBoolean
	default:
		return typ
	}
}

func (rc *RemoteCompleter) configListKeyCompletions(listPath []string, prefix string) []Completion {
	listName := listPath[len(listPath)-1]
	existing := rc.shadowListKeys(listPath)

	var completions []Completion
	if prefix == "" || prefix == "*" {
		completions = append(completions, Completion{
			Text:      "*",
			ShortHelp: "Template for all entries",
			Type:      completionListKey,
		})
	}
	for _, key := range existing {
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		completions = append(completions, Completion{
			Text:      key,
			ShortHelp: listName,
			Type:      completionListKey,
		})
	}

	if entry := rc.getConfigEntry(listPath); entry != nil && entry.raw.KeyName != "" {
		if keyLeaf := entry.children[entry.raw.KeyName]; keyLeaf != nil && len(keyLeaf.raw.Enums) > 0 {
			taken := make(map[string]bool, len(existing))
			for _, k := range existing {
				taken[k] = true
			}
			for _, enumVal := range keyLeaf.raw.Enums {
				if taken[enumVal] {
					continue
				}
				if prefix != "" && !strings.HasPrefix(enumVal, prefix) {
					continue
				}
				completions = append(completions, Completion{
					Text:      enumVal,
					ShortHelp: keyLeaf.raw.ShortHelp,
					Type:      completionListKey,
				})
			}
		}
	}

	if prefix == "" && len(existing) == 0 && len(completions) <= 1 {
		var tb textbuf.Buffer
		completions = append(completions, Completion{
			Text:      valuePlaceholder,
			ShortHelp: tb.Str("New ").Str(listName).Str(" key").String(),
			Type:      completionHint,
		})
	} else if prefix != "" && len(completions) == 0 {
		var tb textbuf.Buffer
		completions = append(completions, Completion{
			Text:      prefix,
			ShortHelp: tb.Str("New ").Str(listName).Str(" key").String(),
			Type:      completionListKey,
		})
	}

	return completions
}

func (rc *RemoteCompleter) shadowListKeys(listPath []string) []string {
	if rc.shadowLinesFn == nil {
		return nil
	}
	if len(listPath) == 0 {
		return nil
	}
	lines := rc.shadowLinesFn()
	if len(lines) == 0 {
		return nil
	}

	tree := parseShadowLines(lines, rc.schemaRoot)
	if tree == nil {
		return nil
	}
	return lookupShadowListKeys(tree, rc.schemaRoot, listPath)
}

func parseShadowLines(lines []string, schemaRoot *remoteSchemaNode) *shadowTreeNode {
	type stackFrame struct {
		tree   *shadowTreeNode
		schema *remoteSchemaNode
	}
	root := &shadowTreeNode{
		children: make(map[string]*shadowTreeNode),
		lists:    make(map[string]*shadowList),
	}
	stack := []stackFrame{{tree: root, schema: schemaRoot}}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "inactive:"))
		if line == "}" {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if !strings.HasSuffix(line, "{") {
			continue
		}
		header := strings.TrimSpace(strings.TrimSuffix(line, "{"))
		words := tokenizeCommand(header)
		if len(words) == 0 {
			continue
		}

		cur := stack[len(stack)-1]
		name := words[0]
		var nextSchema *remoteSchemaNode
		if cur.schema != nil && cur.schema.children != nil {
			nextSchema = cur.schema.children[name]
		}

		if isShadowListHeader(nextSchema, words) {
			key := ""
			if len(words) >= 2 {
				key = words[1]
			}
			list := cur.tree.lists[name]
			if list == nil {
				list = &shadowList{items: make(map[string]*shadowTreeNode)}
				cur.tree.lists[name] = list
			}
			if key != "" && list.items[key] == nil {
				list.keys = append(list.keys, key)
				list.items[key] = &shadowTreeNode{
					children: make(map[string]*shadowTreeNode),
					lists:    make(map[string]*shadowList),
				}
			}
			childTree := list.items[key]
			if childTree == nil {
				childTree = &shadowTreeNode{
					children: make(map[string]*shadowTreeNode),
					lists:    make(map[string]*shadowList),
				}
			}
			stack = append(stack, stackFrame{tree: childTree, schema: nextSchema})
			continue
		}

		sub := cur.tree.children[name]
		if sub == nil {
			sub = &shadowTreeNode{
				children: make(map[string]*shadowTreeNode),
				lists:    make(map[string]*shadowList),
			}
			cur.tree.children[name] = sub
		}
		stack = append(stack, stackFrame{tree: sub, schema: nextSchema})
	}

	return root
}

func isShadowListHeader(nextSchema *remoteSchemaNode, words []string) bool {
	if nextSchema != nil && nextSchema.isList() {
		return true
	}
	return len(words) >= 2
}

func lookupShadowListKeys(tree *shadowTreeNode, schema *remoteSchemaNode, listPath []string) []string {
	cur := tree
	curSchema := schema
	for i := 0; i < len(listPath)-1; i++ {
		// refuse-by-default: guards configListKeyCompletions -- an absent shadow subtree holds zero existing entries
		if cur == nil {
			return nil
		}
		name := listPath[i]
		var nextSchema *remoteSchemaNode
		if curSchema != nil && curSchema.children != nil {
			nextSchema = curSchema.children[name]
		}
		if list := cur.lists[name]; list != nil && i+1 < len(listPath) {
			i++
			cur = list.items[listPath[i]]
			curSchema = nextSchema
			continue
		}
		cur = cur.children[name]
		curSchema = nextSchema
	}
	// refuse-by-default: guards configListKeyCompletions -- an absent shadow subtree holds zero existing entries
	if cur == nil {
		return nil
	}
	list := cur.lists[listPath[len(listPath)-1]]
	// refuse-by-default: guards configListKeyCompletions -- an absent shadow list holds zero existing entries
	if list == nil {
		return nil
	}
	return slices.Clone(list.keys)
}

func (n *remoteSchemaNode) isList() bool {
	return n.raw.Kind == schemaKindList || n.raw.Kind == schemaKindInlineList
}

func (n *remoteSchemaNode) shortHelp() string {
	return n.raw.ShortHelp
}

func (n *remoteSchemaNode) sortedVisibleChildren() []string {
	if n == nil {
		return nil
	}
	if len(n.order) == 0 {
		return nil
	}
	out := make([]string, 0, len(n.order))
	for _, name := range n.order {
		child := n.children[name]
		if child == nil {
			continue
		}
		if child.raw.Hidden {
			continue
		}
		out = append(out, name)
	}
	return out
}
