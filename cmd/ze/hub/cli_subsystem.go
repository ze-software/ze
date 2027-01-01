//go:build ze_ssh

// Design: docs/architecture/hub-architecture.md -- ze-cli SSH session subsystem wiring.
// Design: docs/architecture/api/ipc_protocol.md -- ze-cli v1 bounded delta session backend.
// Related: service_ssh.go -- registers ze-cli beside ze-config-upload on the hub SSH server.
// Related: session_factory.go -- shares authorization, command tree, login mode, and editor wiring.
// Related: cli_subsystem_editor.go -- configuration editor controller for config.* RPCs.
// Related: cli_subsystem_streams.go -- RBAC-gated multiplexed stream opener for !<sid> pushes.

package hub

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

var cliSubsystemSessionSeq atomic.Uint64

const (
	cliSubsystemFixCmd               = "ze ssh"
	cliSubsystemModeConfig           = "configure"
	cliSubsystemModeShortConfig      = "config"
	cliSubsystemExecStatus           = "ok"
	cliSubsystemErrorStatus          = "error"
	cliSubsystemConfigUnavailableMsg = "configuration mode is unavailable"
)

func registerCLISubsystem(
	srv *zessh.Server,
	params infra.HookParams,
	recorder audit.Recorder,
	reloadFn func() error,
	reloadWithOrigin func(sourceaccess.CommitOrigin) error,
	liveVerify liveVerifyFunc,
) error {
	if srv == nil {
		return opererr.New(
			"SSH server is missing",
			"The daemon cannot register the ze-cli SSH subsystem without an SSH server",
			"ze start --help",
		)
	}
	return srv.RegisterSessionSubsystem(protocol.SubsystemName, func(sessCtx zessh.SessionSubsystemContext) error {
		backend := newCLISubsystemBackend(sessCtx, params, recorder, reloadFn, reloadWithOrigin, liveVerify)
		defer backend.close()

		sess, err := protocol.NewServerSession(sessCtx.Channel, backend)
		if err != nil {
			return err
		}
		return sess.Run(sessCtx.Context)
	})
}

type cliSchemaBundle struct {
	hash              string
	commands          []protocol.CommandDescriptor
	yangSchema        json.RawMessage
	staticCompletions []protocol.CompletionItem
}

// cliSubsystemBackend implements protocol.Backend over the daemon's shared
// SSH session, dispatcher, editor, history, and stream-admission layers.
//
// Safe for concurrent use by ServerSession request dispatch and stream workers.
type cliSubsystemBackend struct {
	sessCtx          zessh.SessionSubsystemContext
	params           infra.HookParams
	recorder         audit.Recorder
	reloadFn         func() error
	reloadWithOrigin func(sourceaccess.CommitOrigin) error
	liveVerify       liveVerifyFunc
	sessionID        string
	authorize        cli.ConfigAuthorizer
	executor         zessh.CommandExecutor

	stateMu         sync.Mutex
	configPath      string
	namedConfig     string
	daemonOwnConfig bool
	schemaBundle    *cliSchemaBundle

	historyMu     sync.Mutex
	history       *cli.History
	historyClosed bool

	editor  *cliSubsystemEditor
	streams *cliSubsystemStreams
}

func newCLISubsystemBackend(
	sessCtx zessh.SessionSubsystemContext,
	params infra.HookParams,
	recorder audit.Recorder,
	reloadFn func() error,
	reloadWithOrigin func(sourceaccess.CommitOrigin) error,
	liveVerify liveVerifyFunc,
) *cliSubsystemBackend {
	seq := cliSubsystemSessionSeq.Add(1)
	var sidBuf textbuf.Buffer
	sidBuf.Str(sessCtx.User).Str("@ssh%").Str(time.Now().UTC().Format(time.RFC3339)).Byte('#').Uint(seq)

	var executor zessh.CommandExecutor
	if sessCtx.Server != nil {
		executor = sessCtx.Server.ExecutorForUser(sessCtx.Context, sessCtx.User, sessCtx.RemoteAddr, sessCtx.Authorizer)
	}
	var history *cli.History
	if params.Store != nil {
		history = cli.NewHistory(params.Store, sessCtx.User)
	}

	b := &cliSubsystemBackend{
		sessCtx:          sessCtx,
		params:           params,
		recorder:         recorder,
		reloadFn:         reloadFn,
		reloadWithOrigin: reloadWithOrigin,
		liveVerify:       liveVerify,
		sessionID:        sidBuf.String(),
		authorize:        sessionConfigAuthorizer(sessCtx.User, sessCtx.RemoteAddr, sessCtx.Authorizer),
		executor:         executor,
		configPath:       params.ConfigPath,
		daemonOwnConfig:  true,
		history:          history,
	}
	b.editor = newCLISubsystemEditor(b)
	b.streams = newCLISubsystemStreams(b)
	return b
}

