// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_script.go -- the registration of this program
// Related: exabgp_script_steps.go -- the grammar of a steps file

package fixture

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// exabgpLineMax bounds one line of standard input, in octets.
	exabgpLineMax = 4 << 20
	// exabgpAnswerLinesMax bounds the lines read before one terminator, and
	// the events kept for a later `until`.
	exabgpAnswerLinesMax = 4096
)

// exabgpScript is one running steps file: what it writes to, the lines the
// wrapper sends it, and the events no step has consumed.
//
// readLines is its one worker. runExaBGPScript starts it, and it ends at the
// end of the input or of the script's context.
type exabgpScript struct {
	out io.Writer
	// lines carries one line at a time and is closed at the end of the input.
	// It holds no backlog, so a step that does not read leaves the lines in
	// the pipe, as a script that is not reading does.
	lines chan string
	// readErr is why lines closed, nil for the end of the input. It MUST be
	// read only after lines is closed.
	readErr error
	// kept holds the JSON events an `answer` step read before its terminator,
	// without those a later `until` took.
	kept []string
	// later replaces the steps that remain, when `once` found its marker.
	later  []exabgpStep
	status int
	// filesDue is when every `wait-file` step gives up, whichever one runs then.
	filesDue time.Time
}

// exabgpScriptDriver implements `le test fixture exabgp/script <steps-file>`.
// A nonzero `exit` step ends the process itself: returning an error would print
// ZE-OBSERVER-FAIL and replace the status with 1.
func exabgpScriptDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: exabgp/script <steps-file>")
	}
	steps, err := loadExaBGPSteps(args[0])
	if err != nil {
		return err
	}
	status, err := runExaBGPScript(ctx, steps, os.Stdin, os.Stdout)
	if err != nil {
		return fmt.Errorf("%s: %w", args[0], err)
	}
	if status == 0 {
		return nil
	}
	os.Exit(status)
	return nil
}

// runExaBGPScript performs steps in order and answers the status to exit with.
// A file whose last step does not end the script reads on until the end of the
// input, as a script that keeps its routes announced does.
func runExaBGPScript(ctx context.Context, steps []exabgpStep, input io.Reader, output io.Writer) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	script := &exabgpScript{
		out:      output,
		lines:    make(chan string),
		filesDue: time.Now().Add(WaitBudget(exabgpWaitPercent, busPollAttempts*busPollDelay)),
	}
	go script.readLines(ctx, input)

	for len(steps) > 0 {
		step := steps[0]
		steps = steps[1:]
		if err := step.run(ctx, script); err != nil {
			return 0, fmt.Errorf("line %d %q: %w", step.number, step.text, err)
		}
		if step.last {
			return script.status, nil
		}
		if script.later != nil {
			steps, script.later = script.later, nil
		}
	}
	return 0, script.drain(ctx)
}

// readLines hands each line of input to the steps until the input or ctx ends.
func (s *exabgpScript) readLines(ctx context.Context, input io.Reader) {
	defer close(s.lines)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), exabgpLineMax)
	for scanner.Scan() {
		select {
		case s.lines <- scanner.Text():
		case <-ctx.Done():
			s.readErr = ctx.Err()
			return
		}
	}
	s.readErr = scanner.Err()
}

