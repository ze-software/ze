// Design: docs/contributing/running-commands.md -- session identity, and what each agent owns
//
// This file resolves the canonical session identity and its checkout-local
// directories without invoking the shell or Python helpers that native le replaces.
package lepath

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/sessiondir"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/procscan"
)

const sessionRoot = "session"

// procRoot is the Linux process filesystem. A host without it falls back to ps.
const procRoot = "/proc"

// SessionPaths is one session's identity and checkout-root-relative paths.
// Dir owns all session state. Scratch is the subdirectory for temporary work.
type SessionPaths struct {
	ID      string
	Dir     string
	Scratch string
}

// ResolveSession resolves the canonical four-source identity and its
// checkout-local paths in-process. The returned paths are relative to root.
// Resolution creates the session directory, named <YYYY-MM-DD>-<HHMMSS> when it
// is first made and owned through its .session-id, so a session does not move
// at midnight (internal/core/sessiondir). Scratch is created only when
// ensureScratch is true.
//
// A non-empty raw harness session environment variable
// (CLAUDE_CODE_SESSION_ID, ANTIGRAVITY_CONVERSATION_ID, CODEX_THREAD_ID) that
// is unsafe is an error. It MUST NOT fall through to another identity source
// because that would make one process adopt state written for another session.
func ResolveSession(root string, ensureScratch bool) (SessionPaths, error) {
	return resolveSession(root, ensureScratch, nativeProcess{})
}

func resolveSession(root string, ensureScratch bool, process sessionProcess) (SessionPaths, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return SessionPaths{}, fmt.Errorf("resolve session checkout %s: %w", root, err)
	}
	info, err := os.Stat(absoluteRoot)
	if err != nil {
		return SessionPaths{}, fmt.Errorf("open session checkout %s: %w", absoluteRoot, err)
	}
	if !info.IsDir() {
		return SessionPaths{}, fmt.Errorf("open session checkout %s: not a directory", absoluteRoot)
	}

	id, err := resolveSessionID(absoluteRoot, process)
	if err != nil {
		return SessionPaths{}, err
	}
	dir, err := resolveSessionDir(absoluteRoot, id)
	if err != nil {
		return SessionPaths{}, err
	}
	paths := SessionPaths{
		ID:      id,
		Dir:     dir,
		Scratch: filepath.Join(dir, "scratch"),
	}
	if !ensureScratch {
		return paths, nil
	}
	// 0o777 is deliberate: every agent account on this host shares one session
	// scratch tree, and a narrower mode locks the second account out of it.
	if err := os.MkdirAll(filepath.Join(absoluteRoot, paths.Scratch), 0o777); err != nil { //nolint:gosec // shared across agent accounts, see above
		return SessionPaths{}, fmt.Errorf("create session scratch %s: %w", paths.Scratch, err)
	}
	return paths, nil
}

// ResolveSessionID resolves the canonical four-source identity alone, for a
// caller that needs the id and not the directory: ResolveSession creates the
// session directory, and this creates none.
func ResolveSessionID(root string) (string, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve session checkout %s: %w", root, err)
	}
	return resolveSessionID(absoluteRoot, nativeProcess{})
}

// SpecClaimMarker answers the file holding the spec claim of one harness
// session, or of one of its agents when agent is not "". Each agent owns its
// marker, so a claim by one never replaces a sibling's or the parent's; a
// reader that finds no agent marker reads the parent's, which is the claim
// the agent was spawned under. An unsafe or ambiguous identity is an error.
func SpecClaimMarker(root, session, agent string) (string, error) {
	if !safeSessionID(session) {
		return "", fmt.Errorf("spec claim marker: unsafe session id %q", session)
	}
	fingerprint, err := AgentFingerprint(session, agent)
	if err != nil {
		return "", err
	}
	name := specClaimPrefix + fingerprint
	// The session id "id" would name the session directory's owner file, which
	// ParseSpecClaimMarker refuses, so the claim would be invisible to the
	// claim list and the reaper.
	if name == sessiondir.IDFile {
		return "", fmt.Errorf("spec claim marker: session id %q would name %s, the file that records a session directory's owner", session, sessiondir.IDFile)
	}
	return filepath.Join(root, "tmp", sessionRoot, name), nil
}

