// Design: docs/architecture/api/ipc_protocol.md -- the answer grammar
// Overview: ssh.go -- execMiddleware, the exec channel this frames an answer on
//
// answer.go carries the SSH exec channel's half of the answer protocol. The
// rendering itself belongs to command.RenderRecords.
//
// The channel has two streams and the answer uses both, because the daemon
// renders. It has to: the format an operator sees comes from `ze.cli.format`,
// which lives in the daemon's configuration, and four of the six renderings run
// to several lines. Rendered text can therefore not travel inside a record,
// which is one line by construction (AppendAnswerItem, pkg/plugin/rpc).
//
//	stdout  the rendering, written as the records arrive. For `ssh <host>
//	        <command>` this is the whole answer and it is what it always was.
//	stderr  plain warning or error lines for every session, plus the head,
//	        terminator or not-understood frame when the client opted in by
//	        setting ZE_ANSWER_FRAME=1 (sshclient.EnvAnswerFrame).
//
// Truncation is then a missing terminator for a framed client, which is what
// AC-9 asks for: a connection that dies part way leaves the records that
// arrived and no line saying how many there should have been. Plain SSH
// clients leave the env key unset and receive zero frame lines on stderr.

package ssh

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"

	"charm.land/ssh"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// answerFrame writes the frame of one exec-channel answer.
//
// One answer owns the channel, so every line is written with rpc.AnswerNoID and
// carries no #<id>. Everything after the verb is the grammar the plugin
// connection uses, so a reader parses one tail whichever channel it came from.
//
// line is the pooled buffer every line of this frame is written through, taken
// from the pool the plugin connection's answers take theirs from. One answer
// holds one buffer on both channels, which is what AC-2 of
// spec-record-answers-3-zero-alloc asks of the two.
type answerFrame struct {
	w    io.Writer
	line *[]byte
}

// newAnswerFrame returns the frame for a session that opted into answer
// framing (sshclient.EnvAnswerFrame=1). Plain SSH sessions pass a nil frame
// and receive no frame lines on stderr.
//
// w is the session's stderr, which is the stream the frame travels on. The
// caller MUST call release when the answer ends, on every path out of the
// session, or the pool loses one buffer for each answer.
func newAnswerFrame(w io.Writer) *answerFrame {
	return &answerFrame{w: w, line: rpc.AnswerLineBuffer()}
}

// release returns the frame's line buffer to the pool. It MUST be called once
// the answer has ended, and no line may be written through the frame after it.
func (f *answerFrame) release() {
	rpc.ReleaseAnswerLineBuffer(f.line)
}

// head writes the line that opens the answer: which shape the rendering on
// stdout was produced from, and the envelope and columns that shape is read
// against.
//
// It is written after the body rather than before it, because the type is read
// from the walk and the walk is what produces the body. The two streams are
// read independently, so a client cannot order stderr against stdout anyway;
// what it needs from the head is the shape, and that is true whenever it
// arrives.
//
// It states no outcome. The terminator carries the whole outcome, so nothing
// here can disagree with it.
func (f *answerFrame) head(answerType, key string, fields []string) error {
	encoded, err := marshalAnswerFields(fields)
	if err != nil {
		return err
	}
	return f.write(rpc.AppendAnswerHead((*f.line)[:0], rpc.AnswerNoID, answerType, key, encoded))
}

// terminator writes the line that ends the answer. Its absence is what states
// truncation, so nothing else may be written after it. warning spells it
// rpc.AnswerKindWarning, for a command that completed and states a warning.
func (f *answerFrame) terminator(count, faults uint64, warning bool, message string) error {
	if warning {
		return f.write(rpc.AppendAnswerWarning((*f.line)[:0], rpc.AnswerNoID, count, faults, message))
	}
	return f.write(rpc.AppendAnswerTerminator((*f.line)[:0], rpc.AnswerNoID, count, faults, message))
}

// notUnderstood writes the whole answer to a command text that names no
// command: the verb says the conversation was valid and the command was not, so
// a client can offer completion here rather than reporting an operational
// failure the daemon never attempted.
func (f *answerFrame) notUnderstood(message string) error {
	return f.write(rpc.AppendAnswerNotUnderstood((*f.line)[:0], rpc.AnswerNoID, "", message))
}

