package fixture

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func bfdEnvelopeList03(cmd, key string, value any) ([]any, error) {
	envelope, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected object envelope, got %T", cmd, value)
	}
	items, ok := envelope[key].([]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected %q list in envelope, got %T", cmd, key, envelope[key])
	}
	return items, nil
}

func bfdEchoConfig03(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the wire")
	}
	value, err := done03(ctx, p, "show bfd profile | limit name fast-echo")
	if err != nil {
		return err
	}
	profile, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("profile name: %v", value)
	}
	if profile[fieldName] != "fast-echo" {
		return fmt.Errorf("profile name: %v", value)
	}
	value, err = done03(ctx, p, "show bfd | limit address 203.0.113.9")
	if err != nil {
		return err
	}
	sessions, err := bfdEnvelopeList03("show bfd | limit address 203.0.113.9", "sessions", value)
	if err != nil {
		return err
	}
	if len(sessions) != 1 {
		return fmt.Errorf("session payload count: %d (%v)", len(sessions), value)
	}
	session, ok := sessions[0].(map[string]any)
	if !ok || session["peer"] != addrTestNet3Nine || session["mode"] != "single-hop" || session["profile"] != "fast-echo" {
		return fmt.Errorf("session payload: %v", value)
	}
	return nil
}

func bfdJSONShow03(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the wire")
	}
	var status string
	var raw json.RawMessage
	var dispatchErr error
	if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
		status, dispatchErr = Dispatch(ctx, p, "show bfd", &raw)
		return dispatchErr == nil && status == statusDone
	}) {
		if dispatchErr != nil {
			return dispatchErr
		}
		return fmt.Errorf("show bfd: status=%s data=%s", status, raw)
	}
	if len(raw) == 0 {
		return fmt.Errorf("show bfd: empty data")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("show bfd: invalid JSON: %w", err)
	}
	sessions, err := bfdEnvelopeList03("show bfd", "sessions", value)
	if err != nil {
		return err
	}
	if len(sessions) < 1 {
		return fmt.Errorf("show bfd: expected at least 1 session")
	}
	for _, raw := range sessions {
		session, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("show bfd: element is %T, not object", raw)
		}
		for _, key := range []string{fieldPeer, fieldState, fieldMode, "local-discriminator"} {
			if _, exists := session[key]; !exists {
				return fmt.Errorf("show bfd: missing field %s in %v", key, session["peer"])
			}
		}
	}
	return nil
}

// bfdMetrics03 reads the endpoint alone. Nothing here enters `show bfd`, so the
// gauge has its value only if the plugin pushes it when the session is made.
func bfdMetrics03(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the BGP peer")
	}
	const sample = `ze_bfd_sessions{mode="single-hop",network_instance="default",state="down"} 1`
	if _, err := pollHTTP03(ctx, "http://127.0.0.1:19273/metrics", 20, func(body string) bool {
		return strings.Contains(body, sample+"\n")
	}); err != nil {
		return fmt.Errorf("the scrape never had %s: %w", sample, err)
	}
	return nil
}

func bfdProfileShow03(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the wire")
	}
	value, err := donePoll03(ctx, p, "show bfd profile")
	if err != nil {
		return err
	}
	profiles, err := bfdEnvelopeList03("show bfd profile", "profiles", value)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for _, raw := range profiles {
		if profile, ok := raw.(map[string]any); ok {
			if name, ok := profile[fieldName].(string); ok {
				names[name] = true
			}
		}
	}
	for _, want := range []string{profileFast, "slow"} {
		if !names[want] {
			return fmt.Errorf("missing profile %s", want)
		}
	}
	value, err = done03(ctx, p, "show bfd profile | limit name fast")
	if err != nil {
		return err
	}
	fast, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("fast profile: %v", value)
	}
	if fast[fieldName] != profileFast {
		return fmt.Errorf("fast profile: %v", value)
	}
	if number03(fast["desired-min-tx-us"]) != 50000 {
		return fmt.Errorf("fast profile: %v", value)
	}
	status, _, err := dispatchAny03(ctx, p, "show bfd profile | limit name nope")
	if err != nil {
		return err
	}
	if status != statusError {
		return fmt.Errorf("unknown profile status: %s", status)
	}
	return nil
}

