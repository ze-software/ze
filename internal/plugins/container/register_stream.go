// Design: docs/architecture/api/commands.md -- One-shot answer of a streaming command
// Related: command_log.go -- show container log, which this stream forwards to
// Related: internal/component/iface/cmd/register_rate.go -- reference streaming registration pattern

package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdMonitorLog          = "monitor container log"
	wireMonitorLog         = "ze-container:monitor-log"
	monitorLogPollInterval = 250 * time.Millisecond
)

//nolint:gochecknoinits // registration: the streaming handler and its one-shot RPC are discovered through registries
func init() {
	command.RegisterShape([]string{cmdMonitorLog}, command.ShapeTab)
	command.RegisterColumns([]string{cmdMonitorLog}, command.ColumnOrder{"name", "sequence", "time", "stream", "line"})
	command.RegisterAddressFields([]string{cmdMonitorLog})
	command.RegisterPipeFilters([]string{cmdMonitorLog}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Stream live log rows for one container",
		Argument:    command.ArgText,
		Keys:        []string{leafName},
		KeyKinds:    map[string]string{leafName: command.ValueKindName},
	})
	command.RegisterDefaultSelector([]string{cmdMonitorLog}, command.SelectByKey(leafName))

	plugindispatch.RegisterPluginStreamingHandler(cmdMonitorLog, plugindispatch.OneShotSample, cmdShowLog, streamContainerLog)
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: wireMonitorLog,
		Handler:    handleMonitorContainerLog,
	})
}

// errNoLogDispatcher refuses a log forward when no command dispatcher reaches
// the container plugin process.
var errNoLogDispatcher = errors.New("no command dispatcher reaches the container plugin")

// forwardContainerLog forwards a log query to cmdShowLog inside the plugin
// process. Tests replace it to exercise one-shot and streaming behavior without
// starting a plugin subprocess.
var forwardContainerLog = func(ctx *plugindispatch.CommandContext, name string, args []string) (*plugin.Response, error) {
	if ctx == nil {
		return nil, errNoLogDispatcher
	}
	d := ctx.Dispatcher()
	if d == nil {
		return nil, errNoLogDispatcher
	}
	var pipe []command.PipeOperation
	if name != "" {
		pipe = []command.PipeOperation{{Name: pipeOpLimit, Args: []string{leafName, name}}}
	}
	return d.ForwardToPluginWithPipe(ctx, cmdShowLog, args, pipe, ctx.PeerSelector())
}

// monitorLogFilter validates that at most one `| limit name <name>` filter is
// present on monitor container log.
func monitorLogFilter(args command.ValidatedArgs) (string, bool, *opererr.Error) {
	names := command.PipeKeyValues(args.PipeOperations(), pipeOpLimit, leafName)
	if len(names) == 0 {
		return "", false, nil
	}
	if len(names) > 1 {
		return "", false, opererr.New(
			cmdMonitorLog+": multiple limit name filters are not supported",
			cmdMonitorLog+" narrows to one container name at a time",
			command.LimitFix(cmdMonitorLog, leafName),
		)
	}
	return names[0], true, nil
}

// handleMonitorContainerLog answers the one-shot sample of monitor container
// log on non-streaming surfaces (MCP, REST, gRPC, web admin).
func handleMonitorContainerLog(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	name, _, refusal := monitorLogFilter(validated)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	return forwardContainerLog(ctx, name, nil)
}

// streamRefusedError marks a terminal StatusError returned by the container
// plugin (for example, an unknown container or log none) so the stream exits
// with that refusal instead of polling forever.
type streamRefusedError struct {
	msg string
}

func (e *streamRefusedError) Error() string { return e.msg }

func fetchContainerLogRows(ctx *plugindispatch.CommandContext, name string, args []string) ([]LogRow, error) {
	resp, err := forwardContainerLog(ctx, name, args)
	if err != nil {
		return nil, err
	}
	if resp.Status == plugin.StatusError {
		return nil, &streamRefusedError{msg: resp.Error}
	}
	var payload struct {
		Rows []LogRow `json:"rows"`
	}
	switch data := resp.Data.(type) {
	case plugin.RawJSON:
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			return nil, fmt.Errorf("monitor container log: could not decode plugin answer: %w", err)
		}
	case plugin.Map:
		encoded, err := json.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("monitor container log: could not encode plugin answer: %w", err)
		}
		if err := json.Unmarshal(encoded, &payload); err != nil {
			return nil, fmt.Errorf("monitor container log: could not decode plugin answer: %w", err)
		}
	default:
		return nil, errors.New("monitor container log: the container plugin answered no log document")
	}
	return payload.Rows, nil
}

// streamContainerLog polls show container log via ForwardToPluginWithPipe so
// both internal and forked plugin modes read state inside the plugin process.
// It runs until ctx is canceled.
func streamContainerLog(ctx context.Context, server plugindispatch.Runtime, w io.Writer, _ string, args command.ValidatedArgs) error {
	name, present, refusal := monitorLogFilter(args)
	if refusal != nil {
		return refusal
	}
	cmdCtx := &plugindispatch.CommandContext{Server: server, RequestContext: ctx, Sender: plugin.OperatorSender()}

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	if present {
		return streamOneContainerLog(ctx, cmdCtx, enc, name)
	}
	return streamAllContainerLogs(ctx, cmdCtx, enc)
}

func streamOneContainerLog(ctx context.Context, cmdCtx *plugindispatch.CommandContext, enc *json.Encoder, name string) error {
	var lastSeq uint64
	initial, err := fetchContainerLogRows(cmdCtx, name, nil)
	if err != nil {
		return err
	}
	for _, row := range initial {
		if err := enc.Encode(row); err != nil {
			return err
		}
		if row.Sequence > lastSeq {
			lastSeq = row.Sequence
		}
	}

	ticker := time.NewTicker(monitorLogPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			rows, pollErr := fetchContainerLogRows(cmdCtx, name, []string{leafAfter, textbuf.StringUint(lastSeq)})
			if pollErr != nil {
				if _, ok := errors.AsType[*streamRefusedError](pollErr); ok {
					return pollErr
				}
				continue
			}
			for _, row := range rows {
				if err := enc.Encode(row); err != nil {
					return err
				}
				if row.Sequence > lastSeq {
					lastSeq = row.Sequence
				}
			}
		}
	}
}

func streamAllContainerLogs(ctx context.Context, cmdCtx *plugindispatch.CommandContext, enc *json.Encoder) error {
	lastSeqByName := make(map[string]uint64)
	initial, err := fetchContainerLogRows(cmdCtx, "", nil)
	if err != nil {
		return err
	}
	for _, row := range initial {
		if err := enc.Encode(row); err != nil {
			return err
		}
		if row.Sequence > lastSeqByName[row.Name] {
			lastSeqByName[row.Name] = row.Sequence
		}
	}

	ticker := time.NewTicker(monitorLogPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			rows, pollErr := fetchContainerLogRows(cmdCtx, "", nil)
			if pollErr != nil {
				if _, ok := errors.AsType[*streamRefusedError](pollErr); ok {
					return pollErr
				}
				continue
			}
			for _, row := range rows {
				if row.Sequence <= lastSeqByName[row.Name] {
					continue
				}
				if err := enc.Encode(row); err != nil {
					return err
				}
				lastSeqByName[row.Name] = row.Sequence
			}
		}
	}
}
