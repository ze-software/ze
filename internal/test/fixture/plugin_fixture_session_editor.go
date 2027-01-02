// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: plugin_fixture_04_cli.go -- driveEditor04, the SSH editor pattern this generalises
// Related: register_session_editor.go -- registers the driver
// Related: plugin_fixture_session_editor_bound.go -- the bound on each step's wait and daemon read
// Related: plugin_fixture_session_editor_client.go -- the program that the script types into
// Related: plugin_fixture_session_editor_lost.go -- the `lost` step

package fixture

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// sessionEditorVerb is one step kind of a session editor script.
type sessionEditorVerb uint8

const (
	sessionEditorUnspecified sessionEditorVerb = iota
	// sessionEditorSend types its text into the editor and presses Enter.
	sessionEditorSend
	// sessionEditorWait reads the editor's output until its text appears.
	sessionEditorWait
	// sessionEditorCLI names the `ze cli -c` command the next has/lacks polls.
	sessionEditorCLI
	// sessionEditorHas polls the command until its output holds the text.
	sessionEditorHas
	// sessionEditorLacks polls the command until its output no longer holds the text.
	sessionEditorLacks
	// sessionEditorKey presses the named key from sessionEditorKeys, with no Enter.
	sessionEditorKey
	// sessionEditorKill kills the editor's SSH client, as a dropped connection
	// does. It takes no text, and no step after it may type into the editor.
	sessionEditorKill
	// sessionEditorStop stops the daemon with `ze signal stop`, so a .ci can
	// start a second daemon on the store this one leaves. It takes no text,
	// follows a kill (no editor is left to quit), and is the last step.
	sessionEditorStop
	// sessionEditorInput types its text into the editor with no Enter, so a
	// following key step (Tab) acts on a partial line.
	sessionEditorInput
	// sessionEditorOpen opens one more editor over SSH, as the user its text
	// names, under the session name the step carries. The editor the driver
	// opened from its arguments stays open beside it, so one script holds the
	// live sessions of two users at once.
	sessionEditorOpen
	// sessionEditorHoldHas reads the command for the step's whole duration and
	// fails at the first read whose output does not hold the text.
	sessionEditorHoldHas
	// sessionEditorHoldLacks is sessionEditorHoldHas for a text that must stay absent.
	sessionEditorHoldLacks
	// sessionEditorRedraw changes the width of the terminal, so the program
	// draws its whole screen again. A wait after it reads whole lines, where
	// the program otherwise sends only the part of a line that changed. It
	// takes no text.
	sessionEditorRedraw
	// sessionEditorExited waits until the program ends by itself with status 0,
	// after a key that answered its question. It takes no text, and no step
	// after it may type into the editor.
	sessionEditorExited
	// sessionEditorLost waits until the program ends because its daemon is gone,
	// with any status, and fails when a daemon still answers after that
	// (awaitLost). It takes no text, and no step after it may type into the editor.
	sessionEditorLost
)

// The script words that are not a verb of their own. sessionEditorWordInput is
// a constant because the package already spells "input" for a payload field
// (fieldInput), and the two mean different things.
const (
	sessionEditorWordInput = "input"
	sessionEditorWordUser  = "user"
	sessionEditorWordHas   = "has"
	sessionEditorWordLacks = "lacks"
	sessionEditorWordHold  = "hold"
	// sessionEditorNoDaemon is the trailing driver argument that makes
	// `ze config edit` start its own daemon.
	sessionEditorNoDaemon = "no-daemon"
)

// sessionEditorVerbs maps a script word to its verb. It is the grammar, so the
// parser refuses any word missing here. `hold` maps to its has form, and the
// parser turns it into the lacks form when the line says lacks.
var sessionEditorVerbs = map[string]sessionEditorVerb{
	"send":                 sessionEditorSend,
	"wait":                 sessionEditorWait,
	"cli":                  sessionEditorCLI,
	sessionEditorWordHas:   sessionEditorHas,
	sessionEditorWordLacks: sessionEditorLacks,
	"key":                  sessionEditorKey,
	"kill":                 sessionEditorKill,
	ownedRunnerStop:        sessionEditorStop,
	sessionEditorWordInput: sessionEditorInput,
	"open":                 sessionEditorOpen,
	sessionEditorWordHold:  sessionEditorHoldHas,
	"redraw":               sessionEditorRedraw,
	"exited":               sessionEditorExited,
	"lost":                 sessionEditorLost,
}

// sessionEditorKeys maps a key name a key step accepts to the bytes the
// terminal sends for it. Ctrl-D ends the editor's paste mode; Tab completes
// the line and opens the completion box; Escape dismisses a question. A terminal can
// join Escape to the letter that follows it, so a script presses Enter in between.
var sessionEditorKeys = map[string]string{
	"ctrl-d": "\x04",
	"tab":    "\t",
	"escape": "\x1b",
	"enter":  "\r",
}

