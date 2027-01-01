// Design: docs/architecture/api/ipc_protocol.md -- RemoteModelSession over ze-cli protocol client
// Related: editor_backend.go -- EditorBackend and RemoteEditorHooks interfaces.
// Related: remote_editor.go -- RemoteEditorBackend shadow tree and tree-delta synchronization.
// Related: model.go -- cli.Model session lifecycle and interactive hand-off.

package cli

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const remoteExitTimeout = 500 * time.Millisecond

// RemoteSessionOptions configures a locally rendered cli.Model backed by a
// ze-cli protocol ClientSession.
type RemoteSessionOptions struct {
	Mode               string
	ConfigName         string
	TermCols           int
	TermRows           int
	AIEnabled          bool
	SchemaCacheDir     string
	SchemaHashOverride string
	InteractiveRunner  InteractiveRunnerFunc
	InteractiveMatch   func(string) bool
	// Heartbeat reads the heartbeats of the connection that carries the session, for
	// the state of a monitored commit. Nil reads none. It MUST NOT block: every redraw
	// calls it.
	Heartbeat func() HeartbeatReading
}

// RemoteModelSession owns a locally rendered cli.Model wired to a daemon's
// ze-cli protocol session.
//
// Caller MUST call Close when the session ends to cancel background operations
// and release model history and transcript resources.
type RemoteModelSession struct {
	ctx           context.Context
	cancel        context.CancelFunc
	client        *protocol.ClientSession
	model         Model
	remoteEd      *RemoteEditorBackend
	bundle        protocol.SchemaGetResponse
	completer     *RemoteCompleter
	streamTracker *remoteStreamTracker
	confirm       *remoteConfirmTracker
}

