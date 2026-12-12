// Design: docs/architecture/testing/ci-format.md -- record-answer test plugin
// Related: cmd_engine_steps.go -- the other SDK plugin a .ci spawns
//          ../../../pkg/plugin/records.go -- Records, the walk a handler answers with
//          ../../../pkg/plugin/sdk/sdk_engine.go -- DispatchCommandAnswer, the streamed read
//
// CmdRecordPlugin is a Go SDK plugin that answers commands with a walk and
// reads an engine answer as one. It exists because the record path has two
// halves and only a running daemon joins them. A plugin's own rows travel to an
// operator through execute-command. An engine command's rows travel back
// through dispatch-command. Six .ci files under test/plugin/ drive it, and
// test/ui/cli-argument-refused-plugin-route.ci drives recordArgumentCommand.

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// recordPluginName is the plugin name a .ci file must declare:
//
//	bus { endpoint record-plugin { external { run "le mock record-plugin" } } }
//
// The spawn env binds the connect-back token to this exact name.
const recordPluginName = "record-plugin"

// The commands this plugin registers. Each one is one property of the record
// path, so a .ci that fails names the half that broke.
// recordsKeyRows is the Records key every row-shaped answer in this plugin uses.
const recordsKeyRows = "rows"

const (
	recordWalkCommand     = "show test records walk"
	recordFaultCommand    = "show test records fault"
	recordDocumentCommand = "show test records document"
	recordEngineCommand   = "show test engine answer"
	recordTableCommand    = "show test records table"
	recordObjectCommand   = "show test records object"
	recordArgumentCommand = "show record-plugin argument"
)

// recordArgumentMarker opens the answer to recordArgumentCommand. No refusal
// the engine writes contains it, so its presence is the plugin's answer.
const recordArgumentMarker = "record-plugin received: "

// recordArgumentCommand is a command whose arguments the model declares, so the
// engine judges them before it asks this plugin (route R9, routeToProcess in
// internal/component/plugin/server/command.go). The engine reads argument
// definitions from the model compiled into it, so an external plugin's command
// is judged only at a path that model declares. Every shipped plugin command
// that declares an argument is also served by a builtin RPC, which judges the
// arguments first, and a local-data command is answered in the client before
// any daemon sees it, so no shipped command can show R9 refusing. This path is
// a fixture of its own: internal/test/plugins/recordplugin/yang declares it
// with a mandatory id of 1..128 characters, only the functional test DUT links
// that module (the zetest build tag), and nothing but this process serves it.
// A plugin command MUST start with a verb, which is why the path opens with
// `show`. The plugin answers recordArgumentMarker and the arguments it was
// given, which proves an accepted value reached the process.

// recordTableCommand and recordObjectCommand answer ONE table in the two forms
// a handler can produce it, and the pair is what makes the difference
// observable.
//
// recordTableCommand declares its columns, so its head carries the names once
// and each row travels as an array of values. recordObjectCommand declares
// none, so each of its rows carries the names itself. Both answer the same
// data, and an operator receives the same document from either, which is what
// says the schema changes the wire and never the payload.
//
// recordTableColumns is that schema, in column order. The names are not in
// alphabetical order, so a consumer that sorted them would answer a different
// table.
var recordTableColumns = []string{"index", "fill"}

// recordTableRows and recordTableRowBytes size the walk the pair produces.
//
// The row count passes rpc.AnswerBufferThreshold, so each answer streams rather
// than collapsing to one document: only a streamed answer has a head that
// states an item type, and the `tab` type is what recordTableCommand exists to
// produce. The rows are narrow because what the pair measures is the SCHEMA.
// The width of a walk is what recordWalkCommand measures.
const (
	recordTableRows     = 300
	recordTableRowBytes = 48
)

// engineWalkCommand is the engine command the plugin reads as a streamed
// answer. It is the longest answer the daemon produces, so it passes
// rpc.AnswerBufferThreshold on any registry the tree can have.
const engineWalkCommand = "system command list"