// sessionEditorStep is one parsed script line.
type sessionEditorStep struct {
	verb sessionEditorVerb
	text string
	// session names the editor an `@<name>` line or an `open` line addresses.
	// Empty is the editor the driver opened from its arguments.
	session string
	// hold is how long a hold step keeps reading the daemon.
	hold time.Duration
}

// The bounds of a script. sessionEditorStepsMax keeps a runaway file from
// holding the driver past its .ci timeout one step at a time,
// sessionEditorSessionsMax bounds the SSH clients one script keeps open, and
// sessionEditorHoldSecondsMax bounds one hold.
const (
	sessionEditorStepsMax       = 200
	sessionEditorSessionsMax    = 8
	sessionEditorHoldSecondsMax = 120
)

// The size of the terminal each editor starts in.
const (
	sessionEditorRows uint16 = 30
	sessionEditorCols uint16 = 160
)

// sessionEditorHoldInterval is the pause between two reads of a hold.
const sessionEditorHoldInterval = 250 * time.Millisecond

// sessionEditorScriptProgress is what the parser knows after the lines read so
// far: which editors are open, and whether a cli line or a stop was seen.
type sessionEditorScriptProgress struct {
	haveCLI bool
	killed  bool
	stopped bool
	// open holds the named sessions an `open` started and no kill ended.
	open map[string]bool
}

// parseSessionEditorScript reads one step per line: a verb, a space, and its
// text. Blank lines and lines starting with # are skipped. A has, lacks or
// hold before any cli line is refused, because it would read no command. A
// line starting `@<name>` addresses the editor an `open <name> user <user>`
// line started, and a script that leaves such an editor open is refused.
func parseSessionEditorScript(r io.Reader) ([]sessionEditorStep, error) {
	var steps []sessionEditorStep
	state := sessionEditorScriptProgress{open: map[string]bool{}}
	scanner := bufio.NewScanner(r)
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "#") {
			continue
		}
		step, word, err := sessionEditorParseLine(raw)
		if err != nil {
			return nil, fmt.Errorf("script line %d: %w", line, err)
		}
		if err := state.admit(step); err != nil {
			return nil, fmt.Errorf("script line %d: %s %w", line, word, err)
		}
		if len(steps) == sessionEditorStepsMax {
			return nil, fmt.Errorf("script line %d: more than %d steps", line, sessionEditorStepsMax)
		}
		steps = append(steps, step)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(steps) == 0 {
		return nil, errors.New("script has no steps")
	}
	if name, left := state.firstOpen(); left {
		return nil, fmt.Errorf("script ends with session %q open: end it with `@%s kill`", name, name)
	}
	return steps, nil
}

// sessionEditorParseLine reads one non-blank script line into its step and
// answers the verb word the line used, which the caller's refusal names.
func sessionEditorParseLine(raw string) (sessionEditorStep, string, error) {
	word, text, _ := strings.Cut(raw, " ")
	session := ""
	if named, isSession := strings.CutPrefix(word, "@"); isSession {
		session = named
		if !sessionEditorPlainName(session) {
			return sessionEditorStep{}, word, fmt.Errorf("%q does not name a session", word)
		}
		word, text, _ = strings.Cut(strings.TrimSpace(text), " ")
	}
	verb, known := sessionEditorVerbs[word]
	if !known {
		return sessionEditorStep{}, word, fmt.Errorf("unknown verb %q", word)
	}
	step := sessionEditorStep{verb: verb, text: strings.TrimSpace(text), session: session}
	if verb == sessionEditorOpen {
		opened, err := sessionEditorParseOpen(step)
		return opened, word, err
	}
	if verb == sessionEditorHoldHas {
		held, err := sessionEditorParseHold(step)
		return held, word, err
	}
	return step, word, nil
}

// sessionEditorParseOpen reads `open <name> user <user>`: the step's session
// is the name and its text the user.
func sessionEditorParseOpen(step sessionEditorStep) (sessionEditorStep, error) {
	const usage = "open needs `<name> user <user>`"
	if step.session != "" {
		return sessionEditorStep{}, errors.New("open takes no @session: " + usage)
	}
	fields := strings.Fields(step.text)
	if len(fields) != 3 {
		return sessionEditorStep{}, errors.New(usage)
	}
	if fields[1] != sessionEditorWordUser {
		return sessionEditorStep{}, errors.New(usage)
	}
	if !sessionEditorPlainName(fields[0]) {
		return sessionEditorStep{}, fmt.Errorf("open: session name %q is not lower-case letters, digits and hyphens", fields[0])
	}
	if filepath.Base(fields[2]) != fields[2] {
		return sessionEditorStep{}, fmt.Errorf("open: user %q is not a plain name", fields[2])
	}
	step.session = fields[0]
	step.text = fields[2]
	return step, nil
}

