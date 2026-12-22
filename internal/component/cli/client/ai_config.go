// Design: docs/architecture/ai-assistant.md -- laptop ai.conf loader and CLI override resolver
package client

import (
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	aiConfigFileName          = "ai.conf"
	aiConfigMaxBytes          = 1 << 20 // 1 MiB cap on laptop ai.conf.
	aiTokenMaxCount           = 8192
	aiFlagProfile             = "--ai-profile"
	aiFlagEndpoint            = "--ai-endpoint"
	aiFlagModel               = "--ai-model"
	aiExampleEndpoint         = "http://127.0.0.1:11434/v1"
	aiDefaultAnthropicBaseURL = "https://api.anthropic.com"
	aiDefaultOpenAIBaseURL    = "https://api.openai.com/v1"
	aiFixEndpointFlag         = "ze cli --ai-endpoint http://127.0.0.1:11434/v1"
	aiFixModelFlag            = "ze cli --ai-model <model>"
)

type aiCLIOptions struct {
	Profile  string
	NoAI     bool
	Endpoint string
	Model    string
}

type aiConfigFile struct {
	path             string
	forwardByDefault bool
	defaultProfile   string
	profiles         map[string]aiProfileSpec
}

type aiProfileSpec struct {
	provider  string
	baseURL   *url.URL
	model     string
	apiKeyEnv string
}

type aiTokKind uint8

const (
	aiTokEOF aiTokKind = iota
	aiTokWord
	aiTokString
	aiTokLBrace
	aiTokRBrace
	aiTokSemicolon
)

type aiToken struct {
	kind aiTokKind
	val  string
	line int
}

// loadAndResolveAI resolves the active SSH AI forwarding configuration for an
// interactive ze cli session. Returning (nil, false, nil) means AI forwarding
// is disabled for this session without error.
func loadAndResolveAI(opts aiCLIOptions) (*sshclient.AIForwardConfig, bool, error) {
	if opts.NoAI {
		return nil, false, nil
	}
	if err := validateAICLIOptions(opts); err != nil {
		return nil, false, err
	}
	confPath := config.ResolveConfigPath(aiConfigFileName)
	cfg, found, err := loadAIConfigFile(confPath)
	if err != nil {
		return nil, false, err
	}
	if !found {
		cfg = nil
	}
	return resolveAIConfig(cfg, opts, confPath)
}

func validateAICLIOptions(opts aiCLIOptions) error {
	if strings.HasPrefix(opts.Profile, "-") {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid value ").Quoted(opts.Profile).Str(" for ").Str(aiFlagProfile).String(),
			"profile names cannot start with a dash; a missing value may have consumed the next flag",
			"ze cli --ai-profile <name>",
		)
	}
	if strings.HasPrefix(opts.Endpoint, "-") {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid value ").Quoted(opts.Endpoint).Str(" for ").Str(aiFlagEndpoint).String(),
			"endpoint URLs cannot start with a dash; a missing value may have consumed the next flag",
			aiFixEndpointFlag,
		)
	}
	if strings.HasPrefix(opts.Model, "-") {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid value ").Quoted(opts.Model).Str(" for ").Str(aiFlagModel).String(),
			"model names cannot start with a dash; a missing value may have consumed the next flag",
			aiFixModelFlag,
		)
	}
	if opts.Endpoint != "" {
		if _, err := parseAndValidateAIBaseURL(opts.Endpoint, aiFlagEndpoint, aiFixEndpointFlag); err != nil {
			return err
		}
	}
	if opts.Model != "" {
		if err := validateAIModel(opts.Model, aiFlagModel, aiFixModelFlag); err != nil {
			return err
		}
	}
	return nil
}

func appendOctalPerm(tb *textbuf.Buffer, perm fs.FileMode) {
	tb.Byte('0')
	tb.Byte(byte('0' + ((perm >> 6) & 7)))
	tb.Byte(byte('0' + ((perm >> 3) & 7)))
	tb.Byte(byte('0' + (perm & 7)))
}

