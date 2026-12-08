// Design: docs/architecture/api/architecture.md -- structural bus endpoint injection for separate-process smoke runs
// Related: runner.go -- applies separate-process injection to fixture running.conf
// Related: verdict_test.go -- TestSmokeInjectSeparateProcessConfig
package testsmoke

import (
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cfgKeywordBus        = "bus"
	cfgKeywordEndpoint   = "endpoint"
	cfgKeywordInternal   = "internal"
	cfgKeywordProcess    = "process"
	cfgValueSeparate     = "separate"
	cfgProcessSeparateSt = "process separate;"
	cfgErrBraceWhy       = "unbalanced braces prevent safe separate-process bus endpoint injection"
)

type cfgTokenKind uint8

const (
	cfgTokUnspecified cfgTokenKind = iota
	cfgTokWord
	cfgTokString
	cfgTokLBrace
	cfgTokRBrace
	cfgTokSemi
)

type cfgToken struct {
	kind  cfgTokenKind
	val   string
	start int
	end   int
}

type cfgStmt struct {
	words      []cfgToken
	hasBlock   bool
	openBrace  int
	closeBrace int
	children   []cfgStmt
}

// InjectSeparateProcessConfig rewrites conf so pluginName executes as a
// separate process using Ze's bus endpoint syntax:
// `bus { endpoint <name> { internal <name>; process separate; } }`.
//
// When conf already declares an endpoint for pluginName (by `internal <name>`
// or endpoint key `<name>`), InjectSeparateProcessConfig adds or updates
// `process separate;` inside that block. It never duplicates the endpoint key.
func InjectSeparateProcessConfig(conf, pluginName string) (string, error) {
	if strings.TrimSpace(pluginName) == "" {
		return "", opererr.New(
			"cannot inject separate-process config for empty plugin name",
			"separate-process bus endpoint injection requires a registered plugin name",
			"pass a valid registered plugin name to InjectSeparateProcessConfig",
		)
	}

	stmts, err := parseConfigStatements(conf)
	if err != nil {
		return "", err
	}

	var firstBus *cfgStmt
	for i := range stmts {
		stmt := &stmts[i]
		if !isBusBlock(stmt) {
			continue
		}
		if firstBus == nil {
			firstBus = stmt
		}
		ep := findPluginEndpoint(stmt.children, pluginName)
		if ep == nil {
			continue
		}
		return updateEndpointSeparate(conf, ep), nil
	}

	if firstBus != nil {
		return insertEndpointInBus(conf, firstBus, pluginName), nil
	}

	return appendBusBlock(conf, pluginName), nil
}

// ExtractEndpointName returns the bus endpoint name configured for pluginName
// in conf (the key of `bus { endpoint <key> { internal <pluginName>; } }`), or
// pluginName itself when no alias endpoint exists.
func ExtractEndpointName(conf, pluginName string) (string, error) {
	stmts, err := parseConfigStatements(conf)
	if err != nil {
		return "", err
	}
	for i := range stmts {
		stmt := &stmts[i]
		if !isBusBlock(stmt) {
			continue
		}
		ep := findPluginEndpoint(stmt.children, pluginName)
		if ep == nil {
			continue
		}
		if len(ep.words) >= 2 {
			return ep.words[1].val, nil
		}
	}
	return pluginName, nil
}

func isBusBlock(stmt *cfgStmt) bool {
	if !stmt.hasBlock {
		return false
	}
	if len(stmt.words) != 1 {
		return false
	}
	return stmt.words[0].val == cfgKeywordBus
}

func findPluginEndpoint(children []cfgStmt, pluginName string) *cfgStmt {
	for i := range children {
		ep := &children[i]
		if !ep.hasBlock {
			continue
		}
		if len(ep.words) < 2 {
			continue
		}
		if ep.words[0].val != cfgKeywordEndpoint {
			continue
		}
		internalVal, hasInternal := findLeafValue(ep.children, cfgKeywordInternal)
		if hasInternal {
			if internalVal.val == pluginName {
				return ep
			}
			continue
		}
		if ep.words[1].val == pluginName {
			return ep
		}
	}
	return nil
}