// sessionEditorParseHold reads `hold <seconds> has <text>` or `hold <seconds>
// lacks <text>`: the step's text is the needle and its hold the duration.
func sessionEditorParseHold(step sessionEditorStep) (sessionEditorStep, error) {
	const usage = "hold needs `<seconds> has <text>` or `<seconds> lacks <text>`"
	count, rest, _ := strings.Cut(step.text, " ")
	seconds, err := strconv.Atoi(count)
	if err != nil {
		return sessionEditorStep{}, errors.New(usage)
	}
	if seconds < 1 {
		return sessionEditorStep{}, fmt.Errorf("hold lasts %d seconds, and the least is 1", seconds)
	}
	if seconds > sessionEditorHoldSecondsMax {
		return sessionEditorStep{}, fmt.Errorf("hold lasts %d seconds, and the most is %d", seconds, sessionEditorHoldSecondsMax)
	}
	kind, needle, _ := strings.Cut(strings.TrimSpace(rest), " ")
	if kind == sessionEditorWordLacks {
		step.verb = sessionEditorHoldLacks
	} else if kind != sessionEditorWordHas {
		return sessionEditorStep{}, errors.New(usage)
	}
	step.text = strings.TrimSpace(needle)
	step.hold = time.Duration(seconds) * time.Second
	return step, nil
}

