// Design: docs/architecture/testing/ci-format.md -- mock TACACS+ server for AAA testing

package tacacs

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/tacacs"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/commandflag"
)

type tacacsMockUser struct {
	name    string
	pass    string
	privLvl uint8
}

type tacacsUserList []tacacsMockUser

func (u *tacacsUserList) String() string { return textbuf.IntStr(int64(len(*u)), " users") }

func (u *tacacsUserList) Set(s string) error {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return fmt.Errorf("expected name:pass[:privlvl] got %q", s)
	}
	user := tacacsMockUser{name: parts[0], pass: parts[1], privLvl: 15}
	if len(parts) == 3 {
		n, err := strconv.ParseUint(parts[2], 10, 8)
		if err != nil || n > 15 {
			return fmt.Errorf("invalid priv-lvl %q: must be 0-15", parts[2])
		}
		user.privLvl = uint8(n) //nolint:gosec // bounded above
	}
	*u = append(*u, user)
	return nil
}

var acctCounter atomic.Uint64

var connCounter atomic.Uint64

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return textbuf.Join(*s, ",") }

func (s *stringSliceFlag) Set(v string) error { *s = append(*s, v); return nil }

// authorPrefixFlag holds the username=command-prefix values of --author-allow-prefix.
type authorPrefixFlag []string

func (f *authorPrefixFlag) String() string { return textbuf.Join(*f, ",") }

// Set refuses a value that would allow every command, or that no command can match.
func (f *authorPrefixFlag) Set(v string) error {
	user, prefix, ok := strings.Cut(v, "=")
	if !ok {
		return fmt.Errorf("expected username=command-prefix, got %q", v)
	}
	if user == "" {
		return fmt.Errorf("no username before = in %q", v)
	}
	if prefix == "" {
		return fmt.Errorf("no command after = in %q: it would allow every command", v)
	}
	if prefix != strings.TrimSpace(prefix) {
		return fmt.Errorf("command prefix %q starts or ends with a space: write whole words only", prefix)
	}
	*f = append(*f, v)
	return nil
}

// authorPolicy is what the mock answers to an AUTHOR request, beside its --user
// list. A deny rule wins over every grant.
type authorPolicy struct {
	deny        []string // A substring of the command.
	allow       []string // username=command, the whole command.
	allowPrefix []string // username=command-prefix, the first words of the command.
}

// grants reports whether an allow rule names user and command. A prefix ends at the
// end of a word, so "session 1" does not allow "session 12".
func (p authorPolicy) grants(user, command string) bool {
	if slices.Contains(p.allow, user+"="+command) {
		return true
	}
	return slices.ContainsFunc(p.allowPrefix, func(rule string) bool {
		allowedUser, prefix, _ := strings.Cut(rule, "=")
		if allowedUser != user {
			return false
		}
		rest, ok := strings.CutPrefix(command, prefix)
		if !ok {
			return false
		}
		return rest == "" || rest[0] == ' '
	})
}