func findLeafValue(children []cfgStmt, keyword string) (cfgToken, bool) {
	for i := range children {
		child := &children[i]
		if child.hasBlock {
			continue
		}
		if len(child.words) < 2 {
			continue
		}
		if child.words[0].val == keyword {
			return child.words[1], true
		}
	}
	return cfgToken{}, false
}

func updateEndpointSeparate(conf string, ep *cfgStmt) string {
	if procTok, ok := findLeafValue(ep.children, cfgKeywordProcess); ok {
		if procTok.val == cfgValueSeparate {
			return conf
		}
		var tb textbuf.Buffer
		tb.Str(conf[:procTok.start]).Str(cfgValueSeparate).Str(conf[procTok.end:])
		return tb.String()
	}

	lineStart := lastLineStart(conf, ep.closeBrace)
	if strings.TrimSpace(conf[lineStart:ep.closeBrace]) == "" {
		indent := conf[lineStart:ep.closeBrace] + "\t"
		var tb textbuf.Buffer
		tb.Str(conf[:lineStart]).Str(indent).Str(cfgProcessSeparateSt).Byte('\n').Str(conf[lineStart:])
		return tb.String()
	}

	var tb textbuf.Buffer
	tb.Str(conf[:ep.closeBrace]).Byte(' ').Str(cfgProcessSeparateSt).Byte(' ').Str(conf[ep.closeBrace:])
	return tb.String()
}

func insertEndpointInBus(conf string, bus *cfgStmt, pluginName string) string {
	lineStart := lastLineStart(conf, bus.closeBrace)
	if strings.TrimSpace(conf[lineStart:bus.closeBrace]) == "" {
		indent := conf[lineStart:bus.closeBrace]
		var tb textbuf.Buffer
		tb.Str(conf[:lineStart]).
			Str(indent).Byte('\t').Str(cfgKeywordEndpoint).Byte(' ').Str(pluginName).Str(" {\n").
			Str(indent).Str("\t\t").Str(cfgKeywordInternal).Byte(' ').Str(pluginName).Str(";\n").
			Str(indent).Str("\t\t").Str(cfgProcessSeparateSt).Byte('\n').
			Str(indent).Str("\t}\n").
			Str(conf[lineStart:])
		return tb.String()
	}

	var tb textbuf.Buffer
	tb.Str(conf[:bus.closeBrace]).
		Byte(' ').Str(cfgKeywordEndpoint).Byte(' ').Str(pluginName).Str(" { ").
		Str(cfgKeywordInternal).Byte(' ').Str(pluginName).
		Str("; ").Str(cfgProcessSeparateSt).Str(" } ").
		Str(conf[bus.closeBrace:])
	return tb.String()
}

func appendBusBlock(conf, pluginName string) string {
	var tb textbuf.Buffer
	tb.Str(conf)
	if conf != "" {
		if conf[len(conf)-1] != '\n' {
			tb.Byte('\n')
		}
	}
	tb.Str(cfgKeywordBus).Str(" {\n").
		Byte('\t').Str(cfgKeywordEndpoint).Byte(' ').Str(pluginName).Str(" {\n").
		Str("\t\t").Str(cfgKeywordInternal).Byte(' ').Str(pluginName).Str(";\n").
		Str("\t\t").Str(cfgProcessSeparateSt).Byte('\n').
		Str("\t}\n").
		Str("}\n")
	return tb.String()
}

func lastLineStart(text string, pos int) int {
	idx := strings.LastIndexByte(text[:pos], '\n')
	if idx < 0 {
		return 0
	}
	return idx + 1
}

// parseConfigStatements tokenizes conf and builds a block tree of statements.
func parseConfigStatements(conf string) ([]cfgStmt, error) {
	tokens, err := lexConfigTokens(conf)
	if err != nil {
		return nil, err
	}
	pos := 0
	stmts, err := parseBlockStatements(tokens, &pos, false)
	if err != nil {
		return nil, err
	}
	return stmts, nil
}