// recordWalkRows and recordWalkRowBytes size the walk recordWalkCommand
// produces, and both numbers are load-bearing.
//
// The row count passes rpc.AnswerBufferThreshold, so the answer streams rather
// than collapsing to one document. The total width passes rpc.MaxMessageSize,
// so the collection has no form as a single wire message. A producer that built
// the whole answer and wrote it on one line cannot carry this walk at all.
// That is what makes test/plugin/plugin-owned-command-streams.ci discriminate.
// The two renderings of a walk are otherwise the same document by design
// (Records.MarshalJSON, pkg/plugin/records.go).
const (
	recordWalkRows     = 300
	recordWalkRowBytes = 60000
)

// recordFaultRows, recordFaultRowBytes and recordFaultIndex size the walk
// recordFaultCommand produces. It is a short walk, so the answer is one
// document. One row of it is wider than any line can carry.
//
// The wide row is rejected and the walk goes on. The answer therefore reports
// the rows it applied beside the row it refused
// (boundedRecord, pkg/plugin/rpc/answer_write.go).
const (
	recordFaultRows      = 12
	recordFaultRowBytes  = 64
	recordFaultIndex     = 6
	recordFaultWideBytes = rpc.MaxMessageSize + 1
)

// recordDocumentRows and recordDocumentRowBytes size the walk
// recordDocumentCommand produces, and both numbers are load-bearing.
//
// The row count is inside rpc.AnswerBufferThreshold, so the answer is one
// document rather than a stream. Each row carries five eighths of
// rpc.MaxMessageSize, so every row fits a line on its own and the two of them
// collapse to a document a quarter wider than any line can carry. What this
// answer rejects is therefore the DOCUMENT and never a row, which is what
// separates it from recordFaultCommand.
const (
	recordDocumentRows     = 2
	recordDocumentRowBytes = rpc.MaxMessageSize * 5 / 8
)

// engineAnswerWait bounds how long recordEngineCommand waits for the startup
// read to finish. The read starts when every plugin is ready, and an operator
// reaches this command later, so the wait is usually zero.
const engineAnswerWait = 15 * time.Second