func Run(args []string) int {
	var (
		listenHost    string
		port          int
		key           string
		users         tacacsUserList
		addrOut       string
		logAll        bool
		authorDeny    stringSliceFlag
		authorAllow   stringSliceFlag
		authorPrefix  authorPrefixFlag
		authenFailMsg string
	)

	fs := flag.NewFlagSet("le mock tacacs", flag.ContinueOnError)
	fs.StringVar(&listenHost, "listen", "127.0.0.1", "TCP listen IP address (IPv4 or IPv6)")
	fs.IntVar(&port, "port", 0, "TCP listen port (0 = auto)")
	fs.StringVar(&key, "key", "", "TACACS+ shared secret (required)")
	fs.Var(&users, "user", "credential: name:pass[:privlvl] (repeatable, priv-lvl default 15)")
	fs.StringVar(&addrOut, "addr-file", "", "write listening host:port to this file")
	fs.BoolVar(&logAll, "log-packets", true, "log every received packet to stderr")
	fs.Var(&authorDeny, "author-deny", "deny AUTHOR REQUEST when cmd contains this substring (repeatable)")
	fs.Var(&authorAllow, "author-allow", "allow an exact AUTHOR username=command pair without granting authentication (repeatable; deny rules still apply)")
	fs.Var(&authorPrefix, "author-allow-prefix", "allow AUTHOR when the username matches and the command starts with these whole words: username=command-prefix, without granting authentication (repeatable; deny rules still apply)")
	fs.StringVar(&authenFailMsg, "authen-fail-msg", "", "server message sent with AUTHEN FAIL replies (default: mock-reply)")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: le mock tacacs [flags]\n\nMock TACACS+ server for AAA testing.\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := commandflag.Parse(fs, args); err != nil {
		return err.ExitCode()
	}
	if key == "" {
		fmt.Fprintf(os.Stderr, "error: --key is required\n")
		return 1
	}
	if len(users) == 0 {
		fmt.Fprintf(os.Stderr, "error: at least one --user is required\n")
		return 1
	}
	if len(authenFailMsg) > 0xFFFF {
		var tb textbuf.Buffer
		_ = tb.Str("error: --authen-fail-msg exceeds 65535 bytes\n").StdErr() //nolint:errcheck // best-effort CLI diagnostic
		return 1
	}

	lc := &net.ListenConfig{}
	ln, err := lc.Listen(context.Background(), "tcp", net.JoinHostPort(listenHost, strconv.Itoa(port)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: listen: %v\n", err)
		return 1
	}
	defer func() { _ = ln.Close() }()

	addr := ln.Addr().String()
	fmt.Fprintf(os.Stderr, "le mock tacacs: listening on %s\n", addr)
	if addrOut != "" {
		if err := os.WriteFile(addrOut, []byte(addr), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "error: write addr-file: %v\n", err)
			return 1
		}
	}

	policy := authorPolicy{deny: authorDeny, allow: authorAllow, allowPrefix: authorPrefix}
	keyBytes := []byte(key)
	for {
		conn, err := ln.Accept()
		if err != nil {
			return 0
		}
		n := connCounter.Add(1)
		remember(Record{Kind: KindConnection, Ordinal: n, Remote: conn.RemoteAddr().String()}, logAll)
		go tacacsMockHandle(conn, keyBytes, users, policy, authenFailMsg, logAll)
	}
}

func tacacsMockHandle(conn net.Conn, key []byte, users tacacsUserList, policy authorPolicy, authenFailMsg string, logPackets bool) {
	defer func() { _ = conn.Close() }()

	singleConnect := false
	for i := 0; ; i++ {
		hdrBuf := make([]byte, 12)
		if _, err := io.ReadFull(conn, hdrBuf); err != nil {
			return
		}
		hdr, err := tacacs.UnmarshalPacketHeader(hdrBuf)
		if err != nil {
			return
		}

		if hdr.Length > 65535 {
			fmt.Fprintf(os.Stderr, "tacacs-mock: rejecting oversized body length %d\n", hdr.Length)
			return
		}
		body := make([]byte, hdr.Length)
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		tacacs.Encrypt(body, hdr.SessionID, key, hdr.Version, hdr.SeqNo)

		replyFlags := uint8(0)
		if i == 0 && hdr.Flags&tacacs.FlagSingleConnect != 0 {
			singleConnect = true
			replyFlags |= tacacs.FlagSingleConnect
			remember(Record{Kind: KindSingleConnect, Remote: conn.RemoteAddr().String()}, logPackets)
		}

		switch hdr.Type {
		case 0x01:
			tacacsMockReplyAuthen(conn, hdr, body, key, users, authenFailMsg, replyFlags, logPackets)
		case 0x02:
			tacacsMockReplyAuthor(conn, hdr, body, key, users, policy, replyFlags, logPackets)
		case 0x03:
			tacacsMockReplyAcct(conn, hdr, body, key, replyFlags, logPackets)
		default:
			fmt.Fprintf(os.Stderr, "tacacs-mock: unknown packet type 0x%02x\n", hdr.Type)
			return
		}

		if !singleConnect {
			return
		}
	}
}

func parseAuthenStart(body []byte) (user, data string) {
	if len(body) < 8 {
		return "", ""
	}
	userLen := int(body[4])
	portLen := int(body[5])
	remLen := int(body[6])
	dataLen := int(body[7])
	off := 8
	if off+userLen+portLen+remLen+dataLen > len(body) {
		return "", ""
	}
	user = string(body[off : off+userLen])
	off += userLen + portLen + remLen
	data = string(body[off : off+dataLen])
	return user, data
}