func bfdSessionShow03(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the wire")
	}
	value, err := donePoll03(ctx, p, "show bfd | limit address 203.0.113.9")
	if err != nil {
		return err
	}
	sessions, err := bfdEnvelopeList03("show bfd | limit address 203.0.113.9", "sessions", value)
	if err != nil {
		return err
	}
	if len(sessions) != 1 {
		return fmt.Errorf("known peer count: %d (%v)", len(sessions), value)
	}
	detail, ok := sessions[0].(map[string]any)
	if !ok || detail["peer"] != addrTestNet3Nine || detail["mode"] != "single-hop" {
		return fmt.Errorf("known peer payload: %v", value)
	}
	status, value, err := dispatchAny03(ctx, p, "show bfd | limit address 198.51.100.200")
	if err != nil {
		return err
	}
	if status != statusError || !strings.Contains(fmt.Sprint(value), "no session for peer") {
		return fmt.Errorf("unknown peer: status=%s data=%v", status, value)
	}
	return nil
}

func bfdSessionsShow03(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the wire")
	}
	value, err := donePoll03(ctx, p, "show bfd")
	if err != nil {
		return err
	}
	sessions, err := bfdEnvelopeList03("show bfd", "sessions", value)
	if err != nil {
		return err
	}
	peers := map[string]bool{}
	for _, raw := range sessions {
		session, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		peer, _ := session["peer"].(string)
		peers[peer] = true
		for _, key := range []string{fieldMode, fieldState, "network-instance", "local-discriminator"} {
			if _, exists := session[key]; !exists {
				return fmt.Errorf("show bfd: missing field %s in %s", key, peer)
			}
		}
		if session["profile"] != profileFast {
			return fmt.Errorf("show bfd: profile=%v want fast (%s)", session["profile"], peer)
		}
	}
	for _, peer := range []string{addrTestNet3Nine, "198.51.100.9"} {
		if !peers[peer] {
			return fmt.Errorf("show bfd: missing peer %s", peer)
		}
	}
	return nil
}

const bfdConfigLoadConfig03 = `environment {
}

bfd {
	enabled true;
	profile fast {
		detect-multiplier 3
		desired-min-tx 50000
		required-min-rx 50000
	}
}
`

const bfdEchoMultiHopConfig03 = `environment {
}

bfd {
	enabled true;
	profile echo-profile {
		detect-multiplier 3
		desired-min-tx 100000
		required-min-rx 100000
		echo {
			desired-min-echo-tx 50000
		}
	}
	multi-hop-session 198.51.100.9 {
		local 203.0.113.8
		profile echo-profile
	}
}
`

const bfdIPv6Config03 = `environment {
}

bfd {
	enabled true;
	bind-v6 true;
	profile fast {
		detect-multiplier 3
		desired-min-tx 100000
		required-min-rx 100000
	}
	single-hop-session 2001:db8::9 {
		profile fast
	}
}
`

const bfdStage2Config03 = `environment {
}

bfd {
	enabled true;
	profile fast {
		detect-multiplier 3
		desired-min-tx 50000
		required-min-rx 50000
	}
	single-hop-session 203.0.113.9 {
		profile fast
	}
	multi-hop-session 198.51.100.9 {
		local 203.0.113.8
		min-ttl 250
		profile fast
	}
}
`

func bfdConfigLoad03(ctx context.Context, _ []string) error {
	return runZeUntilLogs03(ctx, bfdConfigLoadConfig03, []string{logBFDStarting, logBFDConfigured, logBFDRunning, "subsystem=bfd"}, map[string]string{envLogBFD: logLevelDebug})
}

func bfdEchoMultiHopReject03(ctx context.Context, _ []string) error {
	return runZeUntilLogsRejecting03(ctx, bfdEchoMultiHopConfig03,
		[]string{"forbids the Echo function over multiple hops"}, nil, 8*time.Second,
		map[string]string{envLogBFD: logLevelDebug, "ze.bfd.test-parallel": valueTrue})
}