// sessionEditorPlainName answers whether name can name a session: lower-case
// letters, digits and hyphens, and at least one of them.
func sessionEditorPlainName(name string) bool {
	if name == "" {
		return false
	}
	return strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// sessionEditorTypes answers whether verb acts on one editor's terminal, the
// steps an `@<name>` may address. Every other verb acts on the daemon.
func sessionEditorTypes(verb sessionEditorVerb) bool {
	// The eight verbs that type into or read one editor; the rest read or stop the daemon.
	//exhaustive:ignore
	switch verb {
	case sessionEditorSend, sessionEditorWait, sessionEditorKey, sessionEditorInput, sessionEditorKill,
		sessionEditorRedraw, sessionEditorExited, sessionEditorLost:
		return true
	}
	return false
}

// sessionEditorEnds answers whether verb leaves its editor with no program, so
// that no later step can type into it.
func sessionEditorEnds(verb sessionEditorVerb) bool {
	// The three verbs after which the program is gone; every other one leaves it running.
	//exhaustive:ignore
	switch verb {
	case sessionEditorKill, sessionEditorExited, sessionEditorLost:
		return true
	}
	return false
}

// firstOpen answers the first named session still open, in name order, and
// whether there is one.
func (s *sessionEditorScriptProgress) firstOpen() (string, bool) {
	names := slices.Sorted(maps.Keys(s.open))
	if len(names) == 0 {
		return "", false
	}
	return names[0], true
}

// admit answers why step cannot follow the lines read so far, or records it.
func (s *sessionEditorScriptProgress) admit(step sessionEditorStep) error {
	if s.stopped {
		return errors.New("after the daemon was stopped")
	}
	if step.verb == sessionEditorOpen {
		if s.open[step.session] {
			return fmt.Errorf("names session %q, which is already open", step.session)
		}
		if len(s.open) == sessionEditorSessionsMax {
			return fmt.Errorf("would hold more than %d sessions open", sessionEditorSessionsMax)
		}
		s.open[step.session] = true
		return nil
	}
	killed := s.killed
	if step.session != "" {
		if !sessionEditorTypes(step.verb) {
			return errors.New("reads or stops the daemon, so it takes no @session")
		}
		if !s.open[step.session] {
			return fmt.Errorf("addresses session %q, which is not open", step.session)
		}
		killed = false
	}
	if err := sessionEditorCheckStep(step.verb, step.text, killed); err != nil {
		return err
	}
	if sessionEditorEnds(step.verb) {
		if step.session == "" {
			s.killed = true
			return nil
		}
		delete(s.open, step.session)
		return nil
	}
	if step.verb == sessionEditorStop {
		if name, left := s.firstOpen(); left {
			return fmt.Errorf("while session %q is open", name)
		}
		s.stopped = true
		return nil
	}
	if step.verb == sessionEditorCLI {
		s.haveCLI = true
		return nil
	}
	if sessionEditorTypes(step.verb) {
		return nil
	}
	if !s.haveCLI {
		return errors.New("before any cli line")
	}
	return nil
}

// sessionEditorCheckStep answers why one step cannot run, or nil. kill, exited, lost,
// redraw and stop take no text and every other verb needs one; a key names a
// known key; nothing types into an editor that already ended; stop needs that end.
func sessionEditorCheckStep(verb sessionEditorVerb, text string, killed bool) error {
	if verb == sessionEditorStop {
		if text != "" {
			return errors.New("takes no text")
		}
		if !killed {
			return errors.New("before the editor was killed")
		}
		return nil
	}
	textless := sessionEditorEnds(verb) || verb == sessionEditorRedraw
	if textless {
		if text != "" {
			return errors.New("takes no text")
		}
		if killed {
			return errors.New("after the editor was killed")
		}
		return nil
	}
	if text == "" {
		return errors.New("needs text")
	}
	if verb == sessionEditorKey {
		if _, known := sessionEditorKeys[text]; !known {
			return fmt.Errorf("names unknown key %q", text)
		}
	}
	if !killed {
		return nil
	}
	if verb == sessionEditorSend {
		return errors.New("after the editor was killed")
	}
	if verb == sessionEditorWait {
		return errors.New("after the editor was killed")
	}
	if verb == sessionEditorKey {
		return errors.New("after the editor was killed")
	}
	if verb == sessionEditorInput {
		return errors.New("after the editor was killed")
	}
	return nil
}

// sessionEditorPendingAfter answers the output after the first needle in buf,
// and whether the needle is there. The rest is what the next wait starts from.
func sessionEditorPendingAfter(buf []byte, needle string) ([]byte, bool) {
	index := bytes.Index(buf, []byte(needle))
	if index < 0 {
		return nil, false
	}
	return buf[index+len(needle):], true
}

// sessionEditorDriver drives `ze config edit <config>` over SSH against the
// running daemon through the steps of a script file, so each .ci of the session
// editor spec states its typing and its assertions on the running daemon in the
// .ci itself. Arguments: <ssh-port> <config> <script> [user <name>] [no-daemon].
// The daemon is on 127.0.0.1, unless <ssh-port> is written <address>:<port>
// (sessionEditorTarget). A trailing `client <program> [<ze option>...]` runs the
// script in another program than `ze config edit` (sessionEditorClientArg).
//
// With no-daemon nothing may answer on the port before the editor opens: the
// editor starts its own daemon, the script runs against it, and the driver
// fails unless that daemon is gone once the editor has quit. The driver runs
// `ze init` in the config's folder first, as an operator does: `ze config
// edit` refuses a folder with no store before it starts any daemon.
func sessionEditorDriver(ctx context.Context, args []string) error {
	choice, args, err := sessionEditorClientArg(args)
	if err != nil {
		return err
	}
	user, daemon, err := sessionEditorArgs(args)
	if err != nil {
		return err
	}
	content, err := os.ReadFile(args[2])
	if err != nil {
		return err
	}
	steps, err := parseSessionEditorScript(bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("%s: %w", args[2], err)
	}
	script := sessionEditorScript{port: args[0], config: args[1], choice: choice, waitBound: sessionEditorWaitBound}
	if daemon {
		script.env, err = sessionEditorClientEnv(ctx, args[0], user)
		if err != nil {
			return err
		}
		if err := script.run(ctx, steps); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: session editor script completed") //nolint:errcheck // fixture progress line
		return nil
	}
	script.env, err = sessionEditorClientInit(ctx, args[0], user)
	if err != nil {
		return err
	}
	if output, err := runCommandProcess04(ctx, script.env, nil, "cli", "-c", sessionEditorProbe); err == nil {
		return fmt.Errorf("no-daemon: a daemon already answers on port %s, so the editor would start none:\n%s", args[0], output)
	}
	// With a daemon running, the daemon created this store when it started.
	storeDir, err := filepath.Abs(filepath.Dir(args[1]))
	if err != nil {
		return err
	}
	if err := sessionEditorStoreInit(ctx, script.env, storeDir, user, args[0]); err != nil {
		return fmt.Errorf("no-daemon: ze init in the config's folder %s: %w", storeDir, err)
	}
	if err := script.run(ctx, steps); err != nil {
		return err
	}
	// The probe failing is the state waited for: no daemon is left to answer.
	var answer string
	var unanswered error
	if !Poll(ctx, 50, 200*time.Millisecond, func() bool {
		answer, unanswered = runCommandProcess04(ctx, script.env, nil, "cli", "-c", sessionEditorProbe)
		return unanswered != nil
	}) {
		return fmt.Errorf("no-daemon: the daemon the editor started still answers on port %s after the editor quit:\n%s", args[0], answer)
	}
	fmt.Fprintln(os.Stderr, "OK: session editor script completed on the editor's own daemon, which stopped with it") //nolint:errcheck // fixture progress line
	return nil
}

// sessionEditorProbe is the command that answers once a daemon serves SSH.
const sessionEditorProbe = "show version"

// sessionEditorArgs reads the driver's arguments: the user (sessionEditorUser)
// and whether a daemon is already running, which a trailing no-daemon denies.
func sessionEditorArgs(args []string) (string, bool, error) {
	daemon := true
	if len(args) > 3 {
		if args[len(args)-1] == sessionEditorNoDaemon {
			daemon = false
			args = args[:len(args)-1]
		}
	}
	user, err := sessionEditorUser(args)
	return user, daemon, err
}

// sessionEditorUser answers the SSH user the driver logs in as: admin for the
// three positional arguments, or the name a trailing `user <name>` gives, so a
// .ci can drive a second user (a LIVE conflict needs two). Any other shape is
// refused with the usage line.
func sessionEditorUser(args []string) (string, error) {
	const usage = "usage: session-editor <ssh-port> <config> <script> [user <name>] [no-daemon]"
	if len(args) == 3 {
		return valueTestUser, nil
	}
	if len(args) != 5 {
		return "", errors.New(usage)
	}
	if args[3] != sessionEditorWordUser {
		return "", errors.New(usage)
	}
	if args[4] == "" {
		return "", errors.New(usage)
	}
	if filepath.Base(args[4]) != args[4] {
		return "", fmt.Errorf("session-editor: user %q is not a plain name", args[4])
	}
	return args[4], nil
}

// sessionEditorClientEnv is sessionEditorClientInit, then a wait until the
// daemon answers.
func sessionEditorClientEnv(ctx context.Context, port, user string) ([]string, error) {
	env, err := sessionEditorClientInit(ctx, port, user)
	if err != nil {
		return nil, err
	}
	var last string
	var lastErr error
	// Poll ends on an answer, or on a probe the daemon took and never
	// answered: another probe would wait the same way. Only an answer leaves
	// lastErr nil, so lastErr, not Poll's verdict, says which ended it.
	if Poll(ctx, 50, 200*time.Millisecond, func() bool {
		last, lastErr = sessionEditorDaemonRead(ctx, env, sessionEditorWaitBound, "cli", "-c", sessionEditorProbe)
		if lastErr == nil {
			return true
		}
		_, expired := errors.AsType[*sessionEditorReadExpired](lastErr)
		// refuse-by-default: guards Poll -- false asks Poll to try again; the error itself is kept in lastErr and reported below
		return expired
	}) {
		if lastErr == nil {
			return env, nil
		}
	}
	return nil, fmt.Errorf("daemon did not become reachable: %w: %s", lastErr, last)
}

// sessionEditorClientInit writes user's SSH credentials with `ze init` into a
// client directory of its own, so two users in one .ci stay apart, and reuses
// them when the same user reconnects. It answers the client's environment.
func sessionEditorClientInit(ctx context.Context, target, user string) ([]string, error) {
	host, port, err := sessionEditorTarget(target)
	if err != nil {
		return nil, err
	}
	clientDir, err := filepath.Abs("client-db-" + user)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(clientDir, 0o750); err != nil {
		return nil, err
	}
	// Dotted, as operators export it: it outranks ZE_CONFIG_DIR, so no-daemon
	// runs prove ephemeralDaemonEnv hands the config's own folder over it.
	env := overrideEnv04(os.Environ(),
		"ze.config.dir="+clientDir,
		"ZE_SSH_PASSWORD=testpass",
		"ZE_SSH_HOST="+host,
		"ZE_SSH_PORT="+port,
		"ZE_SSH_USERNAME="+user,
		"NO_COLOR=1",
		"TERM=xterm",
	)
	if err := sessionEditorStoreInit(ctx, env, clientDir, user, target); err != nil {
		return nil, err
	}
	return env, nil
}

// sessionEditorTarget splits the driver's first argument into the address and the
// port of the daemon. A bare port is one of 127.0.0.1. A client in another
// network namespace cannot reach that, so its .ci writes <address>:<port>.
func sessionEditorTarget(target string) (host, port string, err error) {
	if !strings.Contains(target, ":") {
		return "127.0.0.1", target, nil
	}
	addr, err := netip.ParseAddrPort(target)
	if err != nil {
		return "", "", fmt.Errorf("session-editor: %q is not a port or <address>:<port>: %w", target, err)
	}
	return addr.Addr().String(), strconv.Itoa(int(addr.Port())), nil
}

// sessionEditorStoreInit runs `ze init` for user in dir, with env's other
// settings, unless dir already holds a store: a later script for the same user
// in one .ci reconnects over the credentials the first one wrote, and `ze
// init` refuses a database that already exists.
func sessionEditorStoreInit(ctx context.Context, env []string, dir, user, target string) error {
	host, port, err := sessionEditorTarget(target)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(filepath.Join(dir, "database"))
	if statErr == nil {
		return nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("store of %s in %s: %w", user, dir, statErr)
	}
	initInput := user + "\ntestpass\n" + host + "\n" + port + "\n\n"
	_, err = runCommandProcess04(ctx, overrideEnv04(env, "ZE_CONFIG_DIR="+dir), strings.NewReader(initInput), "init")
	return err
}

// sessionEditorSession is one editor the script holds open over a PTY.
type sessionEditorSession struct {
	name       string
	cmd        *exec.Cmd
	terminal   *os.File
	pending    []byte
	transcript bytes.Buffer
	// ended is set once a kill, exited or lost step reaped the client.
	ended bool
}

// sessionEditorScript is what one run of a script works on: where the daemon
// listens, the config the editors open, and the first editor's environment,
// which the daemon steps (cli, has, lacks, hold, stop) read the daemon with.
type sessionEditorScript struct {
	// port is the daemon's SSH port, which an open step logs another user in
	// on. Empty for a caller that built its own environment: open is refused.
	port   string
	dir    string
	config string
	env    []string
	// choice is the program each editor of the script runs in, and its options.
	choice sessionEditorClientChoice
	// waitBound is the longest a wait or a first frame waits for its text:
	// sessionEditorWaitBound, or a short bound a unit test sets.
	waitBound time.Duration
}

// sessionEditorRun opens the editor over a PTY, runs the steps, and quits.
// A failure carries the editor transcript, so the .ci log shows the screen the
// step was looking at.
func sessionEditorRun(ctx context.Context, env []string, config string, steps []sessionEditorStep) error {
	return sessionEditorRunIn(ctx, env, "", config, steps)
}

// sessionEditorRunIn is sessionEditorRun typed in dir, "" for the fixture's
// own directory. `ze config edit <name>` finds its store in the folder of the
// path it is given (resolve.StoreDir), so a bare stored name reaches the store
// of the directory it is typed in.
func sessionEditorRunIn(ctx context.Context, env []string, dir, config string, steps []sessionEditorStep) error {
	return sessionEditorScript{dir: dir, config: config, env: env, waitBound: sessionEditorWaitBound}.run(ctx, steps)
}

// start opens one editor as env's user and waits for its first frame.
func (script sessionEditorScript) start(ctx context.Context, name string, env []string) (*sessionEditorSession, error) {
	argv, err := script.command(env)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the fixture chooses the program and its arguments
	cmd.Env = env
	cmd.Dir = script.dir
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: sessionEditorRows, Cols: sessionEditorCols})
	if err != nil {
		return nil, err
	}
	session := &sessionEditorSession{name: name, cmd: cmd, terminal: terminal}
	err = session.waitFor(ctx, "\x1b[?1049h", script.waitBound)
	if err != nil {
		return session, fmt.Errorf("config editor did not draw its first frame: %w", err)
	}
	return session, nil
}