func loadAIConfigFile(path string) (*aiConfigFile, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		var tb textbuf.Buffer
		return nil, false, opererr.Wrap(
			err,
			tb.Str("cannot inspect AI config file ").Str(path).String(),
			"ze cli could not read file metadata before connecting",
			"chmod 0600 "+path,
		)
	}
	if !info.Mode().IsRegular() {
		var tb textbuf.Buffer
		return nil, false, opererr.New(
			tb.Str("AI config path ").Str(path).Str(" is not a regular file").String(),
			"ze cli reads laptop AI profiles only from a regular file",
			"replace "+path+" with a regular file and run chmod 0600 "+path,
		)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		var tb textbuf.Buffer
		tb.Str("AI config file ").Str(path).Str(" has unsafe permissions ")
		appendOctalPerm(&tb, perm)
		return nil, false, opererr.New(
			tb.String(),
			"group or other users can read or modify laptop AI forwarding settings",
			"chmod 0600 "+path,
		)
	}
	if info.Size() > aiConfigMaxBytes {
		var tb textbuf.Buffer
		return nil, false, opererr.New(
			tb.Str("AI config file ").Str(path).Str(" exceeds ").Int(aiConfigMaxBytes).Str(" bytes").String(),
			"ze cli limits laptop AI config size to avoid unbounded reads",
			"trim "+path+" to under 1 MiB",
		)
	}

	f, err := os.Open(path) //nolint:gosec // Operator-owned XDG config file.
	if err != nil {
		var tb textbuf.Buffer
		return nil, false, opererr.Wrap(
			err,
			tb.Str("cannot open AI config file ").Str(path).String(),
			"ze cli needs read access to load laptop AI profiles",
			"chmod 0600 "+path,
		)
	}
	defer f.Close() //nolint:errcheck // read-only file cleanup

	data, err := io.ReadAll(io.LimitReader(f, aiConfigMaxBytes+1))
	if err != nil {
		var tb textbuf.Buffer
		return nil, false, opererr.Wrap(
			err,
			tb.Str("cannot read AI config file ").Str(path).String(),
			"ze cli could not load laptop AI profiles",
			"check readability of "+path,
		)
	}
	parsed, err := parseAIConfig(path, string(data))
	if err != nil {
		return nil, false, err
	}
	return parsed, true, nil
}

// ValidateAIConfig checks ai.conf content without reading a file, selecting a
// profile or resolving API keys from the environment.
func ValidateAIConfig(text string) error {
	_, err := parseAIConfig(aiConfigFileName, text)
	return err
}

func parseAIConfig(path, text string) (*aiConfigFile, error) {
	if len(text) > aiConfigMaxBytes {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str("AI config file ").Str(path).Str(" exceeds ").Int(aiConfigMaxBytes).Str(" bytes").String(),
			"ze cli limits laptop AI config size to avoid unbounded reads",
			"trim "+path+" to under 1 MiB",
		)
	}
	tokens, err := tokenizeAIConfig(path, text)
	if err != nil {
		return nil, err
	}
	p := &aiConfigParser{path: path, tokens: tokens}
	return p.parseFile()
}

type aiConfigParser struct {
	path   string
	tokens []aiToken
	pos    int
}

func (p *aiConfigParser) peek() aiToken {
	if p.pos >= len(p.tokens) {
		return aiToken{kind: aiTokEOF}
	}
	return p.tokens[p.pos]
}

func (p *aiConfigParser) next() aiToken {
	tok := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *aiConfigParser) skipOptionalSemicolon() {
	if p.peek().kind == aiTokSemicolon {
		p.next()
	}
}