func bfdIPv6DualBind03(ctx context.Context, _ []string) error {
	return runZeUntilLogsRejecting03(ctx, bfdIPv6Config03,
		[]string{logBFDStarting, logBFDPinnedSessionCreated, "ipv6=true", logBFDRunning},
		nil, 8*time.Second,
		map[string]string{envLogBFD: logLevelDebug, "ze.bfd.test-parallel": valueTrue})
}

func bfdTransportStage203(ctx context.Context, _ []string) error {
	return runZeUntilLogs03(ctx, bfdStage2Config03, []string{logBFDStarting, logBFDConfigured, "bfd loop started", logBFDPinnedSessionCreated, "mode=single-hop", "mode=multi-hop"}, map[string]string{envLogBFD: logLevelDebug})
}

func runZeUntilLogs03(ctx context.Context, config string, required []string, extraEnv map[string]string) error {
	return runZeUntilLogsRejecting03(ctx, config, required, nil, 10*time.Second, extraEnv)
}

func runZeUntilLogsRejecting03(ctx context.Context, config string, required, forbidden []string, wait time.Duration, extraEnv map[string]string) error {
	cmd := exec.CommandContext(ctx, "ze", "-")
	cmd.Stdin = strings.NewReader(config)
	cmd.Stdout = os.Stdout
	// Wait must not close the reader while the scanner drains shutdown logs.
	// Passing our own pipe leaves its read lifetime with this fixture.
	stderr, stderrWriter, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stderr.Close() //nolint:errcheck // the read end is drained; the run result carries the useful error
	cmd.Stderr = stderrWriter
	cmd.Env = os.Environ()
	for key, value := range extraEnv {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	if err := cmd.Start(); err != nil {
		_ = stderrWriter.Close()
		return err
	}
	// Only the child may keep the write end open after Start. Otherwise its
	// exit would never deliver EOF to the scanner.
	if err := stderrWriter.Close(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("close parent ze stderr writer: %w", err)
	}
	seen := make(map[string]bool, len(required))
	rejected := make(map[string]bool, len(forbidden))
	matched := make(chan struct{})
	scanDone := make(chan error, 1)
	var matchedOnce sync.Once
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			fmt.Fprintln(os.Stderr, line)
			for _, needle := range required {
				if strings.Contains(line, needle) {
					seen[needle] = true
				}
			}
			for _, needle := range forbidden {
				if strings.Contains(line, needle) {
					rejected[needle] = true
				}
			}
			if len(seen) == len(required) {
				matchedOnce.Do(func() { close(matched) })
			}
		}
		scanDone <- scanner.Err()
	}()
	deadline := time.NewTimer(wait)
	scanned := false
	var scanErr error
	select {
	case <-matched:
	case scanErr = <-scanDone:
		scanned = true
	case <-ctx.Done():
	case <-deadline.C:
	}
	if !deadline.Stop() {
		select {
		case <-deadline.C:
		default:
		}
	}
	if cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	select {
	case <-waitDone: //nolint:errcheck // This stops the daemon; only its exit matters.
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-waitDone //nolint:errcheck // This stops the daemon; only its exit matters.
	}
	if !scanned {
		drain := time.NewTimer(3 * time.Second)
		defer drain.Stop()
		select {
		case scanErr = <-scanDone:
		case <-drain.C:
			_ = stderr.Close()
			<-scanDone //nolint:errcheck // The missed drain is the error returned.
			return errors.New("ze stderr did not drain after process exit")
		}
	}
	if scanErr != nil {
		return fmt.Errorf("read ze stderr: %w", scanErr)
	}
	missing := make([]string, 0)
	for _, needle := range required {
		if !seen[needle] {
			missing = append(missing, needle)
		}
	}
	if len(missing) != 0 {
		return fmt.Errorf("missing required log patterns: %s", strings.Join(missing, ", "))
	}
	for _, needle := range forbidden {
		if rejected[needle] {
			return fmt.Errorf("configuration rejected: %s", needle)
		}
	}
	return nil
}