func (b *cliSubsystemBackend) close() {
	if b.editor != nil {
		b.editor.close()
	}
	b.historyMu.Lock()
	b.historyClosed = true
	h := b.history
	b.historyMu.Unlock()
	if h != nil {
		h.Close()
	}
}

func (b *cliSubsystemBackend) apiServer() *pluginserver.Server {
	if b.params.APIServer == nil {
		return nil
	}
	return b.params.APIServer()
}

func (b *cliSubsystemBackend) registeredOperational() func(string) bool {
	if srv := b.apiServer(); srv != nil {
		return serverOperationalCommand(srv)
	}
	return nil
}

func (b *cliSubsystemBackend) resolveTargetConfig(requestedConfig string) (configPath, namedConfig string, daemonOwn bool, err error) {
	configPath = b.params.ConfigPath
	if requestedConfig == "" {
		return configPath, "", true, nil
	}
	if !fs.ValidPath(requestedConfig) {
		return "", "", false, opererr.New(
			fmt.Sprintf("configuration %q must be one stored filename", requestedConfig),
			"stored configuration names cannot contain directory separators or control characters",
			cliSubsystemFixCmd,
		)
	}
	if requestedConfig == "." {
		return "", "", false, opererr.New(
			fmt.Sprintf("configuration %q must be one stored filename", requestedConfig),
			"stored configuration names cannot be '.'",
			cliSubsystemFixCmd,
		)
	}
	if strings.ContainsAny(requestedConfig, "/\\\r\n\x00") {
		return "", "", false, opererr.New(
			fmt.Sprintf("configuration %q must be one stored filename", requestedConfig),
			"stored configuration names cannot contain directory separators or control characters",
			cliSubsystemFixCmd,
		)
	}
	daemonOwn = requestedConfig == filepath.Base(configPath)
	if !daemonOwn {
		configPath = requestedConfig
		namedConfig = requestedConfig
	}
	// Authorize entry BEFORE checking declared clients or store existence so
	// unauthorized operators cannot enumerate client names.
	if authErr := b.authorize.AuthorizeEntry(namedConfig); authErr != nil {
		return "", "", false, authErr
	}
	if b.params.Store == nil {
		return "", "", false, opererr.New(
			fmt.Sprintf("configuration %q is unavailable", requestedConfig),
			"no persistent configuration store is attached to this daemon",
			cliSubsystemFixCmd,
		)
	}
	if !daemonOwn {
		if refusal := undeclaredClientSessionRefusal(requestedConfig); refusal != nil {
			return "", "", false, refusal
		}
	}
	if !b.params.Store.Exists(configPath) {
		return "", "", false, opererr.New(
			fmt.Sprintf("configuration %q does not exist", requestedConfig),
			"no stored configuration matches the requested name",
			"show config list",
		)
	}
	return configPath, namedConfig, daemonOwn, nil
}