// specClaimPrefix starts the file name of every spec claim marker under
// tmp/session. SpecClaimMarker writes it and ParseSpecClaimMarker reads it, so
// the name has one shape.
const specClaimPrefix = ".session-"

// ParseSpecClaimMarker reads the holder back out of a claim marker's file name,
// the inverse of SpecClaimMarker: the harness session, and the agent, or ""
// for the session's main thread. ok is false for any name SpecClaimMarker
// never produces: another prefix, an unsafe session or agent id, or the
// session directory's own owner file (sessiondir.IDFile), which shares the
// prefix and holds no claim.
func ParseSpecClaimMarker(name string) (session, agent string, ok bool) {
	if name == sessiondir.IDFile {
		return "", "", false
	}
	fingerprint, found := strings.CutPrefix(name, specClaimPrefix)
	if !found {
		return "", "", false
	}
	session, agent, joined := strings.Cut(fingerprint, agentSeparator)
	if !safeSessionID(session) {
		return "", "", false
	}
	if joined && !ValidAgentID(agent) {
		return "", "", false
	}
	return session, agent, true
}

// MarkerOwnedBy reports whether a flat marker file name under tmp/session
// belongs to one harness session: <prefix>-<session> for the session itself,
// or <prefix>-<session>+<agent> for one of its agents (AgentFingerprint, so
// SpecClaimMarker's names among them). A reaper matches on it, so an agent's
// markers go with the session they were made under. No marker prefix holds
// agentSeparator, so the first one is the join.
func MarkerOwnedBy(name, session string) bool {
	if base, agent, joined := strings.Cut(name, agentSeparator); joined {
		if !ValidAgentID(agent) {
			return false
		}
		name = base
	}
	return strings.HasSuffix(name, "-"+session)
}

// SessionForID resolves paths for a validated hook payload identity without
// consulting ambient process state. Like ResolveSession it creates the session
// directory when id owns none, and it never creates scratch.
func SessionForID(root, id string) (SessionPaths, error) {
	if !safeSessionID(id) {
		return SessionPaths{}, fmt.Errorf("session paths: unsafe session id %q", id)
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return SessionPaths{}, fmt.Errorf("resolve session checkout %s: %w", root, err)
	}
	dir, err := resolveSessionDir(absoluteRoot, id)
	if err != nil {
		return SessionPaths{}, err
	}
	return SessionPaths{ID: id, Dir: dir, Scratch: filepath.Join(dir, "scratch")}, nil
}

func resolveSessionID(root string, process sessionProcess) (string, error) {
	id, err := sessionIDFromContext(process)
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, nil
	}
	return mintSessionID(root, process)
}

// sessionIDLengthMax bounds, in bytes, a session id and an agent id. The
// harness's ids are 36 bytes (a session UUID) and 17 (an agent id), so 96
// leaves more than twice their length for a harness that grows them. The
// longest file name this package joins from both ids, the commit namespace
// file "commit-session-id-" + session + "+" + agent, then stays under a file
// name's 255 bytes (211 at the bound; 118 is where it would pass 255). The
// bound also sits under the hook start text's 240-byte echo bound, so that
// text prints a valid id whole and never cuts one.
const sessionIDLengthMax = 96

// IDRule states, as one sentence for a message that refuses an id, the set
// safeSessionID accepts: its characters and its length bound, the number read
// from sessionIDLengthMax so the text cannot drift from the check.
func IDRule() string {
	return "An id holds only letters, digits, '.', '_' and '-', at most " + strconv.Itoa(sessionIDLengthMax) + " bytes."
}