func (p *aiConfigParser) parseFile() (*aiConfigFile, error) {
	cfg := &aiConfigFile{
		path:     p.path,
		profiles: make(map[string]aiProfileSpec),
	}
	sawAIBlock := false
	for p.peek().kind != aiTokEOF {
		tok := p.next()
		if tok.kind != aiTokWord && tok.kind != aiTokString {
			var tb textbuf.Buffer
			return nil, p.syntaxErr(tok.line, tb.Str("unexpected token ").Quoted(tok.val).Str(" at top level").String(), "wrap profiles inside an ai { ... } block in "+p.path)
		}
		if tok.val != "ai" {
			var tb textbuf.Buffer
			return nil, p.syntaxErr(tok.line, tb.Str("unknown top-level key ").Quoted(tok.val).String(), "ai.conf accepts only the ai { ... } block; remove or rename "+tok.val+" in "+p.path)
		}
		if sawAIBlock {
			return nil, p.syntaxErr(tok.line, "duplicate ai block", "keep a single ai { ... } block in "+p.path)
		}
		sawAIBlock = true
		if err := p.parseAIBlock(cfg); err != nil {
			return nil, err
		}
	}
	if err := validateAIConfigCrossRefs(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (p *aiConfigParser) parseAIBlock(cfg *aiConfigFile) error {
	openTok := p.next()
	if openTok.kind != aiTokLBrace {
		return p.syntaxErr(openTok.line, "expected '{' after ai", "write ai { ... } in "+p.path)
	}
	sawForward := false
	sawDefault := false
	for {
		tok := p.peek()
		if tok.kind == aiTokEOF {
			return p.syntaxErr(openTok.line, "unterminated ai block", "add a closing '}' in "+p.path)
		}
		if tok.kind == aiTokRBrace {
			p.next()
			return nil
		}
		keyTok := p.next()
		if keyTok.kind != aiTokWord && keyTok.kind != aiTokString {
			var tb textbuf.Buffer
			return p.syntaxErr(keyTok.line, tb.Str("unexpected token ").Quoted(keyTok.val).Str(" in ai block").String(), "use forward-by-default, default-profile, or profile <name> { ... } in "+p.path)
		}
		switch keyTok.val {
		case "forward-by-default":
			if sawForward {
				return p.syntaxErr(keyTok.line, "duplicate forward-by-default in ai block", "specify forward-by-default once in "+p.path)
			}
			valTok, err := p.readScalar("forward-by-default")
			if err != nil {
				return err
			}
			b, err := config.ParseBoolStrict(valTok.val)
			if err != nil {
				var tb textbuf.Buffer
				return p.syntaxErr(valTok.line, tb.Str("invalid forward-by-default value ").Quoted(valTok.val).String(), "set forward-by-default true; or forward-by-default false; in "+p.path)
			}
			cfg.forwardByDefault = b
			sawForward = true
			p.skipOptionalSemicolon()
		case "default-profile":
			if sawDefault {
				return p.syntaxErr(keyTok.line, "duplicate default-profile in ai block", "specify default-profile once in "+p.path)
			}
			valTok, err := p.readScalar("default-profile")
			if err != nil {
				return err
			}
			if err := validateAIProfileName(valTok.val, p.path, valTok.line); err != nil {
				return err
			}
			cfg.defaultProfile = valTok.val
			sawDefault = true
			p.skipOptionalSemicolon()
		case "profile":
			if err := p.parseProfileBlock(cfg); err != nil {
				return err
			}
		default:
			var tb textbuf.Buffer
			return p.syntaxErr(keyTok.line, tb.Str("unknown key ").Quoted(keyTok.val).Str(" in ai block").String(), "valid keys in ai are forward-by-default, default-profile, and profile; fix "+p.path)
		}
	}
}

func (p *aiConfigParser) parseProfileBlock(cfg *aiConfigFile) error {
	nameTok, err := p.readScalar("profile name")
	if err != nil {
		return err
	}
	if err := validateAIProfileName(nameTok.val, p.path, nameTok.line); err != nil {
		return err
	}
	if _, exists := cfg.profiles[nameTok.val]; exists {
		var tb textbuf.Buffer
		return p.syntaxErr(nameTok.line, tb.Str("duplicate AI profile ").Quoted(nameTok.val).String(), "rename or remove the duplicate profile "+nameTok.val+" in "+p.path)
	}
	openTok := p.next()
	if openTok.kind != aiTokLBrace {
		var tb textbuf.Buffer
		var fix textbuf.Buffer
		return p.syntaxErr(
			openTok.line,
			tb.Str("expected '{' after profile ").Quoted(nameTok.val).String(),
			fix.Str("write profile ").Str(nameTok.val).Str(" { ... } in ").Str(p.path).String(),
		)
	}

	var spec aiProfileSpec
	var rawBaseURL string
	sawType := false
	sawBaseURL := false
	sawModel := false
	sawAPIKeyEnv := false

	for {
		tok := p.peek()
		if tok.kind == aiTokEOF {
			var tb textbuf.Buffer
			return p.syntaxErr(openTok.line, tb.Str("unterminated profile ").Quoted(nameTok.val).Str(" block").String(), "add a closing '}' in "+p.path)
		}
		if tok.kind == aiTokRBrace {
			p.next()
			break
		}
		keyTok := p.next()
		if keyTok.kind != aiTokWord && keyTok.kind != aiTokString {
			var tb textbuf.Buffer
			return p.syntaxErr(
				keyTok.line,
				tb.Str("unexpected token ").Quoted(keyTok.val).Str(" in profile ").Quoted(nameTok.val).String(),
				"valid keys in profile are type, base-url, model, and api-key-env; fix "+p.path,
			)
		}
		switch keyTok.val {
		case "type":
			if sawType {
				var tb textbuf.Buffer
				return p.syntaxErr(keyTok.line, tb.Str("duplicate type in profile ").Quoted(nameTok.val).String(), "specify type once in "+p.path)
			}
			valTok, err := p.readScalar("type")
			if err != nil {
				return err
			}
			if !sshclient.IsSupportedAIProvider(valTok.val) {
				var tb textbuf.Buffer
				return opererr.New(
					tb.Str(p.path).Str(" line ").Int(int64(valTok.line)).Str(": unsupported AI profile type ").Quoted(valTok.val).Str(" in profile ").Quoted(nameTok.val).String(),
					"supported AI profile types are openai-compatible, anthropic, and openai",
					"set type openai-compatible;, type anthropic;, or type openai; in "+p.path,
				)
			}
			spec.provider = valTok.val
			sawType = true
			p.skipOptionalSemicolon()
		case "base-url":
			if sawBaseURL {
				var tb textbuf.Buffer
				return p.syntaxErr(keyTok.line, tb.Str("duplicate base-url in profile ").Quoted(nameTok.val).String(), "specify base-url once in "+p.path)
			}
			valTok, err := p.readScalar("base-url")
			if err != nil {
				return err
			}
			rawBaseURL = valTok.val
			sawBaseURL = true
			p.skipOptionalSemicolon()
		case "model":
			if sawModel {
				var tb textbuf.Buffer
				return p.syntaxErr(keyTok.line, tb.Str("duplicate model in profile ").Quoted(nameTok.val).String(), "specify model once in "+p.path)
			}
			valTok, err := p.readScalar("model")
			if err != nil {
				return err
			}
			var field textbuf.Buffer
			field.Str(p.path).Str(" line ").Int(int64(valTok.line)).Str(": profile ").Quoted(nameTok.val).Str(" model")
			if err := validateAIModel(valTok.val, field.String(), "set model \"<model-id>\"; (1..128 bytes) in "+p.path); err != nil {
				return err
			}
			spec.model = valTok.val
			sawModel = true
			p.skipOptionalSemicolon()
		case "api-key-env":
			if sawAPIKeyEnv {
				var tb textbuf.Buffer
				return p.syntaxErr(keyTok.line, tb.Str("duplicate api-key-env in profile ").Quoted(nameTok.val).String(), "specify api-key-env once in "+p.path)
			}
			valTok, err := p.readScalar("api-key-env")
			if err != nil {
				return err
			}
			if err := validateAPIKeyEnv(valTok.val, p.path, valTok.line, nameTok.val); err != nil {
				return err
			}
			spec.apiKeyEnv = valTok.val
			sawAPIKeyEnv = true
			p.skipOptionalSemicolon()
		default:
			var tb textbuf.Buffer
			return p.syntaxErr(
				keyTok.line,
				tb.Str("unknown key ").Quoted(keyTok.val).Str(" in profile ").Quoted(nameTok.val).String(),
				"valid keys in profile are type, base-url, model, and api-key-env; fix "+p.path,
			)
		}
	}

	if !sawType {
		var tb textbuf.Buffer
		return p.syntaxErr(nameTok.line, tb.Str("profile ").Quoted(nameTok.val).Str(" is missing required key type").String(), "add type openai-compatible;, type anthropic;, or type openai; inside profile "+nameTok.val+" in "+p.path)
	}
	if !sawBaseURL {
		switch spec.provider {
		case sshclient.AIProviderAnthropic:
			rawBaseURL = aiDefaultAnthropicBaseURL
		case sshclient.AIProviderOpenAI:
			rawBaseURL = aiDefaultOpenAIBaseURL
		default:
			var tb textbuf.Buffer
			return p.syntaxErr(nameTok.line, tb.Str("profile ").Quoted(nameTok.val).Str(" is missing required key base-url").String(), "add base-url \""+aiExampleEndpoint+"\"; inside profile "+nameTok.val+" in "+p.path)
		}
	}
	var urlField textbuf.Buffer
	urlField.Str(p.path).Str(": profile ").Quoted(nameTok.val).Str(" base-url")
	parsedURL, err := parseAndValidateAIBaseURL(rawBaseURL, urlField.String(), "set base-url \""+aiExampleEndpoint+"\"; in "+p.path)
	if err != nil {
		return err
	}
	spec.baseURL = parsedURL
	if !sawModel {
		var tb textbuf.Buffer
		return p.syntaxErr(nameTok.line, tb.Str("profile ").Quoted(nameTok.val).Str(" is missing required key model").String(), "add model \"<model-id>\"; inside profile "+nameTok.val+" in "+p.path)
	}
	cfg.profiles[nameTok.val] = spec
	return nil
}

func (p *aiConfigParser) readScalar(label string) (aiToken, error) {
	tok := p.next()
	if tok.kind != aiTokWord && tok.kind != aiTokString {
		var tb textbuf.Buffer
		return aiToken{}, p.syntaxErr(tok.line, tb.Str("expected value for ").Str(label).Str(", got ").Quoted(tok.val).String(), "provide a scalar value for "+label+" in "+p.path)
	}
	return tok, nil
}

func (p *aiConfigParser) syntaxErr(line int, problem, fix string) error {
	var tb textbuf.Buffer
	tb.Str(p.path)
	if line > 0 {
		tb.Str(" line ").Int(int64(line))
	}
	tb.Str(": ").Str(problem)
	return opererr.New(
		tb.String(),
		"ze cli refused invalid laptop AI forwarding configuration before connecting",
		fix,
	)
}

func validateAIConfigCrossRefs(cfg *aiConfigFile) error {
	if cfg.defaultProfile != "" {
		if _, ok := cfg.profiles[cfg.defaultProfile]; !ok {
			return unknownAIProfileError(cfg.defaultProfile, cfg)
		}
	}
	if cfg.forwardByDefault && cfg.defaultProfile == "" {
		return opererr.New(
			cfg.path+": forward-by-default is true without default-profile",
			"ze cli does not know which profile to activate automatically",
			"set default-profile <name>; in "+cfg.path,
		)
	}
	return nil
}

func unknownAIProfileError(name string, cfg *aiConfigFile) error {
	names := make([]string, 0, len(cfg.profiles))
	for k := range cfg.profiles {
		names = append(names, k)
	}
	slices.Sort(names)
	var problem textbuf.Buffer
	var why textbuf.Buffer
	problem.Str("unknown AI profile ").Quoted(name)
	why.Str("profile ").Quoted(name).Str(" is not defined in ").Str(cfg.path)
	if len(names) > 0 {
		why.Str(" (defined profiles: ").Join(names, ", ").Byte(')')
	}
	fix := "define profile " + name + " { ... } in " + cfg.path
	if len(names) > 0 {
		fix = "ze cli --ai-profile " + names[0]
	}
	return opererr.New(problem.String(), why.String(), fix)
}

func validateAIProfileName(name, path string, line int) error {
	if name == "" {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(path).Str(" line ").Int(int64(line)).Str(": empty AI profile name").String(),
			"profile names must be non-empty identifiers",
			"give the profile a name in "+path,
		)
	}
	if strings.HasPrefix(name, "-") {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(path).Str(" line ").Int(int64(line)).Str(": invalid AI profile name ").Quoted(name).String(),
			"profile names cannot start with a dash",
			"rename the profile in "+path,
		)
	}
	if hasControlChar(name) {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(path).Str(" line ").Int(int64(line)).Str(": invalid AI profile name ").Quoted(name).String(),
			"profile names cannot contain control characters",
			"rename the profile without control characters in "+path,
		)
	}
	if strings.ContainsAny(name, " \t\r\n") {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(path).Str(" line ").Int(int64(line)).Str(": invalid AI profile name ").Quoted(name).String(),
			"profile names cannot contain whitespace",
			"rename the profile without whitespace in "+path,
		)
	}
	return nil
}