func parseBlockStatements(tokens []cfgToken, pos *int, expectClose bool) ([]cfgStmt, error) {
	var stmts []cfgStmt
	for *pos < len(tokens) {
		tok := tokens[*pos]
		if tok.kind == cfgTokRBrace {
			if !expectClose {
				return nil, opererr.New(
					"unexpected closing brace '}' in smoke fixture config",
					cfgErrBraceWhy,
					"fix the brace syntax in the fixture's running.conf",
				)
			}
			return stmts, nil
		}
		if tok.kind == cfgTokSemi {
			*pos++
			continue
		}

		var words []cfgToken
		for *pos < len(tokens) {
			cur := tokens[*pos]
			if isWordOrString(cur.kind) {
				words = append(words, cur)
				*pos++
				continue
			}
			break
		}

		if *pos >= len(tokens) {
			if len(words) > 0 {
				stmts = append(stmts, cfgStmt{words: words})
			}
			break
		}

		delim := tokens[*pos]
		switch delim.kind {
		case cfgTokSemi:
			*pos++
			stmts = append(stmts, cfgStmt{words: words})
		case cfgTokLBrace:
			openPos := delim.start
			*pos++
			children, err := parseBlockStatements(tokens, pos, true)
			if err != nil {
				return nil, err
			}
			if *pos >= len(tokens) {
				return nil, opererr.New(
					"unterminated '{' block in smoke fixture config",
					cfgErrBraceWhy,
					"close every open block with '}' in the fixture's running.conf",
				)
			}
			closePos := tokens[*pos].start
			*pos++
			stmts = append(stmts, cfgStmt{
				words:      words,
				hasBlock:   true,
				openBrace:  openPos,
				closeBrace: closePos,
				children:   children,
			})
		case cfgTokRBrace:
			if len(words) > 0 {
				stmts = append(stmts, cfgStmt{words: words})
			}
		case cfgTokUnspecified, cfgTokWord, cfgTokString:
			panic("BUG: testsmoke: unexpected token kind after word loop")
		}
	}

	if expectClose {
		return nil, opererr.New(
			"unterminated '{' block in smoke fixture config",
			"unbalanced braces prevent safe separate-process bus endpoint injection",
			"close every open block with '}' in the fixture's running.conf",
		)
	}
	return stmts, nil
}

func isWordOrString(kind cfgTokenKind) bool {
	if kind == cfgTokWord {
		return true
	}
	return kind == cfgTokString
}

func isConfigSpace(ch byte) bool {
	switch ch {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func isConfigWordBreak(ch byte) bool {
	if isConfigSpace(ch) {
		return true
	}
	switch ch {
	case '{', '}', ';', '#', '"':
		return true
	default:
		return false
	}
}

func lexConfigTokens(conf string) ([]cfgToken, error) {
	var tokens []cfgToken
	n := len(conf)
	for i := 0; i < n; {
		ch := conf[i]
		if isConfigSpace(ch) {
			i++
			continue
		}
		if ch == '#' {
			for i < n && conf[i] != '\n' {
				i++
			}
			continue
		}
		switch ch {
		case '{':
			tokens = append(tokens, cfgToken{kind: cfgTokLBrace, val: "{", start: i, end: i + 1})
			i++
			continue
		case '}':
			tokens = append(tokens, cfgToken{kind: cfgTokRBrace, val: "}", start: i, end: i + 1})
			i++
			continue
		case ';':
			tokens = append(tokens, cfgToken{kind: cfgTokSemi, val: ";", start: i, end: i + 1})
			i++
			continue
		case '"':
			tok, next, err := lexQuotedString(conf, i)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			i = next
			continue
		}

		start := i
		for i < n && !isConfigWordBreak(conf[i]) {
			i++
		}
		tokens = append(tokens, cfgToken{kind: cfgTokWord, val: conf[start:i], start: start, end: i})
	}
	return tokens, nil
}

func lexQuotedString(conf string, start int) (cfgToken, int, error) {
	n := len(conf)
	i := start + 1
	var val textbuf.Buffer
	for i < n {
		c := conf[i]
		if c == '\\' {
			if i+1 < n {
				val.Byte(conf[i+1])
				i += 2
				continue
			}
		}
		if c == '"' {
			i++
			return cfgToken{kind: cfgTokString, val: val.String(), start: start, end: i}, i, nil
		}
		val.Byte(c)
		i++
	}
	return cfgToken{}, i, opererr.New(
		"unterminated quoted string in smoke fixture config",
		"unterminated strings prevent safe separate-process bus endpoint injection",
		"close the quoted string in the fixture's running.conf",
	)
}