// write frames one line with the newline that ends it and writes it in one
// call, so a reader never takes delivery of half a line. The framed slice is
// kept for the next line of this answer, and it is the slice release gives
// back, so a line that grew the buffer keeps the growth for the pool.
func (f *answerFrame) write(line []byte) error {
	line = append(line, '\n')
	*f.line = line
	_, err := f.w.Write(line)
	return err
}

// writeExecAnswer writes one exec-channel answer: the rendering on stdout, and
// the frame on stderr.
//
// input is the operator's whole text, pipe chain included, because the chain
// decides the rendering. formatOutput renders a payload the handler built
// before the answer opened; a payload that is a row generator is rendered by
// command.RenderRecords instead, which pulls the rows as it writes them.
func writeExecAnswer(sess ssh.Session, frame *answerFrame, input string, formatOutput func(string) string, opts command.RenderOptions, result *plugin.RenderedResponse) (rpc.AnswerTail, error) {
	if result == nil {
		return writeExecDocument(sess, frame, input, formatOutput, opts, "", nil)
	}
	if records, generated := plugin.RecordRows(result.Response); generated {
		return writeExecRecordsWithOptions(sess, frame, input, records, opts, result.Response)
	}
	return writeExecDocument(sess, frame, input, formatOutput, opts, result.Output, result.Response)
}

// writeExecWarnings writes the warnings a response states on the session's
// stderr, before the frame opens, in the bytes the local route prints them:
// one line each. `ssh <host> <command>` then reads as `ze <command>` does, and
// the client keeps them as the daemon talking to a person
// (sshclient.readAnswerFrame), which a warning terminator says is no failure.
func writeExecWarnings(sess ssh.Session, warnings []string) error {
	text := strings.Join(warnings, "\n")
	if text == "" {
		return nil
	}
	var tb textbuf.Buffer
	_, err := io.WriteString(sess.Stderr(), tb.Str(text).Byte('\n').String())
	return err
}

// writeExecRecords renders a row generator to the session and frames what it
// turned out to be.
//
// The head names the envelope only for a streamed answer. A bounded answer is
// one document and the document carries the envelope already, so stating it
// twice would give a reader two facts that can disagree. The columns are named
// on the same condition and for the same reason: they are how a positional row
// is read, and a document has no positional rows in it.
//
// The rows reach the rendering as bytes of their own (rpc.HeldRecords). The
// record-operator contract permits retention after a yield returns.
// RenderRecords decides whether the threshold permits streaming and returns the
// schema left by every selection and enrichment. The frame must use that schema
// instead of the producer's original fields or it labels values incorrectly.
func writeExecRecords(sess ssh.Session, frame *answerFrame, input string, records plugin.Records, response *plugin.Response) (rpc.AnswerTail, error) {
	return writeExecRecordsWithOptions(sess, frame, input, records, command.RenderOptions{}, response)
}

func writeExecRecordsWithOptions(sess ssh.Session, frame *answerFrame, input string, records plugin.Records, opts command.RenderOptions, response *plugin.Response) (rpc.AnswerTail, error) {
	// An exec channel holds no per-session `set cli format` override, so the
	// session format is empty and the configured default applies.
	walk := &execRecordWalk{Session: sess}
	opts.Scalars = walk.scalars(records.Scalars, response)
	answer, err := command.RenderRecordsWithOptions(walk, input, "", records.Key, records.Fields, rpc.HeldRecords(walk.rows(records.Rows)), opts)
	if err != nil {
		return rpc.AnswerTail{}, err
	}
	if walk.err != nil {
		return rpc.AnswerTail{}, walk.err
	}
	if err := sess.Context().Err(); err != nil {
		return rpc.AnswerTail{}, err
	}
	// The original walk has ended even if selection stopped the pipe view.
	// Keep its late outcome and the faults in the unselected suffix beside
	// the renderer's actual selected rows and any pipe-generated faults.
	completion := execAnswerCompletion(response)
	completion.Count, completion.Faults = answer.Count, answer.Faults+walk.faults
	if err := writeExecCompletionText(sess, completion); err != nil {
		return rpc.AnswerTail{}, err
	}

	if frame == nil {
		return completion, nil
	}
	key := records.Key
	fields := answer.Fields
	if answer.Type == rpc.AnswerTypeDocument {
		key = ""
		fields = nil
	}
	if headErr := frame.head(answer.Type, key, fields); headErr != nil {
		return rpc.AnswerTail{}, headErr
	}
	return completion, frame.terminator(completion.Count, completion.Faults, completion.Warning && completion.Message == "", completion.Message)
}