func bfdEchoHandshake03(ctx context.Context, p *sdk.Plugin, port string) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the BGP peer")
	}
	if _, err := done03(ctx, p, "show bfd"); err != nil {
		return err
	}
	body, err := pollHTTP03(ctx, "http://127.0.0.1:"+port+"/metrics", 40, func(body string) bool {
		return positiveMetric03(body, "ze_bfd_echo_tx_packets_total") && strings.Contains(body, "ze_bfd_echo_rtt_us_bucket")
	})
	if err != nil {
		return err
	}
	if !strings.Contains(body, "ze_bfd_echo_tx_packets_total") {
		return fmt.Errorf("missing ze_bfd_echo_tx_packets_total in scrape")
	}
	if !positiveMetric03(body, "ze_bfd_echo_tx_packets_total") {
		return fmt.Errorf("ze_bfd_echo_tx_packets_total is zero")
	}
	if !strings.Contains(body, "ze_bfd_echo_rtt_us_bucket") {
		return fmt.Errorf("ze_bfd_echo_rtt_us histogram has no buckets")
	}
	return nil
}

func positiveMetric03(body, name string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "#") || !strings.HasPrefix(line, name) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			value, err := strconv.ParseFloat(fields[1], 64)
			if err == nil && value > 0 {
				return true
			}
		}
	}
	return false
}

func bfdEchoPeer03(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments %q", args)
	}
	control, err := listenBFDUDP03("127.0.0.2:3784")
	if err != nil {
		return fmt.Errorf("listen control: %w", err)
	}
	defer control.Close() //nolint:errcheck // fixture teardown
	echo, err := listenBFDUDP03("127.0.0.2:3785")
	if err != nil {
		return fmt.Errorf("listen echo: %w", err)
	}
	defer echo.Close() //nolint:errcheck // fixture teardown
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		bfdControlLoop03(ctx, control)
	}()
	go func() {
		defer wg.Done()
		bfdEchoLoop03(ctx, echo)
	}()
	<-ctx.Done()
	_ = control.Close()
	_ = echo.Close()
	wg.Wait()
	return nil
}

func listenBFDUDP03(address string) (*net.UDPConn, error) {
	listen := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var controlErr error
		if err := raw.Control(func(fd uintptr) {
			if err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1); err != nil {
				controlErr = err
				return
			}
			controlErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_TTL, 255)
		}); err != nil {
			return err
		}
		return controlErr
	}}
	packet, err := listen.ListenPacket(context.Background(), "udp4", address)
	if err != nil {
		return nil, err
	}
	conn, ok := packet.(*net.UDPConn)
	if !ok {
		packet.Close() //nolint:errcheck // fixture teardown
		return nil, fmt.Errorf("unexpected packet connection %T", packet)
	}
	return conn, nil
}

func bfdControlLoop03(ctx context.Context, conn *net.UDPConn) {
	buffer := make([]byte, 256)
	state := byte(1)
	for ctx.Err() == nil {
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, address, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
				continue
			}
			return
		}
		if n < 24 {
			continue
		}
		remoteState := (buffer[1] >> 6) & 3
		remoteDiscriminator := binary.BigEndian.Uint32(buffer[4:8])
		switch remoteState {
		case 1:
			if state == 1 {
				state = 2
			}
		case 2:
			if state == 2 || state == 3 {
				state = 3
			}
		case 3:
			if state == 2 {
				state = 3
			}
		}
		packet := make([]byte, 24)
		packet[0] = 1 << 5
		packet[1] = state << 6
		packet[2] = 3
		packet[3] = 24
		binary.BigEndian.PutUint32(packet[4:8], 0xdead0001)
		binary.BigEndian.PutUint32(packet[8:12], remoteDiscriminator)
		binary.BigEndian.PutUint32(packet[12:16], 500000)
		binary.BigEndian.PutUint32(packet[16:20], 500000)
		binary.BigEndian.PutUint32(packet[20:24], 500000)
		_, _ = conn.WriteToUDP(packet, address)
	}
}

func bfdEchoLoop03(ctx context.Context, conn *net.UDPConn) {
	buffer := make([]byte, 256)
	for ctx.Err() == nil {
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, address, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
				continue
			}
			return
		}
		_, _ = conn.WriteToUDP(buffer[:n], address)
	}
}