// NewRemoteModelSession negotiates hello over client, constructs a local Model
// wired to execute commands, config verbs, interactive PTY hand-offs, and
// login warnings over ze-cli, and selects the initial mode.
func NewRemoteModelSession(ctx context.Context, client *protocol.ClientSession, opts RemoteSessionOptions) (*RemoteModelSession, error) {
	if client == nil {
		return nil, opererr.New(
			"ze-cli protocol client is missing",
			"cannot initialize a remote CLI session without an open ze-cli connection",
			"ze ssh",
		)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	localBundle, localHash, localErr := LocalSchemaBundle()
	if localErr != nil {
		localHash = ""
	}
	helloHash := localHash
	if opts.SchemaHashOverride != "" {
		helloHash = opts.SchemaHashOverride
	}

	hello, err := client.Hello(ctx, protocol.HelloRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		ClientVersion:   version.Release(),
		Mode:            opts.Mode,
		Config:          opts.ConfigName,
		SchemaHash:      helloHash,
		Gzip:            true,
		TermCols:        opts.TermCols,
		TermRows:        opts.TermRows,
		AIEnabled:       opts.AIEnabled,
	})
	if err != nil {
		return nil, err
	}

	bundle, useLocalSchema, err := resolveSessionSchemaBundle(ctx, client, opts.SchemaCacheDir, hello, localBundle, localHash, localErr)
	if err != nil {
		return nil, err
	}

	sessCtx, cancel := context.WithCancel(ctx)
	streamTracker := newRemoteStreamTracker()
	confirmTracker := newRemoteConfirmTracker(sessCtx, client, streamTracker)
	confirmTracker.heartbeat = opts.Heartbeat
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.remoteConfirm = confirmTracker
	m.SetLiveViewAdmission(newRemoteLiveViewAdmission(client, streamTracker))
	m.SetMonitorFactory(newTrackedMonitorFactory(sessCtx, client, streamTracker))
	m.SetViewFactory(ViewKeyDashboard, newTrackedDashboardFactory(sessCtx, client, streamTracker))
	m.SetViewFactory(ViewKeyPing, newTrackedPingFactory(sessCtx, client, streamTracker))
	m.SetViewFactory(ViewKeyTraceroute, newTrackedTracerouteFactory(sessCtx, client, streamTracker))
	m.SetViewFactory(ViewKeyAI, newTrackedAIFactory(sessCtx, client, streamTracker))
	m.SetViewFactory(ViewKeyAIChat, newTrackedAIChatFactory(sessCtx, client, streamTracker))

	if len(hello.LoginWarnings) > 0 {
		warnings := make([]LoginWarning, 0, len(hello.LoginWarnings))
		for _, w := range hello.LoginWarnings {
			warnings = append(warnings, LoginWarning{
				Message: w.Message,
				Command: w.Command,
			})
		}
		m.SetLoginWarnings(warnings)
	}

	opHistory, opHistErr := fetchRemoteHistory(ctx, client, ModeOperational, remoteHistoryDefaultLimit)
	m.hydrateRemoteHistory(ModeOperational, opHistory, opHistErr)

	var remoteEd *RemoteEditorBackend
	if hello.CanConfig || hello.LoginMode == cmdEdit {
		remoteEd = NewRemoteEditorBackend(sessCtx, client, opts.ConfigName, hello.CanConfigEdit, hello.RecoverableSecrets)
		remoteEd.setConfirmTracker(confirmTracker)
		remoteEd.watch = newRemoteEditorWatch(sessCtx, client, streamTracker)
		m.statusMessage = welcomeStatus(hello.User)
		cfgHistory, cfgHistErr := remoteEd.FetchHistory(ctx, ModeConfig, remoteHistoryDefaultLimit)
		m.hydrateRemoteHistory(ModeConfig, cfgHistory, cfgHistErr)

		m.SetEditorBackend(remoteEd)
		if hello.LoginMode == cmdEdit {
			if err := remoteEd.EnterConfig(ctx); err != nil {
				cleanupRemoteSessionInit(confirmTracker, streamTracker, cancel, &m)
				return nil, err
			}
			m.syncRemoteEditorState()
		}
	}

	if hello.ConfirmPending {
		if openErr := confirmTracker.Open(ctx, hello.ConfirmRemainingSec, 0); openErr == nil && remoteEd != nil {
			remoteEd.mu.Lock()
			remoteEd.confirmPending = true
			remoteEd.confirmTracked = true
			remoteEd.mu.Unlock()
		}
		secs := confirmTracker.secondsLeft()
		if secs <= 0 && hello.ConfirmRemainingSec > 0 {
			secs = hello.ConfirmRemainingSec
		}
		if secs > 0 || confirmTracker.Snapshot().pending {
			m.confirmTimerActive = true
			m.confirmSecondsLeft = secs
			window := confirmTracker.Snapshot()
			if hello.ConfirmMonitored {
				window.monitored = true // The stream may not have answered yet.
			}
			if !window.drawnAsMonitored() {
				m.statusMessage = window.status(secs)
			}
		}
	}

	rc, err := NewRemoteCompleter(sessCtx, client, bundle, useLocalSchema)
	if err != nil {
		cleanupRemoteSessionInit(confirmTracker, streamTracker, cancel, &m)
		return nil, err
	}
	m.SetCommandCompleter(rc)
	m.SetConfigCompleter(rc)
	m.SetRegisteredOperational(rc.RecognizesOperational)
	m.SetCommandExecutor(remoteCommandExecutor(sessCtx, client, remoteEd, opts.TermCols, opts.TermRows))
	if opts.InteractiveRunner != nil {
		m.SetInteractiveRunner(opts.InteractiveMatch, opts.InteractiveRunner)
	}

	startMode := ModeOperational
	if hello.LoginMode == cmdEdit {
		startMode = ModeConfig
	}
	m.SetStartMode(startMode)
	if hello.LoginMode == cmdEdit {
		m.OfferResume()
	}

	return &RemoteModelSession{
		ctx:           sessCtx,
		cancel:        cancel,
		client:        client,
		model:         m,
		remoteEd:      remoteEd,
		bundle:        bundle,
		completer:     rc,
		streamTracker: streamTracker,
		confirm:       confirmTracker,
	}, nil
}

