// Design: docs/guide/vpp.md -- synchronous original-file startup receipt
// Related: vpp.go -- managed PID binding and failed-child retirement
// Related: lcp_sync.go -- the other command that goes over executeCLI
// API: https://github.com/FDio/vpp/blob/cbba0451bb0af02a3ab8e163f6f99062782258e6/src/vlibmemory/vlib_api.c
// vl_api_cli_inband_t_handler waits for vlib_cli_input and returns its result.
// GoVPP v0.13.0: https://github.com/FDio/govpp/blob/v0.13.0/api/api.go
package vpp

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
)

// ExecuteStartupCLI executes the original command file once on the supplied
// connected generation. A successful return requires the exact typed native
// completion, zero Retval, stream Close and an unchanged live generation.
// The caller MUST supply a non-nil context and retain its original connector
// and generation. On an uncertain result it MUST NOT replay the command on
// another connection. This operation grants no process-retirement authority.
// Safe for concurrent use on distinct startup lifetimes; the caller owns
// serialization and one invocation per file for each native process lifetime.
func ExecuteStartupCLI(ctx context.Context, connector *Connector, generation uint64, path string) (failure error) {
	defer func() {
		if failure != nil {
			failure = startupCLIExecutionError(path, failure)
		}
	}()
	if path == "" {
		return errors.New("startup CLI requires the original file path")
	}
	if err := validateStartupCLIPath(path); err != nil {
		return err
	}
	return executeCLI(ctx, connector, generation, "exec "+path)
}

// executeCLI is queryCLI for a command whose text nobody reads.
func executeCLI(ctx context.Context, connector *Connector, generation uint64, command string) error {
	_, err := queryCLI(ctx, connector, generation, command)
	return err
}

// queryCLI sends one command to VPP on the connected generation and answers its text. It
// succeeds only on the exact typed reply with a zero Retval, a stream that closed, and a
// generation that did not change. After an error the caller cannot know whether VPP ran the
// command. command MUST be text of Ze's code or a value that passed a check for VPP's command
// line, because VPP reads it as a command.
func queryCLI(ctx context.Context, connector *Connector, generation uint64, command string) (text string, failure error) {
	if ctx == nil {
		return "", errors.New("a VPP command requires a context")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if connector == nil {
		return "", errors.New("a VPP command requires the original VPP connector")
	}
	if generation == 0 {
		return "", errors.New("a VPP command requires a connected generation")
	}
	stream, err := connector.NewStreamForGeneration(ctx, generation)
	if err != nil {
		return "", err
	}
	if stream == nil {
		return "", errors.New("VPP returned no native stream for a command")
	}
	endLongRead := connector.BeginLongRead("cli")
	defer endLongRead()
	defer func() {
		failure = errors.Join(failure, stream.Close())
		failure = errors.Join(failure, ctx.Err())
		current, err := connector.ConnectionGeneration()
		if err != nil {
			failure = errors.Join(failure, err)
			return
		}
		if current != generation {
			failure = errors.Join(failure, errVppGenerationChanged)
		}
	}()
	if err := stream.SendMsg(&startupCLIRequest{Cmd: command}); err != nil {
		return "", err
	}
	message, err := stream.RecvMsg()
	if err != nil {
		return "", err
	}
	connector.RecordReply()
	reply, ok := message.(*startupCLIReply)
	if !ok {
		return "", fmt.Errorf("VPP answered a command with the unexpected reply %T", message)
	}
	if reply == nil {
		return "", errors.New("VPP answered a command with no completion reply")
	}
	if reply.Retval != 0 {
		return "", fmt.Errorf("native CLI result %d: %s", reply.Retval, reply.Reply)
	}
	return reply.Reply, nil
}

func startupCLIExecutionError(path string, cause error) error {
	return opererr.Wrap(cause, "VPP startup command file "+strconv.Quote(path)+" did not complete",
		"Correct the native commands or file access. VPP runs the file once, so a VPP that stays can lack some of its commands until it restarts.",
		"ze doctor")
}

// runManagedStartupSteps prepares a VPP that answers its API and that nothing uses
// yet. The check of what it loaded comes first, so nothing is programmed in a VPP
// that Ze does not use.
func (m *VPPManager) runManagedStartupSteps(ctx context.Context, owned managedConnection) error {
	if m.startFiles != nil {
		if err := m.settleModuleCheck(ctx, owned); err != nil {
			return err
		}
	}
	m.reportAbsentPlugins()
	m.publishLCP()
	lcp := m.settings.LCP.Enabled && !m.lcpOff
	if m.settings.StartupCLIFile == "" {
		report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)
		if !lcp {
			return nil
		}
	}
	if owned.connector != m.connector.Identity() {
		return startupCLIExecutionError(m.settings.StartupCLIFile, errors.New("startup CLI belongs to another supervised connector"))
	}
	bounded, cancel := context.WithTimeout(ctx, startupReadyTimeout)
	defer cancel()
	if m.settings.StartupCLIFile != "" {
		if err := m.runStartupCLIOnce(bounded, owned); err != nil {
			return err
		}
	}
	if lcp {
		if err := EnableLCPOSIProtocols(bounded, m.connector, owned.generation); err != nil {
			return err
		}
	}
	return nil
}

// activateManagedRuntime is the post-bind startup barrier. Its caller MUST
// pass only the child receipt returned by this connector's bindManagedProcess.
// Failure follows runOnce's original kill, Wait and retirement branch. An
// absent optional file neither opens nor executes a file. No worker or
// reconnect hook owns this operation, so it runs once for each manager-owned
// child startup.
func (m *VPPManager) activateManagedRuntime(ctx context.Context, owned managedConnection,
	connect func(string) (runtimeStatsClient, error)) (*runtimeStats, error) {
	if m.startFiles == nil && m.settings.StartupCLIFile == "" && !m.settings.LCP.Enabled {
		clearStartRefusalReports()
		report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)
		m.loggedRefusal = ""
		return m.activateRuntimeStats(ctx, connect)
	}
	if err := m.runManagedStartupSteps(ctx, owned); err != nil {
		return nil, err
	}
	if m.startFiles == nil {
		clearStartRefusalReports()
		m.loggedRefusal = ""
	}
	return m.activateRuntimeStatsGeneration(ctx, owned.generation, connect)
}