// sessionEditorTeardown kills and reaps every client a failed step left
// running, and closes every terminal.
func sessionEditorTeardown(sessions []*sessionEditorSession) {
	for _, session := range sessions {
		if session.cmd.ProcessState == nil {
			_, _ = killSessionEditor(session.cmd, session.terminal) //nolint:errcheck // fixture teardown after a failed step
		}
		_ = session.terminal.Close() //nolint:errcheck // fixture teardown
	}
}

// sessionEditorTranscripts answers what every editor of the script showed: the
// one transcript alone for a script with one editor, and each under its
// session's name for a script that opened more.
func sessionEditorTranscripts(sessions []*sessionEditorSession) string {
	if len(sessions) == 1 {
		return sessions[0].transcript.String()
	}
	var all strings.Builder
	for _, session := range sessions {
		name := session.name
		if name == "" {
			name = "(the driver's own)"
		}
		all.WriteString("--- session ")
		all.WriteString(name)
		all.WriteString(" ---\n")
		all.WriteString(session.transcript.String())
		all.WriteString("\n")
	}
	return all.String()
}

// run opens the first editor, runs the steps, and quits that editor unless a
// kill ended it. An editor an open step started is ended by its own kill.
func (script sessionEditorScript) run(ctx context.Context, steps []sessionEditorStep) error {
	var sessions []*sessionEditorSession
	defer func() { sessionEditorTeardown(sessions) }()

	first, err := script.start(ctx, "", script.env)
	if first != nil {
		sessions = append(sessions, first)
	}
	if err != nil {
		return fmt.Errorf("%w\n%s", err, sessionEditorTranscripts(sessions))
	}
	named := map[string]*sessionEditorSession{"": first}
	command := ""
	for i, step := range steps {
		if step.verb == sessionEditorOpen {
			opened, err := script.open(ctx, step)
			if opened != nil {
				sessions = append(sessions, opened)
				named[step.session] = opened
			}
			if err != nil {
				return fmt.Errorf("step %d (open %s): %w\n%s", i+1, step.session, err, sessionEditorTranscripts(sessions))
			}
			continue
		}
		session := named[step.session]
		if session == nil {
			return fmt.Errorf("step %d (%q): no session %q is open", i+1, step.text, step.session)
		}
		switch step.verb {
		case sessionEditorSend:
			_, err = session.terminal.WriteString(step.text + "\r")
		case sessionEditorWait:
			err = session.waitFor(ctx, step.text, script.waitBound)
		case sessionEditorCLI:
			command = step.text
		case sessionEditorHas:
			err = sessionEditorPoll(ctx, script.env, command, step.text, true)
		case sessionEditorLacks:
			err = sessionEditorPoll(ctx, script.env, command, step.text, false)
		case sessionEditorHoldHas:
			err = sessionEditorHold(ctx, script.env, command, step.text, true, step.hold)
		case sessionEditorHoldLacks:
			err = sessionEditorHold(ctx, script.env, command, step.text, false, step.hold)
		case sessionEditorKey:
			_, err = session.terminal.WriteString(sessionEditorKeys[step.text])
		case sessionEditorInput:
			_, err = session.terminal.WriteString(step.text)
		case sessionEditorKill:
			var tail string
			tail, err = killSessionEditor(session.cmd, session.terminal)
			session.transcript.WriteString(tail)
			session.ended = true
		case sessionEditorRedraw:
			err = session.redraw()
		case sessionEditorExited:
			err = session.awaitExit()
			session.ended = err == nil
		case sessionEditorLost:
			err = session.awaitLost(ctx, script.env, script.waitBound)
		case sessionEditorStop:
			_, err = sessionEditorDaemonRead(ctx, script.env, sessionEditorWaitBound, "signal", ownedRunnerStop)
		case sessionEditorOpen:
			panic("BUG: the open step was handled before the switch")
		case sessionEditorUnspecified:
			panic("BUG: parseSessionEditorScript produced an unspecified step")
		}
		if err == nil {
			continue
		}
		if expired, isExpired := errors.AsType[*sessionEditorWaitExpired](err); isExpired {
			return sessionEditorWaitFailure(i+1, session, expired)
		}
		return fmt.Errorf("step %d (%q): %w\n%s", i+1, step.text, err, sessionEditorTranscripts(sessions))
	}
	if first.ended {
		return nil
	}
	if _, err := first.terminal.WriteString("quit\r"); err != nil {
		return fmt.Errorf("quit: %w\n%s", err, sessionEditorTranscripts(sessions))
	}
	if err := first.awaitExit(); err != nil {
		return fmt.Errorf("%w\n%s", err, sessionEditorTranscripts(sessions))
	}
	return nil
}