func cleanupRemoteSessionInit(confirmTracker *remoteConfirmTracker, streamTracker *remoteStreamTracker, cancel context.CancelFunc, m *Model) {
	confirmTracker.Close()
	streamTracker.closeAll()
	cancel()
	_ = m.Close() //nolint:errcheck // Cleanup model after failed remote session setup.
}

func resolveSessionSchemaBundle(
	ctx context.Context,
	client *protocol.ClientSession,
	cacheDir string,
	hello protocol.HelloResponse,
	localBundle protocol.SchemaGetResponse,
	localHash string,
	localErr error,
) (protocol.SchemaGetResponse, bool, error) {
	if hello.SchemaMatch {
		return localBundle, localErr == nil && localHash != "", nil
	}
	if hello.SchemaHash == "" {
		return localBundle, localErr == nil && localHash != "", nil
	}

	cache := NewSchemaCache(cacheDir)
	if cached, ok := cache.Load(hello.SchemaHash); ok {
		return cached, false, nil
	}

	fetched, err := client.SchemaGet(ctx, protocol.SchemaGetRequest{Gzip: true})
	if err != nil {
		return protocol.SchemaGetResponse{}, false, err
	}
	if err := verifySchemaBundleHash(fetched, hello.SchemaHash); err != nil {
		return protocol.SchemaGetResponse{}, false, err
	}
	fetched.SchemaHash = hello.SchemaHash
	if saveErr := cache.Save(fetched); saveErr != nil {
		logSchemaCacheSaveFailureOnce(saveErr)
	}
	return fetched, false, nil
}

// Model returns the configured local Bubble Tea Model for this remote session.
func (s *RemoteModelSession) Model() Model {
	if s == nil {
		return Model{}
	}
	return s.model
}

// Close exits any open remote configuration mode, cancels the session context,
// and closes the underlying Model.
func (s *RemoteModelSession) Close() error {
	if s == nil {
		return nil
	}
	if s.confirm != nil {
		s.confirm.Close()
	}
	if s.streamTracker != nil {
		s.streamTracker.closeAll()
	}
	var exitErr error
	if s.remoteEd != nil && s.client != nil && s.client.Err() == nil {
		exitCtx, cancelExit := context.WithTimeout(context.Background(), remoteExitTimeout)
		exitErr = s.remoteEd.ExitConfig(exitCtx)
		cancelExit()
	}
	if s.cancel != nil {
		s.cancel()
	}
	return errors.Join(exitErr, s.model.Close())
}

func remoteCommandExecutor(
	ctx context.Context,
	client *protocol.ClientSession,
	remoteEd *RemoteEditorBackend,
	cols, rows int,
) CommandExecutor {
	return func(line string) (CommandOutput, error) {
		resp, err := client.CmdExec(ctx, protocol.CmdExecRequest{
			Line:     line,
			TermCols: cols,
			TermRows: rows,
		})
		if err != nil {
			return CommandOutput{}, err
		}
		text := resp.Text
		if len(resp.Data) > 0 {
			text = string(resp.Data)
		}
		warning := textbuf.Join(resp.Warnings, "\n")
		if resp.Error != nil {
			return CommandOutput{
				Text:    text,
				Warning: warning,
			}, protocol.PayloadToOperErr(resp.Error)
		}
		if resp.InteractiveCommand != nil {
			return CommandOutput{
				InteractiveCommand: resp.InteractiveCommand.CommandLine,
				Warning:            warning,
			}, nil
		}
		if resp.ChangedMode != "" {
			if remoteEd != nil {
				if enterErr := remoteEd.EnterConfig(ctx); enterErr != nil {
					return CommandOutput{}, enterErr
				}
			}
			return CommandOutput{
				Text:        text,
				Warning:     warning,
				ChangedMode: resp.ChangedMode,
			}, nil
		}
		return CommandOutput{
			Text:    text,
			Warning: warning,
		}, nil
	}
}