func parseAndValidateAIBaseURL(raw, field, fix string) (*url.URL, error) {
	if raw == "" {
		return nil, opererr.New(
			field+" is empty",
			"an HTTP or HTTPS endpoint URL with a host is required",
			fix,
		)
	}
	if hasControlChar(raw) {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str(field).Byte(' ').Quoted(raw).Str(" contains control characters").String(),
			"control characters are rejected in AI endpoint URLs",
			fix,
		)
	}
	u, err := url.Parse(raw)
	if err != nil {
		var tb textbuf.Buffer
		return nil, opererr.Wrap(
			err,
			tb.Str("invalid ").Str(field).Byte(' ').Quoted(raw).String(),
			"AI endpoint URL could not be parsed",
			fix,
		)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" {
		if scheme != "https" {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str("invalid ").Str(field).Str(" scheme ").Quoted(u.Scheme).Str(" in ").Quoted(raw).String(),
				"only http and https AI endpoint URLs are allowed",
				fix,
			)
		}
	}
	if u.Hostname() == "" {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str("invalid ").Str(field).Byte(' ').Quoted(raw).Str(": missing host").String(),
			"AI endpoint URL must include a hostname or IP address",
			fix,
		)
	}
	if u.Fragment != "" {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str("invalid ").Str(field).Byte(' ').Quoted(raw).Str(": URL fragments are not allowed").String(),
			"base-url is used as an HTTP request prefix",
			fix,
		)
	}
	u.Scheme = scheme
	return u, nil
}