func tacacsMockReplyAuthen(conn net.Conn, hdr tacacs.PacketHeader, body, key []byte, users tacacsUserList, authenFailMsg string, replyFlags uint8, logPackets bool) {
	user, data := parseAuthenStart(body)
	if logPackets {
		fmt.Fprintf(os.Stderr, "tacacs-mock: AUTHEN user=%q data-len=%d\n", user, len(data))
	}

	var status uint8 = 0x02
	for _, u := range users {
		if u.name == user && u.pass == data {
			status = 0x01
			break
		}
	}

	msg := "mock-reply"
	if status != 0x01 && authenFailMsg != "" {
		msg = authenFailMsg
	}
	if len(msg) > 0xFFFF {
		msg = msg[:0xFFFF]
	}
	// PAP authenticates credentials; privilege is returned only by session
	// authorization (RFC 8907 Sections 5.4.2.2 and 9).
	reply := make([]byte, 6+len(msg))
	reply[0] = status
	reply[1] = 0x00
	binary.BigEndian.PutUint16(reply[2:4], uint16(len(msg))) //nolint:gosec // bounded above
	copy(reply[6:], msg)

	tacacsMockSendReply(conn, hdr, reply, key, replyFlags)
	remember(Record{Kind: KindAuthen, User: user, Status: status, Pass: status == 0x01}, logPackets)
}

func tacacsMockReplyAuthor(conn net.Conn, hdr tacacs.PacketHeader, body, key []byte, users tacacsUserList, policy authorPolicy, replyFlags uint8, logPackets bool) {
	user, cmd, valid := parseAuthorRequest(body)
	status := uint8(tacacs.AuthorStatusFail)
	var privilege string
	if valid {
		for _, configured := range users {
			if configured.name != user {
				continue
			}
			status = tacacs.AuthorStatusPassAdd
			if cmd == "" {
				privilege = "priv-lvl=" + strconv.Itoa(int(configured.privLvl))
			}
			break
		}
		if policy.grants(user, cmd) {
			status = tacacs.AuthorStatusPassAdd
		}
	}
	for _, deny := range policy.deny {
		if deny != "" && strings.Contains(cmd, deny) {
			status = tacacs.AuthorStatusFail
			privilege = ""
			break
		}
	}

	// RFC 8907 Section 6.2: status[0], arg_cnt[1], message/data lengths[2:6],
	// then AV lengths and AV bytes. Only shell session policy assigns a level.
	reply := []byte{status, 0x00, 0x00, 0x00, 0x00, 0x00}
	if privilege != "" {
		reply[1] = 1
		reply = append(reply, uint8(len(privilege)))
		reply = append(reply, privilege...)
	}
	tacacsMockSendReply(conn, hdr, reply, key, replyFlags)
	remember(Record{
		Kind: KindAuthor, Command: cmd, User: user, Privilege: privilege,
		Pass: status == tacacs.AuthorStatusPassAdd,
	}, logPackets)
}

func parseAuthorRequest(body []byte) (string, string, bool) {
	if len(body) < 8 {
		return "", "", false
	}
	userLen := int(body[4])
	portLen := int(body[5])
	remLen := int(body[6])
	argCount := int(body[7])
	off := 8 + argCount
	if off+userLen+portLen+remLen > len(body) {
		return "", "", false
	}
	user := string(body[off : off+userLen])
	off += userLen + portLen + remLen
	var cmd string
	var cmdArgs []string
	serviceSeen, commandSeen := false, false
	for i := range argCount {
		argLen := int(body[8+i])
		if off+argLen > len(body) {
			return "", "", false
		}
		arg := string(body[off : off+argLen])
		off += argLen
		switch {
		case arg == "service=shell":
			serviceSeen = true
		case strings.HasPrefix(arg, "cmd="):
			cmd = arg[4:]
			commandSeen = true
		case strings.HasPrefix(arg, "cmd-arg="):
			cmdArgs = append(cmdArgs, arg[8:])
		default:
			return "", "", false
		}
	}
	if !serviceSeen || !commandSeen || off != len(body) {
		return "", "", false
	}
	if len(cmdArgs) == 0 {
		return user, cmd, true
	}
	if cmd == "" {
		return "", "", false
	}
	var tb textbuf.Buffer
	return user, tb.Str(cmd).Byte(' ').Join(cmdArgs, " ").String(), true
}