// nextLine answers the next line, io.EOF once the wrapper closed the input, or
// why there is none.
func (s *exabgpScript) nextLine(ctx context.Context) (string, error) {
	select {
	case line, open := <-s.lines:
		if open {
			return line, nil
		}
		if s.readErr != nil {
			return "", fmt.Errorf("read standard input: %w", s.readErr)
		}
		return "", io.EOF
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// awaitFile waits for a file that another step of the .ci writes. Several steps
// may run before that one, so the waits take most of the test's budget. They
// share one deadline: a share for each would let a late wait outlive the test,
// and the runner's kill would hide the name of the missing file. A wait that
// starts after the deadline still looks once. The attempts alone are no
// deadline, because on a loaded host each one takes longer than its delay.
func (s *exabgpScript) awaitFile(ctx context.Context, path string) error {
	waiting, cancel := context.WithDeadline(ctx, s.filesDue)
	defer cancel()
	return awaitFiles(waiting, []string{path}, WaitAttempts(exabgpWaitPercent, busPollDelay, busPollAttempts))
}

// inputEnded reports whether err is an ordinary end of a script that reads
// until it is stopped: the wrapper closed its input, or a signal ended it.
func inputEnded(err error) bool {
	if errors.Is(err, io.EOF) {
		return true
	}
	return errors.Is(err, context.Canceled)
}

// send writes one command in one write: the wrapper takes one write as one batch.
func (s *exabgpScript) send(line string) error {
	_, err := io.WriteString(s.out, line+"\n")
	return err
}

func exabgpTerminator(word string) bool {
	return word == statusDone || word == statusError
}

// answer reads until a terminator and judges the whole answer. It keeps the JSON
// events that arrived before the terminator for a later `until`.
func (s *exabgpScript) answer(ctx context.Context, want exabgpAnswer) error {
	var read []string
	for {
		line, err := s.nextLine(ctx)
		if err != nil {
			return fmt.Errorf("no answer, read %q: %w", read, err)
		}
		read = append(read, line)
		word := strings.TrimSpace(line)
		if exabgpTerminator(word) {
			break
		}
		if strings.HasPrefix(word, "{") {
			s.kept = append(s.kept, line)
		}
		if max(len(read), len(s.kept)) >= exabgpAnswerLinesMax {
			return fmt.Errorf("no answer in %d lines", exabgpAnswerLinesMax)
		}
	}
	if err := judgeExaBGPAnswer(read, want); err != nil {
		return err
	}
	if want.into == "" {
		return nil
	}
	return writeExaBGPLines(want.into, read)
}

// judgeExaBGPAnswer judges the lines of one answer, its terminator last.
func judgeExaBGPAnswer(read []string, want exabgpAnswer) error {
	if got := strings.TrimSpace(read[len(read)-1]); got != want.want {
		return fmt.Errorf("answered %s, want %s; the answer is %q", got, want.want, read)
	}
	if want.alone && len(read) != 1 {
		return fmt.Errorf("want %s alone; the answer is %q", want.want, read)
	}
	return nil
}

func (s *exabgpScript) storeLines(ctx context.Context, count int, file string) error {
	read := make([]string, 0, count)
	for range count {
		line, err := s.nextLine(ctx)
		if err != nil {
			return fmt.Errorf("read %d of %d lines, %q: %w", len(read), count, read, err)
		}
		read = append(read, line)
	}
	return writeExaBGPLines(file, read)
}

// until stores the first line accept takes: a kept event first, in the order
// they arrived, then what arrives next. It consumes the kept event it takes, so a
// later step never passes on the same one.
func (s *exabgpScript) until(ctx context.Context, accept func(line string) (bool, error), file string) error {
	for index, event := range s.kept {
		accepted, err := accept(event)
		if err != nil {
			return err
		}
		if accepted {
			s.kept = slices.Delete(s.kept, index, index+1)
			return writeExaBGPLines(file, []string{event})
		}
	}
	passed := 0
	for {
		line, err := s.nextLine(ctx)
		if err != nil {
			return fmt.Errorf("it never arrived, %d kept events and %d later lines read: %w", len(s.kept), passed, err)
		}
		accepted, err := accept(line)
		if err != nil {
			return err
		}
		if accepted {
			return writeExaBGPLines(file, []string{line})
		}
		passed++
	}
}

// exabgpEvent is the part of an ExaBGP JSON event a step reads.
type exabgpEvent struct {
	Type     string `json:"type"`
	Neighbor struct {
		Address struct {
			Peer string `json:"peer"`
		} `json:"address"`
	} `json:"neighbor"`
}

// exabgpUpdateFrom reports whether line is an UPDATE event that holds text. Such
// an event from any other peer is an error: the route reached the script by a
// way the test does not expect.
func exabgpUpdateFrom(line, text string, peer netip.Addr) (bool, error) {
	if !strings.HasPrefix(strings.TrimSpace(line), "{") {
		return false, nil
	}
	var event exabgpEvent
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return false, fmt.Errorf("decode the event %q: %w", line, err)
	}
	if event.Type != eventUpdate {
		return false, nil
	}
	if !strings.Contains(line, text) {
		return false, nil
	}
	sender, err := netip.ParseAddr(event.Neighbor.Address.Peer)
	if err != nil {
		return false, fmt.Errorf("the peer of the event %q: %w", line, err)
	}
	if sender != peer {
		return false, fmt.Errorf("the update with %s is from %s, want %s: %q", text, sender, peer, line)
	}
	return true, nil
}

// once writes marker and goes on when the file is absent, and replaces the steps
// that remain when an earlier start of the script wrote it.
func (s *exabgpScript) once(marker string, later []exabgpStep) error {
	_, err := os.Stat(marker)
	if err == nil {
		s.later = later
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("look for the marker: %w", err)
	}
	return busWriteAtomicFile(marker, "go\n")
}

// drain reads and drops every line until the script is stopped.
func (s *exabgpScript) drain(ctx context.Context) error {
	for {
		if _, err := s.nextLine(ctx); err != nil {
			if inputEnded(err) {
				return nil
			}
			return err
		}
	}
}

// record appends each line to a file as it arrives, until the script is stopped.
func (s *exabgpScript) record(ctx context.Context, want exabgpRecord) error {
	file, err := os.OpenFile(want.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open the record: %w", err)
	}
	return errors.Join(s.recordLines(ctx, file, want), file.Close())
}

func (s *exabgpScript) recordLines(ctx context.Context, file io.Writer, want exabgpRecord) error {
	pending := want.marks
	for {
		line, err := s.nextLine(ctx)
		if err != nil {
			if inputEnded(err) {
				return nil
			}
			return err
		}
		if _, err := io.WriteString(file, line+"\n"); err != nil {
			return fmt.Errorf("write the record: %w", err)
		}
		if len(pending) == 0 {
			continue
		}
		if !strings.Contains(line, pending[0]) {
			continue
		}
		pending = pending[1:]
		if len(pending) > 0 {
			continue
		}
		if err := busWriteAtomicFile(want.touch, "go\n"); err != nil {
			return err
		}
	}
}

// writeExaBGPLines publishes the lines of one step as one whole file.
func writeExaBGPLines(file string, lines []string) error {
	return busWriteAtomicFile(file, strings.Join(lines, "\n")+"\n")
}

// appendParentPID adds the pid of the process that started the script, which is
// the wrapper, so two starts of it leave two lines.
func appendParentPID(path string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return fmt.Errorf("open the pid file: %w", err)
	}
	_, err = io.WriteString(file, strconv.Itoa(os.Getppid())+"\n")
	return errors.Join(err, file.Close())
}