func validateAIModel(model, field, fix string) error {
	if len(model) < 1 {
		var problem textbuf.Buffer
		var why textbuf.Buffer
		return opererr.New(
			problem.Str("invalid ").Str(field).Str(" length ").Int(int64(len(model))).Str(" bytes").String(),
			why.Str("model identifiers must be between 1 and ").Int(sshclient.MaxAIModelBytes).Str(" bytes").String(),
			fix,
		)
	}
	if len(model) > sshclient.MaxAIModelBytes {
		var problem textbuf.Buffer
		var why textbuf.Buffer
		return opererr.New(
			problem.Str("invalid ").Str(field).Str(" length ").Int(int64(len(model))).Str(" bytes").String(),
			why.Str("model identifiers must be between 1 and ").Int(sshclient.MaxAIModelBytes).Str(" bytes").String(),
			fix,
		)
	}
	if hasControlChar(model) {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid ").Str(field).Byte(' ').Quoted(model).String(),
			"model identifiers cannot contain control characters",
			fix,
		)
	}
	return nil
}

func validateAPIKeyEnv(name, path string, line int, profile string) error {
	if name == "" {
		return nil
	}
	if !isPOSIXEnvName(name) {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(path).Str(" line ").Int(int64(line)).Str(": invalid api-key-env ").Quoted(name).Str(" in profile ").Quoted(profile).String(),
			"api-key-env must be a valid POSIX environment variable name ([A-Za-z_][A-Za-z0-9_]*)",
			"set api-key-env \"OPENAI_API_KEY\"; in "+path,
		)
	}
	return nil
}

func isPOSIXEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

func hasControlChar(s string) bool {
	for i := range len(s) {
		c := s[i]
		if c < 0x20 {
			return true
		}
		if c == 0x7f {
			return true
		}
	}
	return false
}

func resolveAIConfig(cfg *aiConfigFile, opts aiCLIOptions, confPath string) (*sshclient.AIForwardConfig, bool, error) {
	if opts.NoAI {
		return nil, false, nil
	}
	if err := validateAICLIOptions(opts); err != nil {
		return nil, false, err
	}

	if cfg == nil {
		return resolveAIWithoutFile(opts, confPath)
	}

	profileName := opts.Profile
	if profileName == "" {
		hasOverride := opts.Endpoint != "" || opts.Model != ""
		if !hasOverride && !cfg.forwardByDefault {
			return nil, false, nil
		}
		if cfg.defaultProfile == "" {
			return resolveAIWithoutFile(opts, confPath)
		}
		profileName = cfg.defaultProfile
	}

	spec, ok := cfg.profiles[profileName]
	if !ok {
		return nil, false, unknownAIProfileError(profileName, cfg)
	}

	baseURLCopy := *spec.baseURL
	resolved := &sshclient.AIForwardConfig{
		Provider:  spec.provider,
		BaseURL:   &baseURLCopy,
		Model:     spec.model,
		APIKeyEnv: spec.apiKeyEnv,
	}
	if opts.Endpoint != "" {
		u, err := parseAndValidateAIBaseURL(opts.Endpoint, aiFlagEndpoint, aiFixEndpointFlag)
		if err != nil {
			return nil, false, err
		}
		resolved.BaseURL = u
	}
	if opts.Model != "" {
		resolved.Model = opts.Model
	}
	return resolved, true, nil
}