func (b *cliSubsystemBackend) Hello(_ context.Context, req protocol.HelloRequest) (protocol.HelloResponse, error) {
	configPath, namedConfig, daemonOwn, err := b.resolveTargetConfig(req.Config)
	if err != nil {
		return protocol.HelloResponse{}, err
	}

	b.stateMu.Lock()
	b.configPath = configPath
	b.namedConfig = namedConfig
	b.daemonOwnConfig = daemonOwn
	b.stateMu.Unlock()

	var warnings []protocol.LoginWarning
	if b.sessCtx.Server != nil {
		if fn := b.sessCtx.Server.LoginWarningsFunc(); fn != nil {
			for _, w := range fn() {
				warnings = append(warnings, protocol.LoginWarning{Message: w.Message, Command: w.Command})
			}
		}
	}

	canConfig := configPath != "" && configPath != "-" && b.params.Store != nil && b.authorize.AuthorizeEntry(namedConfig) == nil
	canConfigEdit := canConfig && authorizeScopedPermission(b.authorize, namedConfig, plugin.ConfigAuthSet)
	recoverableSecrets := canConfig && authorizeScopedPermission(b.authorize, namedConfig, plugin.ConfigAuthCommit)

	loginMode := sshclient.CLIModeCommand
	switch req.Mode {
	case "":
		mode, refusal := zessh.ResolveLoginMode(configuredLoginMode(b.params.RunningConfig))
		if refusal != nil {
			slogutil.Logger("cli.session").Warn(
				refusal.Problem(),
				"code", zessh.CodeSSHLoginModeInvalid,
				"user", b.sessCtx.User,
				"why", refusal.Why(),
				"fix", refusal.Fix(),
			)
			warnings = append(warnings, protocol.LoginWarning{
				Message: refusal.Problem() + ": " + refusal.Why(),
				Command: refusal.Fix(),
			})
		}
		if mode == zessh.LoginModeConfiguration && canConfig {
			loginMode = sshclient.CLIModeEdit
		}
	case sshclient.CLIModeCommand:
		loginMode = sshclient.CLIModeCommand
	case sshclient.CLIModeEdit:
		if err := b.checkConfigModeAvailable(configPath, namedConfig); err != nil {
			return protocol.HelloResponse{}, err
		}
		loginMode = sshclient.CLIModeEdit
	default:
		var tb textbuf.Buffer
		return protocol.HelloResponse{}, opererr.New(
			tb.Str("unknown CLI mode ").Quoted(req.Mode).String(),
			"ze-cli supports command and edit modes",
			cliSubsystemFixCmd,
		)
	}

	bundle, err := b.getSchemaBundle()
	if err != nil {
		return protocol.HelloResponse{}, err
	}

	confirmPending, confirmRemainingSec := currentConfirmStatus()
	aiAvailable := ai.RegisteredRunner() != nil && req.AIEnabled

	return protocol.HelloResponse{
		ProtocolVersion:     protocol.ProtocolVersion,
		ServerVersion:       version.Release(),
		User:                b.sessCtx.User,
		SchemaHash:          bundle.hash,
		SchemaMatch:         req.SchemaHash != "" && req.SchemaHash == bundle.hash,
		LoginMode:           loginMode,
		LoginWarnings:       warnings,
		CanConfig:           canConfig,
		CanConfigEdit:       canConfigEdit,
		RecoverableSecrets:  recoverableSecrets,
		ConfirmPending:      confirmPending,
		ConfirmRemainingSec: confirmRemainingSec,
		ConfirmMonitored:    monitoredCommitOpen(),
		AIAvailable:         aiAvailable,
		SessionID:           b.sessionID,
	}, nil
}

func (b *cliSubsystemBackend) SchemaGet(_ context.Context, _ protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	bundle, err := b.getSchemaBundle()
	if err != nil {
		return protocol.SchemaGetResponse{}, err
	}
	return protocol.SchemaGetResponse{
		SchemaHash:        bundle.hash,
		Commands:          slices.Clone(bundle.commands),
		YANGSchema:        slices.Clone(bundle.yangSchema),
		StaticCompletions: slices.Clone(bundle.staticCompletions),
	}, nil
}

func (b *cliSubsystemBackend) checkConfigModeAvailable(configPath, namedConfig string) error {
	if authErr := b.authorize.AuthorizeEntry(namedConfig); authErr != nil {
		return authErr
	}
	if configPath == "" {
		return opererr.New(
			cliSubsystemConfigUnavailableMsg,
			"this daemon has no persistent configuration path to edit",
			cliSubsystemFixCmd,
		)
	}
	if configPath == "-" {
		return opererr.New(
			cliSubsystemConfigUnavailableMsg,
			"stdin configurations cannot be edited persistently",
			cliSubsystemFixCmd,
		)
	}
	if b.params.Store == nil {
		return opererr.New(
			cliSubsystemConfigUnavailableMsg,
			"this daemon has no persistent configuration store to edit",
			cliSubsystemFixCmd,
		)
	}
	return nil
}

