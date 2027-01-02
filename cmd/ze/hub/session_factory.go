// Design: docs/architecture/hub-architecture.md -- SSH session model factory
// Related: service_ssh.go -- builds the factory into the SSH server (via the seam)
// Detail: session_editor.go -- newSessionEditor, shared with the attached console
//
// Compiled only under //go:build ze_ssh: the interactive ssh session model is
// ssh-only and dropped from the binary when ssh is compiled out.

//go:build ze_ssh

package hub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/infra"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// buildSessionModelFactory creates a SessionModelFactory that produces bubbletea
// models for SSH sessions. This is the logic formerly in ssh/session.go's
// createSessionModel, moved here to decouple ssh from cli.
// reloadFn is wired into every session editor as the reload notifier
// (see newSessionEditor); nil leaves commits non-transactional.
func buildSessionModelFactory(srv *zessh.Server, params infra.HookParams, reloadFn func() error) zessh.SessionModelFactory {
	return buildSessionModelFactoryWithHooks(srv, params, nil, reloadFn, nil, nil)
}

func buildSessionModelFactoryWithHooks(
	srv *zessh.Server,
	params infra.HookParams,
	recorder audit.Recorder,
	reloadFn func() error,
	reloadWithOrigin func(sourceaccess.CommitOrigin) error,
	liveVerify liveVerifyFunc,
) zessh.SessionModelFactory {
	log := slogutil.Logger("cli.session")

	return func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer, request zessh.SessionRequest) (tea.Model, error) {
		configPath := params.ConfigPath
		commitReload := reloadFn
		// namedConfig is the stored configuration the session edits when it is
		// not the daemon's own. Each config-mode permission the editor asks for
		// then carries the name (`config commit client-edge.conf`); the
		// daemon's own config asks for the bare strings.
		namedConfig := ""
		daemonOwnConfig := true
		authorize := sessionConfigAuthorizer(username, remoteAddr, authorizer)
		if request.ConfigName != "" {
			daemonOwnConfig = request.ConfigName == filepath.Base(configPath)
			if !daemonOwnConfig {
				configPath = request.ConfigName
				commitReload = nil
				namedConfig = request.ConfigName
			}
			// Authorize config entry BEFORE checking declared clients or store
			// existence so unauthorized operators cannot enumerate client names.
			if err := authorize.AuthorizeEntry(namedConfig); err != nil {
				return nil, err
			}
			if params.Store == nil {
				return nil, fmt.Errorf("configuration %q unavailable: no persistent store", request.ConfigName)
			}
			// The daemon's own config is never a client's, whatever its name,
			// as for the import (handleDataConfigUpdate).
			if !daemonOwnConfig {
				if refusal := undeclaredClientSessionRefusal(request.ConfigName); refusal != nil {
					return nil, refusal
				}
			}
			if !params.Store.Exists(configPath) {
				return nil, fmt.Errorf("configuration %q does not exist", request.ConfigName)
			}
		}
		// Build command tree for tab completion. The tree is rebuilt per session
		// and plugin commands are merged in lazily from the live dispatcher, so a
		// plugin registered (or gone) since the daemon started is reflected in the
		// next session's completion without a rebuild dance.
		cmdTree, err := buildCommandTree()
		if err != nil {
			return nil, fmt.Errorf("command tree: %w", err)
		}
		var cmdCompleter cli.CommandModeCompleter = cli.NewCommandCompleter(cmdTree)
		var registered func(string) bool
		if params.APIServer != nil {
			registered = serverOperationalCommand(params.APIServer())
		}

		// Collect login warnings.
		var warnings []contract.LoginWarning
		warningsFn := srv.LoginWarningsFunc()
		if warningsFn != nil {
			warnings = warningsFn()
		}
		if request.AIWarning != "" {
			warnings = append(warnings, contract.LoginWarning{Message: request.AIWarning})
		}

		var aiSess *aiSessionContext
		if request.AIForward.Enabled && request.DialAI != nil {
			var reporter plugin.RefusedLineReporter
			if params.APIServer != nil {
				reporter = func(ctx context.Context, caller plugin.CallerIdentity, line string, kind plugin.RefusalKind) {
					serverRefusalReporter(params.APIServer(), audit.SSH)(ctx, caller, line, kind)
				}
			}
			aiSess = &aiSessionContext{
				Enabled:         true,
				Provider:        request.AIForward.Provider,
				Model:           request.AIForward.Model,
				DialAI:          request.DialAI,
				Username:        username,
				RemoteAddr:      remoteAddr,
				Authorizer:      sshSessionPolicy(authorizer),
				Recorder:        recorder,
				RefusalReporter: reporter,
			}
		}

		// A client that asked for no mode (a plain ssh login) opens in the
		// configured login mode; one that asked keeps its own choice.
		startOperational := request.Mode == sshclient.CLIModeCommand
		if request.Mode == "" {
			mode, refusal := zessh.ResolveLoginMode(configuredLoginMode(params.RunningConfig))
			if refusal != nil {
				log.Warn(refusal.Problem(), "code", zessh.CodeSSHLoginModeInvalid, "user", username,
					"why", refusal.Why(), "fix", refusal.Fix())
				warnings = append(warnings, contract.LoginWarning{Message: refusal.Problem() + ": " + refusal.Why(), Command: refusal.Fix()})
			}
			startOperational = mode == zessh.LoginModeOperational
		}

		// contract.LoginWarning is a type alias of cli.LoginWarning; same type.
		cliWarnings := warnings

		// Get executors from the server.
		executor := srv.ExecutorForUser(sessionCtx, username, remoteAddr, authorizer)
		if params.APIServer != nil {
			var arguments func(*command.Node) *command.Node
			if executor != nil {
				query := func(line string) (string, error) {
					answer, err := executor(line)
					if answer == nil {
						return "", err
					}
					defer answer.TransportComplete()
					return plugin.ResponseJSON(answer.Response, err)
				}
				arguments = func(base *command.Node) *command.Node {
					server := params.APIServer()
					if server == nil {
						return base
					}
					return server.WithArgCompletion(base, query)
				}
			}
			cmdCompleter = newPluginAwareCommandCompleter(cmdTree, arguments, command.SurfaceSSH)
		}

		// Never attach an editor to a denied session. Even a redraw or a
		// completion could otherwise expose the configuration at ze>.
		withEditor := configPath != "" && configPath != "-" && params.Store != nil
		if withEditor {
			if err := authorize.AuthorizeEntry(namedConfig); err != nil {
				if request.Mode == sshclient.CLIModeEdit {
					return nil, err
				}
				if request.ConfigName != "" {
					return nil, err
				}
				withEditor = false
			}
		}
		if withEditor {
			var ed *cli.Editor
			var err error
			if daemonOwnConfig {
				ed, err = newSessionEditorWithHooks(params.Store, configPath, username, sessionOriginSSH, commitReload, reloadWithOrigin, cli.LiveVerifyHook(liveVerify))
			} else {
				ed, err = newSessionEditor(params.Store, configPath, username, sessionOriginSSH, commitReload)
			}
			if err != nil {
				if request.Mode == sshclient.CLIModeEdit {
					return nil, err
				}
				log.Warn("session editor creation failed", "user", username, "error", err)
			} else {
				if namedConfig == "" {
					ed.SetRunningPasswordSource(params.RunningConfig)
				}
				m, modelErr := cli.NewModel(ed, cli.FilesystemAuthorityDaemon)
				if modelErr == nil {
					m.SetAuditRecorder(recorder, audit.SSH, username, remoteAddr)
					// Only commits to the daemon's own config reload this SSH
					// listener; editing another stored or managed client config
					// cannot lock out this hub's SSH session.
					if daemonOwnConfig {
						origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, username, remoteAddr, false, true)
						// Only the SSH server has the socket, so the address and network
						// instance this session is connected to come from its origin.
						if carried, ok := sourceaccess.CommitOriginFromContext(sessionCtx); ok {
							if carried.Account != "" {
								origin.Account = carried.Account
							}
							origin.LocalAddr = carried.LocalAddr
							origin.LocalPort = carried.LocalPort
							origin.NetworkInstance = carried.NetworkInstance
						}
						m.SetCommitOrigin(origin)
						ed.SetMonitoredSession(request.Monitored)
					} else {
						m.SetCommitOrigin(sourceaccess.LocalCommitOrigin())
					}
					m.SetConfigAuthorizer(authorize, namedConfig)
					m.SetCommandCompleter(cmdCompleter)
					m.SetLineResolver(srv.LineResolver())
					m.SetRefusalReporter(sshModelRefusalReporter(params.APIServer, username, remoteAddr))
					m.SetRegisteredOperational(registered)
					m.SetHistory(cli.NewHistory(params.Store, username))
					if executor != nil {
						m.SetCommandExecutor(cliExecutor(executor))
						injectViewFactories(&m, executor, aiSess)
					}
					m.SetTranscript(sessionTranscript(username, remoteAddr))
					if monitorFn, ok := srv.MonitorFactoryForUser(username, remoteAddr, authorizer); ok {
						m.SetMonitorFactory(monitorFn)
					}
					// A typed line opens a live view only after the stream
					// admission authorized it under this session's identity.
					m.SetLiveViewAdmission(sshLiveViewAdmission(params.APIServer, username, remoteAddr, authorizer))
					m.SetLoginWarnings(cliWarnings)
					// SetStartMode, not SetMode: the session opens here, so
					// the welcome follows it onto the operational prompt
					// instead of staying behind in config mode. The executor
					// is installed above, which SetStartMode requires.
					if startOperational {
						m.SetStartMode(cli.ModeOperational)
					}
					// An earlier session of this user that was lost (an SSH
					// drop) left its pending changes behind: the new session
					// opens on the offer to resume them.
					m.OfferResume()
					return m, nil
				}

				modelErr = errors.Join(modelErr, ed.Close())
				log.Warn("session model creation failed", "user", username, "error", modelErr)
				if request.Mode == sshclient.CLIModeEdit {
					return nil, modelErr
				}
			}
		}
		if request.Mode == sshclient.CLIModeEdit {
			return nil, fmt.Errorf("configuration editing unavailable: no persistent configuration source")
		}

		// Keep the policy on the operational model so attempted mode
		// switches report the permission the user needs.
		m := cli.NewCommandModel(cli.FilesystemAuthorityDaemon)
		m.SetConfigAuthorizer(authorize, namedConfig)
		m.SetCommandCompleter(cmdCompleter)
		m.SetLineResolver(srv.LineResolver())
		m.SetRefusalReporter(sshModelRefusalReporter(params.APIServer, username, remoteAddr))
		m.SetRegisteredOperational(registered)
		if params.Store != nil {
			m.SetHistory(cli.NewHistory(params.Store, username))
		}
		if executor != nil {
			m.SetCommandExecutor(cliExecutor(executor))
			injectViewFactories(&m, executor, aiSess)
		}
		m.SetTranscript(sessionTranscript(username, remoteAddr))
		if monitorFn, ok := srv.MonitorFactoryForUser(username, remoteAddr, authorizer); ok {
			m.SetMonitorFactory(monitorFn)
		}
		m.SetLiveViewAdmission(sshLiveViewAdmission(params.APIServer, username, remoteAddr, authorizer))
		m.SetLoginWarnings(cliWarnings)
		return m, nil
	}
}