func resolveAIWithoutFile(opts aiCLIOptions, confPath string) (*sshclient.AIForwardConfig, bool, error) {
	if opts.Profile != "" {
		var problem textbuf.Buffer
		var why textbuf.Buffer
		return nil, false, opererr.New(
			problem.Str("unknown AI profile ").Quoted(opts.Profile).String(),
			why.Str("AI config file ").Str(confPath).Str(" does not exist or defines no default profile").String(),
			"create "+confPath+" with chmod 0600 or pass --ai-endpoint and --ai-model",
		)
	}
	if opts.Endpoint == "" && opts.Model == "" {
		return nil, false, nil
	}
	if opts.Endpoint == "" {
		return nil, false, opererr.New(
			"--ai-model requires an endpoint URL",
			"no active profile was found in "+confPath,
			aiFixEndpointFlag+" --ai-model "+opts.Model,
		)
	}
	if opts.Model == "" {
		return nil, false, opererr.New(
			"--ai-endpoint requires a model name",
			"no active profile was found in "+confPath,
			"ze cli --ai-endpoint "+opts.Endpoint+" --ai-model <model>",
		)
	}
	u, err := parseAndValidateAIBaseURL(opts.Endpoint, aiFlagEndpoint, aiFixEndpointFlag)
	if err != nil {
		return nil, false, err
	}
	return &sshclient.AIForwardConfig{
		Provider: sshclient.AIProviderOpenAICompat,
		BaseURL:  u,
		Model:    opts.Model,
	}, true, nil
}

func tokenizeAIConfig(path, text string) ([]aiToken, error) {
	var tokens []aiToken
	i := 0
	line := 1
	n := len(text)
	for i < n {
		if len(tokens) >= aiTokenMaxCount {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str(path).Str(" line ").Int(int64(line)).Str(": AI config exceeds ").Int(aiTokenMaxCount).Str(" tokens").String(),
				"ze cli limits ai.conf token count to prevent unbounded parsing",
				"simplify "+path,
			)
		}
		c := text[i]
		if c == ' ' {
			i++
			continue
		}
		if c == '\t' {
			i++
			continue
		}
		if c == '\r' {
			i++
			continue
		}
		if c == '\n' {
			line++
			i++
			continue
		}
		if c == '#' {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && text[i+1] == '/' {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}
		switch c {
		case '{':
			tokens = append(tokens, aiToken{kind: aiTokLBrace, val: "{", line: line})
			i++
		case '}':
			tokens = append(tokens, aiToken{kind: aiTokRBrace, val: "}", line: line})
			i++
		case ';':
			tokens = append(tokens, aiToken{kind: aiTokSemicolon, val: ";", line: line})
			i++
		case '"', '\'':
			tok, nextIdx, nextLine, err := readAIQuotedString(path, text, i, line)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			i = nextIdx
			line = nextLine
		default:
			start := i
			for i < n && !isAIWordTerminator(text, i) {
				i++
			}
			tokens = append(tokens, aiToken{kind: aiTokWord, val: text[start:i], line: line})
		}
	}
	return tokens, nil
}

func isAIWordTerminator(text string, i int) bool {
	c := text[i]
	switch c {
	case ' ', '\t', '\r', '\n', '{', '}', ';', '"', '\'', '#':
		return true
	case '/':
		return i+1 < len(text) && text[i+1] == '/'
	default:
		return false
	}
}

func readAIQuotedString(path, text string, start, line int) (aiToken, int, int, error) {
	quote := text[start]
	openLine := line
	i := start + 1
	var b strings.Builder
	for i < len(text) {
		c := text[i]
		if c == quote {
			return aiToken{kind: aiTokString, val: b.String(), line: openLine}, i + 1, line, nil
		}
		if c == '\n' {
			line++
			b.WriteByte(c)
			i++
			continue
		}
		if c == '\\' && i+1 < len(text) {
			i++
			esc := text[i]
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\', '"', '\'':
				b.WriteByte(esc)
			default:
				var tb textbuf.Buffer
				return aiToken{}, 0, 0, opererr.New(
					tb.Str(path).Str(" line ").Int(int64(line)).Str(": unsupported escape \\").Byte(esc).Str(" in string").String(),
					"only \\n, \\r, \\t, \\\\, \\\", and \\' escapes are recognized",
					"fix the quoted string in "+path,
				)
			}
			i++
			continue
		}
		b.WriteByte(c)
		i++
	}
	var tb textbuf.Buffer
	return aiToken{}, 0, 0, opererr.New(
		tb.Str(path).Str(" line ").Int(int64(openLine)).Str(": unterminated quoted string").String(),
		"ze cli reached end of file before the closing quote",
		"add the closing quote in "+path,
	)
}