func (b *cliSubsystemBackend) enterConfigModeExecResponse(configPath, namedConfig string) protocol.CmdExecResponse {
	if availErr := b.checkConfigModeAvailable(configPath, namedConfig); availErr != nil {
		// refuse-by-default: guards protocol.ServerSession -- CmdExecResponse.Error carries the structured refusal while keeping the session open
		return protocol.CmdExecResponse{
			Status: cliSubsystemErrorStatus,
			Error:  operErrPayloadPtr(availErr, cliSubsystemConfigUnavailableMsg),
		}
	}
	return protocol.CmdExecResponse{Status: cliSubsystemExecStatus, ChangedMode: cliSubsystemModeConfig}
}

func (b *cliSubsystemBackend) ExecCommand(_ context.Context, req protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	trimmed := strings.TrimSpace(req.Line)
	if trimmed == "" {
		return protocol.CmdExecResponse{}, opererr.New(
			"command line is empty",
			"an operational command line is required",
			"show version",
		)
	}

	b.stateMu.Lock()
	configPath := b.configPath
	namedConfig := b.namedConfig
	b.stateMu.Unlock()

	if cli.IsConfigureCommand(trimmed) {
		return b.enterConfigModeExecResponse(configPath, namedConfig), nil
	}

	registered := b.registeredOperational()
	if cli.ShouldEnterConfigMode(trimmed, registered) {
		return b.enterConfigModeExecResponse(configPath, namedConfig), nil
	}

	if b.isInteractiveCommand(trimmed) {
		b.recordHistory(cli.ModeOperational, nil, req.Line, registered)
		return protocol.CmdExecResponse{
			Status: cliSubsystemExecStatus,
			InteractiveCommand: &protocol.InteractiveCommandInfo{
				CommandLine: trimmed,
				Cols:        req.TermCols,
				Rows:        req.TermRows,
			},
		}, nil
	}

	if b.executor == nil {
		return protocol.CmdExecResponse{}, errInteractiveUnavailable
	}

	rendered, execErr := b.executor(trimmed)
	if rendered != nil {
		defer rendered.TransportComplete()
	}
	if execErr == nil {
		execErr = flattenRecordRows(rendered)
	}
	b.recordHistory(cli.ModeOperational, nil, req.Line, registered)

	var text string
	var warnings []string
	var data json.RawMessage
	if rendered != nil {
		text = rendered.Output
		if rendered.Response != nil {
			warnings = slices.Clone(rendered.Response.Warnings)
		}
		data = extractCommandResponseData(rendered)
	}

	if execErr != nil {
		// refuse-by-default: guards protocol.ServerSession -- CmdExecResponse.Error carries the structured 3-part command refusal
		return protocol.CmdExecResponse{
			Status:   cliSubsystemErrorStatus,
			Data:     data,
			Text:     text,
			Warnings: warnings,
			Error:    operErrPayloadPtrFromExec(execErr),
		}, nil
	}

	return protocol.CmdExecResponse{
		Status:   cliSubsystemExecStatus,
		Data:     data,
		Text:     text,
		Warnings: warnings,
	}, nil
}

func (b *cliSubsystemBackend) Complete(_ context.Context, req protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	if req.Mode == cliSubsystemModeConfig || req.Mode == cliSubsystemModeShortConfig {
		line, underTop := cli.LineBehindTop(req.Line)
		if !strings.HasPrefix(line, "run ") {
			comp, err := cli.NewCompleter()
			if err != nil {
				return protocol.CmdCompleteResponse{}, err
			}
			var path []string
			if !underTop {
				path = req.Path
			}
			var tree *zeconfig.Tree
			if b.editor != nil {
				tree = b.editor.workingTree()
			}
			items := completionsToItems(comp.Complete(tree, line, path))
			return protocol.CmdCompleteResponse{Candidates: items}, nil
		}
		req.Line = strings.TrimPrefix(line, "run ")
	}

	completer, err := b.operationalCompleter()
	if err != nil {
		return protocol.CmdCompleteResponse{}, err
	}
	completions, err := completer.CompleteChecked(req.Line)
	if err != nil {
		return protocol.CmdCompleteResponse{}, err
	}
	return protocol.CmdCompleteResponse{Candidates: completionsToItems(completions)}, nil
}