// execRecordWalk keeps a finite command's source alive after its pipe view
// stops selecting rows, so the original producer can publish its completion.
// It holds no row or buffer. The existing command deadline and SSH session
// cancellation bound the drain; a failed writer stops it immediately.
// One exec handler owns this value; it is not safe for concurrent use.
type execRecordWalk struct {
	ssh.Session
	faults uint64
	err    error
}

func (walk *execRecordWalk) Write(data []byte) (int, error) {
	if err := walk.Context().Err(); err != nil {
		walk.err = err
		return 0, err
	}
	n, err := walk.Session.Write(data)
	if err != nil {
		walk.err = err
		return n, err
	}
	if n != len(data) {
		walk.err = io.ErrShortWrite
		return n, walk.err
	}
	return n, nil
}

// rows MUST be ranged once. Suppression happens before HeldRecords so rows
// outside the selection require no retained copy or rendered representation.
func (walk *execRecordWalk) rows(rows iter.Seq[rpc.RowRecord]) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		if err := walk.Context().Err(); err != nil {
			walk.err = err
			return
		}
		if rows == nil {
			return
		}
		selected := true
		for row := range rows {
			if err := walk.Context().Err(); err != nil {
				walk.err = err
				return
			}
			if !selected {
				if row.Fault != nil {
					walk.faults++
				}
				continue
			}
			selected = yield(row)
			if walk.err != nil {
				return
			}
		}
	}
}

// scalars answers the envelope scalars the rendering carries, and nil for an
// answer that carries none. The renderer reads them once the source walk has
// ended, which rows drains whatever the pipe view selected, so a counter
// covers every row under `| first 10` too. A walk this session broke off, and
// one whose producer states a failure, carry none: a counter of the rows that
// did arrive would read as the whole answer's. The frame repeats none of them,
// because the rendering is what carries the answer.
func (walk *execRecordWalk) scalars(stated func() []rpc.EnvelopeScalar, response *plugin.Response) func() []rpc.EnvelopeScalar {
	if stated == nil {
		return nil
	}
	return func() []rpc.EnvelopeScalar {
		if walk.err != nil {
			return nil
		}
		if execAnswerCompletion(response).Message != "" {
			return nil
		}
		return stated()
	}
}

// writeExecDocument renders a payload the handler built whole and frames it as
// the one document it is.
//
// An empty output is a command that reported nothing, and it writes no body:
// nothing is not the same answer as an empty collection, and the terminator
// says which by counting zero records. The client is what turns that into the OK an
// operator reads, because only the client knows whether the chain named a
// format.
func writeExecDocument(sess ssh.Session, frame *answerFrame, input string, formatOutput func(string) string, opts command.RenderOptions, output string, response *plugin.Response) (rpc.AnswerTail, error) {
	completion := execAnswerCompletion(response)
	var rendered string
	if metadata, completed := response.RecordAnswerMetadata(); completed {
		var answer command.RecordAnswer
		var err error
		rendered, answer, err = command.RenderCountedDocumentWithOptions(input, "", output, metadata.Count, metadata.Faults, opts)
		if err != nil {
			return writeExecDocumentRefusal(sess, frame, completion, err)
		}
		completion.Count, completion.Faults = answer.Count, answer.Faults
	} else {
		rendered = formatOutput(output)
		if output != "" {
			completion.Count = 1
		}
	}
	if err := writeExecCompletionText(sess, completion); err != nil {
		return rpc.AnswerTail{}, err
	}
	if frame != nil {
		if err := frame.head(rpc.AnswerTypeDocument, "", nil); err != nil {
			return rpc.AnswerTail{}, err
		}
	}
	// The formatter can end its rendering with a newline; Fprintln adds the
	// only one the caller needs.
	if body := strings.TrimRight(rendered, "\n"); body != "" {
		if _, err := fmt.Fprintln(sess, body); err != nil {
			return rpc.AnswerTail{}, err
		}
	}
	if frame == nil {
		return completion, nil
	}
	return completion, frame.terminator(completion.Count, completion.Faults, completion.Warning && completion.Message == "", completion.Message)
}