// awaitExit reads the terminal until the program ends, and reaps it. It fails
// when the program is still there at the PTY read deadline, or ends with an error.
func (session *sessionEditorSession) awaitExit() error {
	tail, err := readPTYUntil04(session.terminal, nil, true)
	session.transcript.WriteString(tail)
	if err != nil {
		return fmt.Errorf("config editor did not exit after quit: %w", err)
	}
	if err := session.cmd.Wait(); err != nil {
		return fmt.Errorf("config editor exited: %w", err)
	}
	return nil
}

// redraw makes the terminal one column narrower, or gives it its first width
// back, so each call is a change that the program has to draw.
func (session *sessionEditorSession) redraw() error {
	size, err := pty.GetsizeFull(session.terminal)
	if err != nil {
		return fmt.Errorf("read the size of the terminal: %w", err)
	}
	if size.Cols == sessionEditorCols {
		size.Cols--
	} else {
		size.Cols = sessionEditorCols
	}
	if err := pty.Setsize(session.terminal, size); err != nil {
		return fmt.Errorf("change the size of the terminal: %w", err)
	}
	return nil
}

// open starts the editor of an open step: it logs the step's user in on the
// driver's port and opens the same config beside the editors already open.
func (script sessionEditorScript) open(ctx context.Context, step sessionEditorStep) (*sessionEditorSession, error) {
	if script.port == "" {
		return nil, errors.New("this caller gave the script no SSH port to log another user in on")
	}
	env, err := sessionEditorClientEnv(ctx, script.port, step.text)
	if err != nil {
		return nil, err
	}
	return script.start(ctx, step.session, env)
}