// CmdRecordPlugin is the harness command `le mock record-plugin`, registered by
// internal/le/test/recordplugin. It answers the process exit code.
//
// CmdRecordPlugin runs the plugin. It answers recordWalkCommand and
// recordFaultCommand with a walk, and recordEngineCommand with what it read
// from the engine's own streamed answer.
func CmdRecordPlugin(_ []string) int {
	p, err := sdk.NewFromEnv(recordPluginName)
	if err != nil {
		slog.Error("record-plugin: connect back to the engine", "error", err)
		return 1
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reader := &engineAnswerReader{done: make(chan struct{})}

	p.OnExecuteCommand(func(_, command string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case recordWalkCommand:
			return rpc.StatusDone, sdk.Records{
				Key:  recordsKeyRows,
				Rows: recordRows(recordWalkRows, recordWalkRowBytes, -1),
			}, nil
		case recordFaultCommand:
			return rpc.StatusDone, sdk.Records{
				Key:  recordsKeyRows,
				Rows: recordRows(recordFaultRows, recordFaultRowBytes, recordFaultIndex),
			}, nil
		case recordDocumentCommand:
			return rpc.StatusDone, sdk.Records{
				Key:  recordsKeyRows,
				Rows: recordRows(recordDocumentRows, recordDocumentRowBytes, -1),
			}, nil
		case recordTableCommand:
			return rpc.StatusDone, sdk.Records{
				Key:    recordsKeyRows,
				Fields: recordTableColumns,
				Rows:   recordColumnRows(recordTableRows, recordTableRowBytes),
			}, nil
		case recordObjectCommand:
			return rpc.StatusDone, sdk.Records{
				Key:  recordsKeyRows,
				Rows: recordRows(recordTableRows, recordTableRowBytes, -1),
			}, nil
		case recordEngineCommand:
			return reader.answer()
		case recordArgumentCommand:
			// An object, because a bare Go string marshals to a JSON scalar,
			// which plugin.RawJSON refuses as finished text.
			return rpc.StatusDone, map[string]string{"received": recordArgumentMarker + strings.Join(args, " ")}, nil
		}
		return rpc.StatusError, nil, fmt.Errorf("record-plugin: unknown command %q", command)
	})

	// The engine answers dispatch-command only after every plugin is ready, and
	// this handler answers an engine RPC, so it must return promptly. The read
	// therefore runs in its own goroutine: one goroutine for the life of one
	// plugin, ended by the walk it was started for.
	p.OnAllPluginsReady(func() error {
		go reader.read(ctx, p)
		return nil
	})

	registration := sdk.Registration{
		Sends: []sdk.MessageSendDecl{
			{Message: "cli:" + engineWalkCommand},
		},
		Commands: []sdk.CommandDecl{
			{Name: recordWalkCommand},
			{Name: recordFaultCommand},
			{Name: recordDocumentCommand},
			{Name: recordEngineCommand},
			{Name: recordTableCommand},
			{Name: recordObjectCommand},
			{Name: recordArgumentCommand},
		},
	}
	// Each command is the path of a ze:command node. recordArgumentCommand is
	// one of ze's own in the functional test build (ze-record-plugin-cmd, under
	// the zetest tag), and the join refuses a module that declares a command ze
	// holds, so the module the plugin brings carries the other commands.
	owned := slices.DeleteFunc(slices.Clone(registration.Commands), func(decl sdk.CommandDecl) bool {
		return decl.Name == recordArgumentCommand
	})
	module := externalyang.FixtureCommands(recordPluginName, owned, map[string]externalyang.FixtureNode{
		recordWalkCommand:     {Summary: "Walk that streams its rows"},
		recordFaultCommand:    {Summary: "Walk with one row no line can carry"},
		recordDocumentCommand: {Summary: "Walk whose collapsed document no line can carry"},
		recordEngineCommand:   {Summary: "What the plugin read from a streamed engine answer"},
		recordTableCommand:    {Summary: "Walk whose head declares its columns"},
		recordObjectCommand:   {Summary: "The same walk with no column schema"},
	})
	registration.Schemas = []sdk.SchemaDecl{{Module: module.Name, Namespace: module.Namespace, YANGText: module.Text}}
	if runErr := p.Run(ctx, &registration); runErr != nil {
		slog.Error("record-plugin: plugin loop ended", "error", runErr)
		return 1
	}
	return 0
}

// recordRow is one row of a walk: its position, and a filler that gives the row
// the width the walk was sized for.
//
// The filler is one string the whole walk shares, so a wide walk costs one
// allocation rather than one for each row.
type recordRow struct {
	index int
	fill  string
}

// AppendTo appends the row's JSON to buf. The filler is ASCII letters only, so
// nothing in it needs a JSON escape and the row can be written without a
// marshaler.
func (r recordRow) AppendTo(buf []byte) []byte {
	buf = append(buf, `{"index":`...)
	buf = strconv.AppendInt(buf, int64(r.index), 10)
	buf = append(buf, `,"fill":"`...)
	buf = append(buf, r.fill...)
	return append(buf, `"}`...)
}

// recordRows returns a walk of rows rows, each carrying fill bytes of filler.
// The row at wide, when it is a real index, carries recordFaultWideBytes
// instead, which is more than one wire message can hold.
//
// The two filler strings are built once for the walk and shared by every row,
// which is what the appender form of plugin.Row makes possible.
func recordRows(rows, fill, wide int) iter.Seq[plugin.Record] {
	return func(yield func(plugin.Record) bool) {
		narrow := strings.Repeat("x", fill)
		var wideFill string
		if wide >= 0 && wide < rows {
			wideFill = strings.Repeat("x", recordFaultWideBytes)
		}
		for index := range rows {
			row := recordRow{index: index, fill: narrow}
			if index == wide {
				row.fill = wideFill
			}
			if !yield(plugin.Record{Item: row}) {
				return
			}
		}
	}
}

// recordColumnRow is one row of recordTableCommand's walk: the two values
// recordRow carries, written as the positional array a declared schema asks
// for. The names live on the head (recordTableColumns), so this row carries
// values alone and states them in column order.
type recordColumnRow struct {
	index int
	fill  string
}