// A counted document is rendered before any bytes are written. Its pipe
// refusal therefore earns a complete failed frame when the client opted in,
// while a later I/O failure still returns without a fabricated terminator.
// Source warnings remain plain stderr text, and the failure message stays
// authoritative on the frame.
func writeExecDocumentRefusal(sess ssh.Session, frame *answerFrame, original rpc.AnswerTail, cause error) (rpc.AnswerTail, error) {
	if original.Message != "" {
		cause = errors.Join(errors.New(original.Message), cause)
	}
	if err := writeExecWarnings(sess, original.Warnings); err != nil {
		return rpc.AnswerTail{}, err
	}
	if err := writeExecErrorLine(sess, cause); err != nil {
		return rpc.AnswerTail{}, err
	}
	completion := rpc.AnswerTail{Kind: rpc.AnswerKindTerminator, Message: cause.Error()}
	if frame == nil {
		return completion, nil
	}
	if err := frame.head(rpc.AnswerTypeDocument, "", nil); err != nil {
		return rpc.AnswerTail{}, err
	}
	return completion, frame.terminator(0, 0, false, completion.Message)
}

// execAnswerCompletion reads the producer's owned outcome after its walk.
// Ordinary built answers keep their existing status-derived completion.
func execAnswerCompletion(response *plugin.Response) rpc.AnswerTail {
	if metadata, completed := response.RecordAnswerMetadata(); completed {
		return metadata.Tail()
	}
	tail := rpc.AnswerTail{Kind: rpc.AnswerKindTerminator}
	if response == nil {
		return tail
	}
	tail.Message = response.Error
	tail.Warning = response.Status == plugin.StatusWarning
	tail.Warnings = response.Warnings
	if response.Status == plugin.StatusError {
		if tail.Message == "" {
			tail.Message = rpc.AnswerFailureUnstated
		}
	}
	return tail
}

// Completion text precedes the frame even when the producer learned it after
// streaming its rows. Nothing can follow the terminator on the error stream.
func writeExecCompletionText(sess ssh.Session, completion rpc.AnswerTail) error {
	if err := writeExecWarnings(sess, completion.Warnings); err != nil {
		return err
	}
	if completion.Message != "" {
		return writeExecErrorLine(sess, errors.New(completion.Message))
	}
	return nil
}

// writeExecFailure reports a command that did not produce an answer.
//
// The frame reads the two failures apart by KIND: a command text that names no
// command earns a nay line, which says the conversation was valid and re-sending
// is pointless, and a command that ran and failed earns a head and a terminator
// carrying the operational text (namesNoCommand).
//
// warnings are the lines the command stated beside its error
// (execFailureWarnings). They are written first, then the operator's error
// line, then the frame. Both audiences read one stream, and the terminator ends
// the answer, so nothing may come after it. The error is the last plain line
// because a framed client takes the text before it as the warnings when that
// line opens with "error: " (answerText,
// internal/component/cli/sshclient/answer.go). That client reads the plain lines
// as the daemon talking to a person rather than to it, and the message it
// reports comes from the frame, so the two cannot disagree.
//
// The frame writes are best-effort: the session is ending with exit code 1
// whatever they do, and a client whose terminator never arrives reads the
// answer as truncated, which is the right verdict for one that never finished.
//
// documents is the count writeExecRefusedAnswer wrote on stdout before this
// call: a command that refused and still answered a document (`show config
// validation` on a config it rejects) states one record under its message, so
// a client reads that the document it received is real.
func writeExecFailure(sess ssh.Session, frame *answerFrame, documents uint64, warnings []string, err error) {
	writeExecWarnings(sess, warnings) //nolint:errcheck // best-effort while the session is ending
	writeExecError(sess, err)
	if frame == nil {
		return
	}
	if namesNoCommand(err) {
		frame.notUnderstood(err.Error()) //nolint:errcheck // the session is ending; a lost line reads as truncated
		return
	}
	frame.head(rpc.AnswerTypeDocument, "", nil)        //nolint:errcheck // as above
	frame.terminator(documents, 0, false, err.Error()) //nolint:errcheck // as above
}