func (b *cliSubsystemBackend) History(_ context.Context, req protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	mode, err := parseHistoryMode(req.Mode)
	if err != nil {
		return protocol.CmdHistoryResponse{}, err
	}

	var entries []string
	if mode == cli.ModeConfig && b.editor != nil {
		if activeEntries, ok, snapErr := b.editor.historySnapshot(); ok {
			if snapErr != nil {
				// refuse-by-default: guards protocol.ServerSession -- CmdHistoryResponse.Error carries the store refusal
				return protocol.CmdHistoryResponse{Error: operErrPayloadPtr(snapErr, "command history is unavailable")}, nil
			}
			entries = activeEntries
		}
	}

	if entries == nil && b.params.Store != nil {
		if mode == cli.ModeConfig {
			// Config history is owned by cliSubsystemEditor while active; outside an
			// active editor, load a fresh masked snapshot from storage.
			fresh := cli.NewHistory(b.params.Store, b.sessCtx.User)
			var snapErr error
			entries, snapErr = fresh.Snapshot(mode)
			fresh.Close()
			if snapErr != nil {
				// refuse-by-default: guards protocol.ServerSession -- CmdHistoryResponse.Error carries the store refusal
				return protocol.CmdHistoryResponse{Error: operErrPayloadPtr(snapErr, "command history is unavailable")}, nil
			}
		} else {
			b.historyMu.Lock()
			h := b.history
			closed := b.historyClosed
			b.historyMu.Unlock()
			if h != nil && !closed {
				var snapErr error
				entries, snapErr = h.Snapshot(mode)
				if snapErr != nil {
					// refuse-by-default: guards protocol.ServerSession -- CmdHistoryResponse.Error carries the store refusal
					return protocol.CmdHistoryResponse{Error: operErrPayloadPtr(snapErr, "command history is unavailable")}, nil
				}
			}
		}
	}

	if req.Limit > 0 && len(entries) > req.Limit {
		entries = entries[len(entries)-req.Limit:]
	}
	return protocol.CmdHistoryResponse{Entries: entries}, nil
}

func (b *cliSubsystemBackend) Editor() protocol.EditorController {
	return b.editor
}

func (b *cliSubsystemBackend) Streams() protocol.StreamOpener {
	return b.streams
}

func (b *cliSubsystemBackend) isInteractiveCommand(input string) bool {
	if srv := b.apiServer(); srv != nil {
		return sshInteractiveMatcher(srv)(input)
	}
	return plugindispatch.IsInteractiveCommand(input)
}

func (b *cliSubsystemBackend) recordHistory(mode cli.EditorMode, path []string, line string, registered func(string) bool) {
	targetMode, record := cli.HistoryCommandMode(mode, line, registered)
	if !record {
		return
	}
	b.historyMu.Lock()
	defer b.historyMu.Unlock()
	if b.history == nil {
		return
	}
	if b.historyClosed {
		return
	}
	_, _ = b.history.Record(targetMode, path, line) //nolint:errcheck // History write errors are exposed on Snapshot/LastWriteError.
}

func (b *cliSubsystemBackend) operationalCompleter() (*pluginAwareCommandCompleter, error) {
	cmdTree, err := buildCommandTree()
	if err != nil {
		return nil, fmt.Errorf("command tree: %w", err)
	}
	var arguments func(*command.Node) *command.Node
	if b.params.APIServer != nil && b.executor != nil {
		executor := b.executor
		query := func(line string) (string, error) {
			answer, execErr := executor(line)
			if answer == nil {
				return "", execErr
			}
			defer answer.TransportComplete()
			return plugin.ResponseJSON(answer.Response, execErr)
		}
		arguments = func(base *command.Node) *command.Node {
			srv := b.apiServer()
			if srv == nil {
				return base
			}
			return srv.WithArgCompletion(base, query)
		}
	}
	return newPluginAwareCommandCompleter(cmdTree, arguments, command.SurfaceSSH), nil
}

func (b *cliSubsystemBackend) getSchemaBundle() (*cliSchemaBundle, error) {
	b.stateMu.Lock()
	cached := b.schemaBundle
	b.stateMu.Unlock()
	if cached != nil {
		return cached, nil
	}

	bundle, err := buildCLISchemaBundle(b.apiServer())
	if err != nil {
		return nil, err
	}
	b.stateMu.Lock()
	if b.schemaBundle == nil {
		b.schemaBundle = bundle
	}
	cached = b.schemaBundle
	b.stateMu.Unlock()
	return cached, nil
}