// sshModelRefusalReporter adapts serverRefusalReporter for interactive SSH and
// subsystem models so refusals carry the authenticated SSH user and remote addr
// even when the model is command-only without SetAuditRecorder.
func sshModelRefusalReporter(apiServer func() *pluginserver.Server, username, remoteAddr string) plugin.RefusedLineReporter {
	return func(ctx context.Context, caller plugin.CallerIdentity, line string, kind plugin.RefusalKind) {
		if apiServer == nil {
			return
		}
		srv := apiServer()
		if srv == nil {
			return
		}
		if caller.Username == "" {
			caller.Username = username
		}
		if caller.RemoteAddr == "" {
			caller.RemoteAddr = remoteAddr
		}
		if caller.Surface == "" {
			caller.Surface = audit.SSH
		}
		serverRefusalReporter(srv, audit.SSH)(ctx, caller, line, kind)
	}
}

// sessionConfigAuthorizer binds the editor's config-mode gate to the policy
// authentication bound to this connection, never to the daemon's live
// fallback. Entry and changes are both judged in
// the edit section (isReadOnly false). sshSessionPolicy turns a connection
// that carries no authorizer into one that denies everything: the SSH editor
// fails closed exactly as the SSH operational executor and the SSH config
// upload do. A daemon with no system.authorization still binds an authorizer
// that allows, so it stays permissive.
//
// The attached console shares newSessionEditor and never reaches this
// function: it authenticates nobody and keeps every verb.
func sessionConfigAuthorizer(username, remoteAddr string, authorizer plugin.Authorizer) cli.ConfigAuthorizer {
	policy := sshSessionPolicy(authorizer)
	return func(permission string) bool {
		return policy.Authorize(username, remoteAddr, permission, false)
	}
}