// namesNoCommand reports whether err says that the command text names no
// command this daemon holds, which is what a nay line states. The refusal of a
// command whose configured plugin is down wraps ErrUnknownCommand as well, but
// the daemon knows that command and can have done part of it: `clear bgp rib
// out` asks the reactor as well as bgp-rib. That command failed.
func namesNoCommand(err error) bool {
	if errors.Is(err, plugindispatch.ErrConfiguredPluginNotRunning) {
		return false
	}
	return errors.Is(err, plugindispatch.ErrUnknownCommand)
}

// execFailureWarnings answers the warnings a failed command stated beside err,
// such as the count of entries `request data repair` left out of a salvage
// whose history it could not repair. A caller the daemon denied the command
// gets none, as in the web terminal: a warning can describe what that caller
// may not read.
func execFailureWarnings(result *plugin.RenderedResponse, err error) []string {
	if result == nil {
		return nil
	}
	if errors.Is(err, plugindispatch.ErrUnauthorized) {
		return nil
	}
	return execAnswerCompletion(result.Response).Warnings
}

// writeExecRefusedAnswer writes on stdout the document a command answered
// beside its refusal, and answers how many documents it wrote: one or none.
//
// A local-data command states its verdict in the exit code and its evidence in
// the payload, and the two are independent (command.LocalDataHandler): `show
// config validation` answers the diagnostics of a config it rejects and
// fails. The daemon route keeps that payload beside the refusal
// (pluginserver.localAnswerResponse), and this is where the exec channel
// writes it, on stdout as the local route does, before the refusal line on
// stderr. Without it the refusal says the diagnostics in the answer explain
// it, and the channel sent no answer.
//
// Two failures carry such a payload (plugin.Response.AnswersBesideError): a
// refusal a command wrote whole, and one whose command said it keeps its
// answer, such as `request data repair` when the history of the salvage stays
// broken. Every other failure writes nothing here: its data, if any, is not an
// answer the command chose to give beside an error.
func writeExecRefusedAnswer(sess ssh.Session, formatOutput func(string) string, result *plugin.RenderedResponse, err error) uint64 {
	if result == nil {
		return 0
	}
	if !result.Response.AnswersBesideError(err) {
		return 0
	}
	if result.Response.Data == nil {
		return 0
	}
	if _, generated := plugin.RecordRows(result.Response); generated {
		// A refused command wrote no rows, and a generator is walked once.
		return 0
	}
	encoded, encodeErr := json.Marshal(result.Response.Data)
	if encodeErr != nil {
		return 0
	}
	rendered := strings.TrimRight(formatOutput(string(encoded)), "\n")
	if rendered == "" {
		return 0
	}
	if _, writeErr := fmt.Fprintln(sess, rendered); writeErr != nil {
		return 0
	}
	return 1
}

// writeExecError writes the plain-text failure an operator reads, in the shape
// `ssh <host> <command>` has always answered with. sshclient.trimErrorPrefix is
// its reader. A refusal a command wrote whole (plugin.RefusalLine) is written
// as it stands, the bytes `ze <command>` prints on stderr; every other error
// is "error: " and its text.
func writeExecError(sess ssh.Session, err error) {
	writeExecErrorLine(sess, err) //nolint:errcheck // best-effort while the session is ending
}

// writeExecErrorLine is the checked write for a refusal whose complete frame
// is still to be sent. A failed write must stop that frame rather than claim it.
func writeExecErrorLine(sess ssh.Session, err error) error {
	var tb textbuf.Buffer
	if line, refused := plugin.RefusalLine(err); refused {
		tb.Str(line)
	} else {
		tb.Str("error: ").Err(err)
	}
	_, writeErr := io.WriteString(sess.Stderr(), tb.Byte('\n').String())
	return writeErr
}

// marshalAnswerFields encodes the column names a streamed answer's head
// carries, and encodes nothing when the answer declares none. It runs before
// any line is written, so a schema that cannot be encoded is named instead of
// half a frame reaching the client.
func marshalAnswerFields(fields []string) (json.RawMessage, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("marshal answer fields: %w", err)
	}
	return encoded, nil
}