func buildCLISchemaBundle(apiServer *pluginserver.Server) (*cliSchemaBundle, error) {
	cmdTree, err := buildCommandTree()
	if err != nil {
		return nil, fmt.Errorf("command tree: %w", err)
	}
	filteredTree := command.WithoutCommandPaths(cmdTree, streamingPathsOff(command.SurfaceSSH))
	commands := collectCommandDescriptors(filteredTree, apiServer)

	schema, err := zeconfig.YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("YANG config schema: %w", err)
	}
	yangJSON, err := encodeYANGSchemaTree(schema)
	if err != nil {
		return nil, fmt.Errorf("encode YANG schema: %w", err)
	}

	staticCompletions := completionsToItems(cli.NewCommandCompleter(filteredTree).Complete(""))

	hashInput := struct {
		Commands          []protocol.CommandDescriptor `json:"commands,omitempty"`
		YANGSchema        json.RawMessage              `json:"yang-schema,omitempty"`
		StaticCompletions []protocol.CompletionItem    `json:"static-completions,omitempty"`
	}{
		Commands:          commands,
		YANGSchema:        yangJSON,
		StaticCompletions: staticCompletions,
	}
	rawCanonical, err := json.Marshal(hashInput)
	if err != nil {
		return nil, fmt.Errorf("canonicalize schema bundle: %w", err)
	}
	sum := sha256.Sum256(rawCanonical)

	return &cliSchemaBundle{
		hash:              hex.EncodeToString(sum[:]),
		commands:          commands,
		yangSchema:        yangJSON,
		staticCompletions: staticCompletions,
	}, nil
}

func collectCommandDescriptors(tree *command.Node, apiServer *pluginserver.Server) []protocol.CommandDescriptor {
	byPath := make(map[string]protocol.CommandDescriptor)
	walkCommandTreeDescriptors(tree, "", byPath)

	if apiServer != nil {
		if d := apiServer.Dispatcher(); d != nil {
			streamingOff := make(map[string]bool)
			for _, p := range streamingPathsOff(command.SurfaceSSH) {
				streamingOff[strings.ToLower(p)] = true
			}
			for _, cmd := range d.Commands() {
				listed, err := command.ListedOnDaemonSurfaces(command.CommandRegistration{
					Path: cmd.Name, Kind: command.KindBuiltin, Hidden: cmd.Hidden,
				})
				if err != nil {
					continue
				}
				if !listed {
					continue
				}
				if streamingOff[strings.ToLower(cmd.Name)] {
					continue
				}
				byPath[strings.ToLower(cmd.Name)] = protocol.CommandDescriptor{
					Path:        cmd.Name,
					ShortHelp:   cmd.ShortHelp,
					Description: cmd.Description,
					ReadOnly:    cmd.ReadOnly,
					Hidden:      cmd.Hidden,
				}
			}
			for _, cmd := range d.Registry().All() {
				listed, err := command.ListedOnDaemonSurfaces(command.CommandRegistration{
					Path: cmd.Name, Kind: command.KindPlugin, Hidden: cmd.Hidden,
				})
				if err != nil {
					continue
				}
				if !listed {
					continue
				}
				if streamingOff[strings.ToLower(cmd.Name)] {
					continue
				}
				key := strings.ToLower(cmd.Name)
				if _, exists := byPath[key]; exists {
					continue
				}
				byPath[key] = protocol.CommandDescriptor{
					Path:        cmd.Name,
					ShortHelp:   cmd.ShortHelp,
					Description: cmd.Description,
					ReadOnly:    plugindispatch.IsReadOnlyPath(cmd.Name),
					Hidden:      cmd.Hidden,
				}
			}
		}
	}

	out := make([]protocol.CommandDescriptor, 0, len(byPath))
	for _, desc := range byPath {
		out = append(out, desc)
	}
	slices.SortFunc(out, func(a, b protocol.CommandDescriptor) int {
		return cmp.Compare(a.Path, b.Path)
	})
	return out
}

func walkCommandTreeDescriptors(node *command.Node, prefix string, out map[string]protocol.CommandDescriptor) {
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
		walkCommandTreeDescriptors(child, path, out)
	}
}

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