// undeclaredClientSessionRefusal refuses a session that names
// client-<name>.conf, the config a hub serves to one managed client, when no
// serving block of this daemon declares that client, and when the daemon
// serves no client at all: the editor's commit would record a version no
// client ever fetches. The import, the restore and the rollback refuse the
// same case, and the reason and the fix come from the import's producer.
//
// It answers nil for any other stored config and for a declared client. It
// never asks whether the client is connected: the hub may write a declared
// client's config at any time, and a client that is away fetches when it
// connects (docs/architecture/fleet-config.md, "Config Storage (Hub Side)").
//
// This is not an authorization check: it reads no profile and no user, and
// which users may open the editor is decided elsewhere.
//
// The declared clients are read when the session opens. The factory is built
// before the managed server starts, so a value captured at build time would
// name no client.
func undeclaredClientSessionRefusal(configName string) error {
	refusal := storagecli.UnservedClientConfigRefusal("config edit: "+configName+" was not opened", configName)
	if refusal == nil {
		return nil
	}
	return refusal
}

// buildCommandTree builds a command.Node tree from YANG command modules.
// transcriptSequence numbers the daemon's transcript files, so two sessions
// opened in the same second land in two files.
var transcriptSequence atomic.Uint64

// sessionTranscript opens the transcript for one interactive session when
// `environment { cli { transcript enabled } }` is set. The daemon owns the
// session's model (docs/guide/config-editor.md), so the file lives in the
// daemon's `$XDG_DATA_HOME/ze/transcripts/`, and the model's Close releases
// it when the session ends. The file name carries the daemon pid and the
// sequence number only: the username is authenticated, not sanitized (RADIUS
// and TACACS+ hand it back as sent), so it stays inside the header and never
// chooses a path. A nil writer records nothing.
func sessionTranscript(username, remoteAddr string) *cli.TranscriptWriter {
	tag := strconv.Itoa(os.Getpid()) + "-" + strconv.FormatUint(transcriptSequence.Add(1), 10)
	return cli.NewTranscriptWriter(cli.OpenTranscriptFile(tag), username, remoteAddr)
}

// buildCommandTree builds the operational command tree an SSH session
// completes against. A loader failure, such as a misspelled extension, is
// returned with its cause, so the session refuses to start rather than run
// with a nil tree.
func buildCommandTree() (*command.Node, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}
	tree := yang.BuildCommandTree(schema)
	command.WireValueHints(tree)
	return tree, nil
}

// configuredLoginMode answers the committed environment/ssh/login-mode value,
// read at each login so a commit applies to the next one. An empty answer
// means the leaf is not set, and the YANG default (operational) applies.
func configuredLoginMode(running func() map[string]any) string {
	if running == nil {
		return ""
	}
	environment, _ := running()["environment"].(map[string]any)
	sshSettings, _ := environment["ssh"].(map[string]any)
	switch value := sshSettings["login-mode"].(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		// A delivered config value is always a string; any other shape is a
		// Ze defect, refused by ResolveLoginMode as a mode it does not know.
		return fmt.Sprint(value)
	}
}