func tacacsMockReplyAcct(conn net.Conn, hdr tacacs.PacketHeader, body, key []byte, replyFlags uint8, logPackets bool) {
	n := acctCounter.Add(1)
	var flags uint8
	if len(body) > 0 {
		flags = body[0]
	}
	kind := KindAcctOther
	switch {
	case flags&0x02 != 0:
		kind = KindAcctStart
	case flags&0x04 != 0:
		kind = KindAcctStop
	case flags&0x08 != 0:
		kind = KindAcctWatchdog
	}
	command, commandSent := parseAcctCommand(body)
	remember(Record{Kind: kind, Seq: hdr.SeqNo, Ordinal: n, User: parseAcctUser(body), Command: command, CommandSent: commandSent}, logPackets)

	reply := []byte{0x00, 0x00, 0x00, 0x00, 0x01}
	tacacsMockSendReply(conn, hdr, reply, key, replyFlags)
}

// parseAcctUser answers the user an accounting REQUEST names, or "" for a body
// that does not parse. parseAcctCommand has the layout of the body.
func parseAcctUser(body []byte) string {
	if len(body) < 9 {
		return ""
	}
	start := 9 + int(body[8])
	end := start + int(body[5])
	if end > len(body) {
		return ""
	}
	return string(body[start:end])
}

// parseAcctCommand answers the command an accounting REQUEST records: its cmd
// argument and each cmd-arg after it, joined by spaces, as parseAuthorRequest
// joins them. commandSent is false when the body carries no cmd argument or
// does not parse, so a .ci can tell "no command recorded" from the empty one.
//
// RFC 8907 Section 7.1 body: flags[0] authen_method[1] priv_lvl[2]
// authen_type[3] authen_service[4] user_len[5] port_len[6] rem_addr_len[7]
// arg_cnt[8], then arg_cnt length bytes, then user, port, rem_addr and the
// arguments. The accounting arguments (task_id, start_time, stop_time and
// Ze's truncation pair) precede cmd and are skipped. The loop is bounded by
// arg_cnt, one byte, and every length is checked against the body first.
func parseAcctCommand(body []byte) (command string, commandSent bool) {
	if len(body) < 9 {
		return "", false
	}
	argCount := int(body[8])
	off := 9 + argCount
	if off > len(body) {
		return "", false
	}
	off += int(body[5]) + int(body[6]) + int(body[7])
	var cmdArgs []string
	for i := range argCount {
		argLen := int(body[9+i])
		if off+argLen > len(body) {
			return "", false
		}
		arg := string(body[off : off+argLen])
		off += argLen
		switch {
		case strings.HasPrefix(arg, "cmd="):
			command = arg[4:]
			commandSent = true
		case strings.HasPrefix(arg, "cmd-arg="):
			cmdArgs = append(cmdArgs, arg[8:])
		}
	}
	if !commandSent {
		return "", false
	}
	if len(cmdArgs) == 0 {
		return command, true
	}
	var tb textbuf.Buffer
	return tb.Str(command).Byte(' ').Join(cmdArgs, " ").String(), true
}

func tacacsMockSendReply(conn net.Conn, hdr tacacs.PacketHeader, body, key []byte, replyFlags uint8) {
	replyHdr := tacacs.PacketHeader{
		Version:   hdr.Version,
		Type:      hdr.Type,
		SeqNo:     hdr.SeqNo + 1,
		Flags:     replyFlags,
		SessionID: hdr.SessionID,
		Length:    uint32(len(body)),
	}
	wire := replyHdr.MarshalBinary()
	encrypted := make([]byte, len(body))
	copy(encrypted, body)
	tacacs.Encrypt(encrypted, replyHdr.SessionID, key, replyHdr.Version, replyHdr.SeqNo)
	wire = append(wire, encrypted...)
	if _, err := conn.Write(wire); err != nil {
		return
	}
}