func encodeYANGSchemaTree(schema *zeconfig.Schema) (json.RawMessage, error) {
	if schema == nil {
		return json.RawMessage("{}"), nil
	}
	root := struct {
		Nodes []yangSchemaNodeJSON `json:"nodes,omitempty"`
	}{
		Nodes: collectSchemaChildrenJSON(schema),
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func collectSchemaChildrenJSON(cp zeconfig.ChildProvider) []yangSchemaNodeJSON {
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
			entry.Children = collectSchemaChildrenJSON(node)
		case *zeconfig.ListNode:
			entry.Kind = "list"
			entry.KeyName = node.KeyName
			entry.Hidden = node.Hidden
			entry.ShortHelp = node.ShortHelp
			entry.Description = node.Description
			entry.Children = collectSchemaChildrenJSON(node)
		default:
			entry.Kind = schemaKindName(child.Kind())
			if nested, ok := child.(zeconfig.ChildProvider); ok {
				entry.Children = collectSchemaChildrenJSON(nested)
			}
		}
		out = append(out, entry)
	}
	return out
}

func schemaKindName(kind zeconfig.NodeKind) string {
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

func completionsToItems(in []cli.Completion) []protocol.CompletionItem {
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

func scopedPermissionName(namedConfig, permission string) string {
	if namedConfig == "" {
		return permission
	}
	var tb textbuf.Buffer
	return tb.Str(permission).Byte(' ').Str(namedConfig).String()
}

func authorizeScopedPermission(authorize cli.ConfigAuthorizer, namedConfig, permission string) bool {
	if authorize == nil {
		return true
	}
	return authorize(scopedPermissionName(namedConfig, permission))
}

// monitoredCommitOpen reports whether the open window is a monitored commit.
func monitoredCommitOpen() bool {
	window := daemonConfirmWindow.Load()
	if window == nil {
		return false
	}
	status, open := window.Status()
	return open && status.Monitored
}

func currentConfirmStatus() (pending bool, remainingSec int) {
	window := daemonConfirmWindow.Load()
	if window == nil {
		return false, 0
	}
	status, open := window.Status()
	if !open {
		return false, 0
	}
	secs := int(status.Left() / time.Second)
	secs = max(secs, 0)
	return true, secs
}

func extractCommandResponseData(rendered *plugin.RenderedResponse) json.RawMessage {
	if rendered == nil {
		return nil
	}
	trimmed := strings.TrimSpace(rendered.Output)
	if trimmed != "" && json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}
	if rendered.Response != nil && rendered.Response.Data != nil {
		raw, err := json.Marshal(rendered.Response.Data)
		if err == nil && json.Valid(raw) {
			return json.RawMessage(raw)
		}
	}
	return nil
}

func operErrPayloadPtr(err error, fallbackProblem string) *protocol.OperErrPayload {
	payload := protocol.OperErrToPayload(err, fallbackProblem, cliSubsystemFixCmd)
	return &payload
}

func operErrPayloadPtrFromExec(err error) *protocol.OperErrPayload {
	payload := operErrPayloadFromExec(err)
	return &payload
}

func operErrPayloadFromExec(err error) protocol.OperErrPayload {
	if _, ok := errors.AsType[*opererr.Error](err); ok {
		return protocol.OperErrToPayload(err, "command execution failed", cliSubsystemFixCmd)
	}
	if errors.Is(err, plugindispatch.ErrUnauthorized) {
		wrapped := opererr.Wrap(
			err,
			plugin.UnauthorizedMessage,
			"your authorization profile does not allow this command",
			"ask an administrator for a profile allowing this command",
		)
		return protocol.OperErrToPayload(wrapped, "", "")
	}
	return protocol.OperErrToPayload(err, "the daemon could not execute the requested command", cliSubsystemFixCmd)
}

func parseHistoryMode(mode string) (cli.EditorMode, error) {
	switch mode {
	case "", "operational":
		return cli.ModeOperational, nil
	case cliSubsystemModeShortConfig, cliSubsystemModeConfig:
		return cli.ModeConfig, nil
	default:
		var tb textbuf.Buffer
		return cli.ModeOperational, opererr.New(
			tb.Str("unknown history mode ").Quoted(mode).String(),
			"command history belongs to operational or config mode",
			cliSubsystemFixCmd,
		)
	}
}