// safeSessionID reports whether id can name one file: at most
// sessionIDLengthMax bytes of letters, digits, '.', '_' and '-', and not a dot
// segment. It is the one check behind ValidSessionID and ValidAgentID, so
// every consumer of an id accepts the same set.
func safeSessionID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	if len(id) > sessionIDLengthMax {
		return false
	}
	for index := range len(id) {
		character := id[index]
		if character >= 'a' && character <= 'z' {
			continue
		}
		if character >= 'A' && character <= 'Z' {
			continue
		}
		if character >= '0' && character <= '9' {
			continue
		}
		if character == '.' || character == '_' || character == '-' {
			continue
		}
		return false
	}
	return true
}

// ValidSessionID reports whether id is safe as one checkout-local filename
// component. Hook payloads use this before copying an identity into a command.
func ValidSessionID(id string) bool {
	return safeSessionID(id)
}

func sessionIDFromProcess(process sessionProcess) string {
	pid := process.PID()
	for range 256 {
		if pid <= 1 {
			return ""
		}
		argv, _ := process.Argv(pid)
		if id := safeSessionIDFromArgv(argv); id != "" {
			return id
		}
		parent, err := process.parentPID(pid)
		if err != nil || parent <= 0 || parent == pid {
			return ""
		}
		pid = parent
	}
	return ""
}

func safeSessionIDFromArgv(argv []string) string {
	for index, argument := range argv {
		if argument == "--session-id" && index+1 < len(argv) {
			if safeSessionID(argv[index+1]) {
				return argv[index+1]
			}
			return ""
		}
		if value, found := strings.CutPrefix(argument, "--session-id="); found {
			if safeSessionID(value) {
				return value
			}
			return ""
		}
	}
	return ""
}

func sessionIDFromJWT(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || !safeSessionID(claims.SessionID) {
		return ""
	}
	return claims.SessionID
}

func mintSessionID(root string, process sessionProcess) (string, error) {
	cache := sessionIdentityCache(root, process)
	cacheDir := filepath.Dir(cache)

	existing, err := readCachedSessionID(cache)
	if err == nil && existing != "" {
		now := time.Now()
		_ = os.Chtimes(cache, now, now)
		return existing, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read session identity cache %s: %w", cache, err)
	}
	// 0o777 is deliberate: the identity cache is shared by every agent account.
	if err := os.MkdirAll(cacheDir, 0o777); err != nil { //nolint:gosec // shared across agent accounts, see above
		return "", fmt.Errorf("create session identity cache directory %s: %w", cacheDir, err)
	}
	minted, err := randomSessionID()
	if err != nil {
		return "", fmt.Errorf("mint session identity: %w", err)
	}
	temporary := cache + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if err := writeSessionID(temporary, minted); err != nil {
		_ = os.Remove(temporary)
		return "", fmt.Errorf("write session identity cache %s: %w", temporary, err)
	}
	if err := os.Rename(temporary, cache); err != nil {
		_ = os.Remove(temporary)
		return "", fmt.Errorf("publish session identity cache %s: %w", cache, err)
	}
	published, err := readCachedSessionID(cache)
	if err != nil {
		return "", fmt.Errorf("read published session identity cache %s: %w", cache, err)
	}
	if published == "" {
		return "", fmt.Errorf("read published session identity cache %s: unsafe identity", cache)
	}
	return published, nil
}

func readCachedSessionID(path string) (string, error) {
	content, err := os.ReadFile(path) //nolint:gosec // path is the identity cache this package composes
	if err != nil {
		return "", err
	}
	line, _, _ := bytes.Cut(content, []byte{'\n'})
	id := strings.TrimSpace(string(line))
	if !safeSessionID(id) {
		return "", nil
	}
	return id, nil
}

func writeSessionID(path, id string) error {
	// 0o666 is deliberate: the identity cache is rewritten by every agent account.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666) //nolint:gosec // shared across agent accounts, see above
	if err != nil {
		return err
	}
	if _, err := file.WriteString(id + "\n"); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func randomSessionID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	return fmt.Sprintf(
		"%08x-%04x-%04x-%04x-%012x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16],
	), nil
}