// AppendTo appends the row's JSON to buf. The filler is ASCII letters only, so
// nothing in it needs a JSON escape and the row can be written without a
// marshaler, exactly as recordRow writes the same two values.
func (r recordColumnRow) AppendTo(buf []byte) []byte {
	buf = append(buf, '[')
	buf = strconv.AppendInt(buf, int64(r.index), 10)
	buf = append(buf, `,"`...)
	buf = append(buf, r.fill...)
	return append(buf, `"]`...)
}

// recordColumnRows returns a walk of rows positional rows, each carrying fill
// bytes of filler, to be read against recordTableColumns.
//
// The filler is built once for the walk and shared by every row, which is what
// the appender form of plugin.Row makes possible.
func recordColumnRows(rows, fill int) iter.Seq[plugin.Record] {
	return func(yield func(plugin.Record) bool) {
		filler := strings.Repeat("x", fill)
		for index := range rows {
			row := recordColumnRow{index: index, fill: filler}
			if !yield(plugin.Record{Item: row}) {
				return
			}
		}
	}
}

// engineAnswerReading is what one streamed engine answer turned out to be, in
// the shape recordEngineCommand answers with.
//
// Type is the head's item type, and it is the fact that says the answer streamed:
// rpc.AnswerTypeMap for a walk that passed the threshold, rpc.AnswerTypeDocument
// for one that did not. Rows is what this plugin counted, and Verdict is what
// the terminator derived, so the two together say the whole answer arrived.
type engineAnswerReading struct {
	Type    string `json:"type"`
	Key     string `json:"key"`
	Rows    int    `json:"rows"`
	Verdict string `json:"verdict"`
	First   string `json:"first"`
	Last    string `json:"last"`
}

// engineAnswerReader holds the one reading of the engine's answer and the
// channel that says it is finished.
//
// read is the only writer of reading and err, and it closes done when it has
// written them. A reader MUST wait on done before it reads either field, which
// answer does. Not safe for concurrent use in any other pattern.
type engineAnswerReader struct {
	done    chan struct{}
	reading engineAnswerReading
	err     error
}

// read walks one streamed engine answer and keeps what it saw. It holds no row.
// The count, the first name and the last name are all it carries out of a walk
// of any length. That is the property a streamed read exists for.
func (r *engineAnswerReader) read(ctx context.Context, p *sdk.Plugin) {
	defer close(r.done)

	answer, err := p.DispatchCommandAnswer(ctx, engineWalkCommand)
	if err != nil {
		r.err = fmt.Errorf("dispatch %q: %w", engineWalkCommand, err)
		return
	}

	reading := engineAnswerReading{Type: answer.Type, Key: answer.Key}
	for record := range answer.Records {
		var row struct {
			Value string `json:"value"`
		}
		if unmarshalErr := json.Unmarshal(record.Item, &row); unmarshalErr != nil {
			r.err = fmt.Errorf("record %d of %q: %w", reading.Rows, engineWalkCommand, unmarshalErr)
			return
		}
		if reading.Rows == 0 {
			reading.First = row.Value
		}
		reading.Last = row.Value
		reading.Rows++
	}

	// Read after the range, never before: the range is what fills them.
	if walkErr := answer.Err(); walkErr != nil {
		r.err = fmt.Errorf("walk %q: %w", engineWalkCommand, walkErr)
		return
	}
	reading.Verdict = answer.Verdict()
	r.reading = reading
	slog.Info("record-plugin: read the engine answer",
		"type", reading.Type, "rows", reading.Rows, "verdict", reading.Verdict)
}

// answer reports the reading as the command's payload. It waits for the read
// that started at plugin readiness. When that wait runs out it names the wait,
// rather than answering an empty reading.
func (r *engineAnswerReader) answer() (string, any, error) {
	select {
	case <-r.done:
	case <-time.After(engineAnswerWait):
		return rpc.StatusError, nil, errors.New("record-plugin: the engine answer has not been read yet")
	}
	if r.err != nil {
		return rpc.StatusError, nil, r.err
	}
	return rpc.StatusDone, map[string]any{"engine-answer": r.reading}, nil
}