// sessionEditorWaitFor reads the PTY from pending until needle appears, records
// what it read in transcript, and answers the output after the needle.
func sessionEditorWaitFor(ctx context.Context, terminal *os.File, pending []byte, transcript *bytes.Buffer, needle string) ([]byte, error) {
	if rest, found := sessionEditorPendingAfter(pending, needle); found {
		return rest, nil
	}
	buf, err := readPTYUntilContext04(ctx, terminal, pending, false, needle)
	transcript.WriteString(buf[len(pending):])
	if err != nil {
		return nil, fmt.Errorf("waiting for %q: %w", needle, err)
	}
	rest, _ := sessionEditorPendingAfter([]byte(buf), needle)
	return rest, nil
}

func (expired *sessionEditorWaitExpired) Error() string {
	return strconv.Quote(expired.needle) + " did not appear within " + expired.bound.String()
}

func (expired *sessionEditorReadExpired) Error() string {
	return "`ze " + expired.command + "` gave no answer within " + expired.bound.String() +
		", so the daemon took the command and never replied; its log in the test output shows what it was doing"
}

// sessionEditorPoll runs `ze cli -c command` until its output holds needle
// (want true) or no longer holds it (want false). The daemon applies a commit
// after the editor reports it, so one read could see the previous state. A
// read the daemon never answers ends the poll at once: another read would
// wait the same way.
func sessionEditorPoll(ctx context.Context, env []string, command, needle string, want bool) error {
	var last string
	var unanswered error
	matched := Poll(ctx, 100, 100*time.Millisecond, func() bool {
		output, err := sessionEditorDaemonRead(ctx, env, sessionEditorWaitBound, "cli", "-c", command)
		last = output
		if err == nil {
			return strings.Contains(output, needle) == want
		}
		if _, expired := errors.AsType[*sessionEditorReadExpired](err); expired {
			unanswered = err
			// true only ends Poll: unanswered, read below, is the answer.
			return true
		}
		return false
	})
	if unanswered != nil {
		return unanswered
	}
	if matched {
		return nil
	}
	if want {
		return fmt.Errorf("%q never held %q; last output:\n%s", command, needle, last)
	}
	return fmt.Errorf("%q still held %q; last output:\n%s", command, needle, last)
}