// resolveSessionDir answers id's directory relative to root, creating it the
// first time (internal/core/sessiondir, the one copy of the rule). 0o777 is
// deliberate, as for scratch: every agent account on this host shares the tree.
func resolveSessionDir(root, id string) (string, error) {
	relativeRoot := filepath.Join("tmp", sessionRoot)
	name, err := sessiondir.Resolve(filepath.Join(root, relativeRoot), id, time.Now(), 0o777)
	if err != nil {
		return "", err
	}
	return filepath.Join(relativeRoot, name), nil
}

func sessionCacheKey(process sessionProcess, pid int) string {
	start, err := process.Start(pid)
	if err != nil {
		start = ""
	}
	start = pathToken(start)
	if start == "" {
		start = "unknown"
	}
	return strconv.Itoa(pid) + "-" + start
}

func pathToken(value string) string {
	var token textbuf.Buffer
	separator := false
	for _, character := range strings.TrimSpace(value) {
		safe := character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '.' || character == '_' || character == '-'
		if safe {
			if separator {
				token.Byte('_')
			}
			token.WriteRune(character)
			separator = false
			continue
		}
		if token.Len() > 0 {
			separator = true
		}
	}
	return strings.Trim(token.String(), "_")
}

func sessionCLIAncestor(process sessionProcess) int {
	pid := process.PID()
	top := pid
	for range 256 {
		if pid <= 1 {
			return top
		}
		if processIsCLI(process, pid) {
			return pid
		}
		top = pid
		parent, err := process.parentPID(pid)
		if err != nil || parent <= 0 || parent == pid {
			return top
		}
		pid = parent
	}
	return top
}

func processIsCLI(process sessionProcess, pid int) bool {
	command, err := process.comm(pid)
	if err != nil {
		command = ""
	}
	argv, _ := process.Argv(pid)
	return procscan.HarnessOf(command, argv) != procscan.HarnessNone
}

type sessionProcess interface {
	PID() int
	parentPID(int) (int, error)
	Argv(int) ([]string, error)
	comm(int) (string, error)
	Start(int) (string, error)
}

type nativeProcess struct{}

func (nativeProcess) PID() int { return os.Getpid() }

func (nativeProcess) ps(pid int, field string) (string, error) {
	//nolint:gosec // pid is a numeric process identifier and field is a package constant
	output, err := exec.CommandContext(context.Background(), "ps", "-o", field, "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func (nativeProcess) parentPID(pid int) (int, error) {
	content, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "status"))
	if err != nil {
		parent, psErr := (nativeProcess{}).ps(pid, "ppid=")
		if psErr != nil {
			return 0, psErr
		}
		return strconv.Atoi(parent)
	}
	for line := range bytes.SplitSeq(content, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("PPid:")) {
			continue
		}
		fields := bytes.Fields(line)
		if len(fields) != 2 {
			return 0, fmt.Errorf("malformed PPid line %q", line)
		}
		return strconv.Atoi(string(fields[1]))
	}
	return 0, errors.New("PPid is absent")
}

func (nativeProcess) Argv(pid int) ([]string, error) {
	content, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cmdline"))
	if err != nil {
		command, psErr := (nativeProcess{}).ps(pid, "command=")
		if psErr != nil {
			return nil, psErr
		}
		return strings.Fields(command), nil
	}
	parts := bytes.Split(content, []byte{0})
	argv := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) != 0 {
			argv = append(argv, string(part))
		}
	}
	return argv, nil
}

func (nativeProcess) comm(pid int) (string, error) {
	content, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "comm"))
	if err != nil {
		return (nativeProcess{}).ps(pid, "comm=")
	}
	return strings.TrimSpace(string(content)), nil
}

func (nativeProcess) Start(pid int) (string, error) {
	content, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return (nativeProcess{}).ps(pid, "lstart=")
	}
	_, remainder, found := bytes.CutLast(content, []byte{')'})
	if !found {
		return "", errors.New("process command has no closing parenthesis")
	}
	fields := bytes.Fields(remainder)
	if len(fields) <= 19 {
		return "", errors.New("process stat has no start time")
	}
	return string(fields[19]), nil
}