// sessionEditorHold reads `ze cli -c command` for the whole of duration and
// fails at the first read that disagrees with want (sessionEditorHoldRead).
func sessionEditorHold(ctx context.Context, env []string, command, needle string, want bool, duration time.Duration) error {
	return sessionEditorHoldRead(ctx, command, needle, want, duration, sessionEditorHoldInterval, func() (string, error) {
		return sessionEditorDaemonRead(ctx, env, sessionEditorWaitBound, "cli", "-c", command)
	})
}

// sessionEditorHoldRead calls read every interval for the whole of duration.
// Every answer must hold needle (want true) or lack it (want false), and a
// read that fails is a failure of the hold: an answer that could not be read
// says nothing about the value. The last read starts after duration has
// passed, so a value that a deadline inside the hold would change is read on
// the far side of that deadline. A poll (has, lacks) waits for a state to
// arrive; a hold proves a state did not leave.
func sessionEditorHoldRead(ctx context.Context, command, needle string, want bool, duration, interval time.Duration, read func() (string, error)) error {
	start := time.Now()
	for {
		elapsed := time.Since(start)
		output, err := read()
		if err != nil {
			return fmt.Errorf("hold: %q could not be read %s into a hold of %s: %w", command, elapsed.Round(time.Millisecond), duration, err)
		}
		held := strings.Contains(output, needle)
		if held != want {
			if want {
				return fmt.Errorf("hold: %q lost %q %s into a hold of %s; output:\n%s", command, needle, elapsed.Round(time.Millisecond), duration, output)
			}
			return fmt.Errorf("hold: %q gained %q %s into a hold of %s; output:\n%s", command, needle, elapsed.Round(time.Millisecond), duration, output)
		}
		if elapsed >= duration {
			return nil
		}
		timer := time.NewTimer(min(interval, duration-elapsed))
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("hold: %q was cut short %s into a hold of %s: %w", command, elapsed.Round(time.Millisecond), duration, ctx.Err())
		case <-timer.C:
		}
	}
}

// killSessionEditor kills the client and every process of its group, reads its
// terminal to the end, and reaps it. pty.Start makes the client the leader of
// its own session, so its process group is the one a child it forked is in.
//
// The group matters because the drain ends only when no process holds the
// terminal. The kernel sends SIGHUP to that group when the leader dies, but a
// process that inherited an ignored SIGHUP (every one started under nohup)
// survives it and goes on writing, so a kill of the client alone leaves the
// drain reading until its deadline.
//
// The read is what lets the client exit: a script that only sends and polls the
// daemon leaves the client's output unread, and a process whose controlling
// terminal holds unread output waits on its exit for that output to drain, so
// a bare Kill then Wait never returns. It answers what the drain read.
func killSessionEditor(cmd *exec.Cmd, terminal *os.File) (string, error) {
	// A client that already exited still has to be drained and reaped, so a
	// failed Kill is answered only after both.
	killErr := cmd.Process.Kill()
	// Only an unreaped client still owns its number: after a Wait the group the
	// number names can be another program's.
	if cmd.ProcessState == nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) //nolint:errcheck // a group with no live process left refuses the signal, which is the state asked for
	}
	tail, _ := readPTYUntil04(terminal, nil, true) //nolint:errcheck // the drain ends at EOF or its deadline; Wait below is the answer
	_ = cmd.Wait()                                 //nolint:errcheck // a killed client exits with the signal, which is the point
	return tail, killErr
}
