package pppoe

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// accelCHAPTrace uses accel-ppp 1.14.0's verbose PPP packet spelling,
// including the general log's timestamp and interface prefix.
const accelCHAPTrace = `[2026-10-23 10:00:00]:  info: ppp0: send [LCP ConfReq id=1 <auth CHAP-md5> <magic 12345678>]
[2026-10-23 10:00:00]:  info: ppp0: recv [LCP ConfAck id=1 <auth CHAP-md5> <magic 12345678>]
[2026-10-23 10:00:00]:  info: ppp0: send [CHAP Challenge id=1 <123456789abcdef> name="accel-ppp"]
[2026-10-23 10:00:00]:  info: ppp0: recv [CHAP Response id=1 <fedcba987654321>, name="alice"]
[2026-10-23 10:00:00]:  info: ppp0: send [CHAP Success id=1 "Authentication succeeded"]
`

type fakeLab struct {
	execFn        func(string, []string) (interoplab.CommandResult, error)
	detachedFn    func(string, []string) error
	queryFn       func(string, []string) (string, error)
	logsFn        func(string, int) (interoplab.LogResult, error)
	stopFn        func(string, int) error
	detachedCalls [][]string
	execCalls     [][]string
	queryCalls    [][]string
	stopPeer      string
	stopGrace     int
}

func (f *fakeLab) Exec(
	_ context.Context,
	peer string,
	argv []string,
	_ []interoplab.EnvironmentVariable,
) (interoplab.CommandResult, error) {
	f.execCalls = append(f.execCalls, append([]string{peer}, argv...))
	if f.execFn == nil {
		return interoplab.CommandResult{}, errors.New("unexpected Exec")
	}
	return f.execFn(peer, argv)
}

func (f *fakeLab) ExecDetached(
	_ context.Context,
	peer string,
	argv []string,
	_ []interoplab.EnvironmentVariable,
) error {
	f.detachedCalls = append(f.detachedCalls, append([]string{peer}, argv...))
	if f.detachedFn == nil {
		return errors.New("unexpected ExecDetached")
	}
	return f.detachedFn(peer, argv)
}

func (f *fakeLab) Query(
	_ context.Context,
	peer string,
	argv []string,
	_ []interoplab.EnvironmentVariable,
) (string, error) {
	f.queryCalls = append(f.queryCalls, append([]string{peer}, argv...))
	if f.queryFn == nil {
		return "", errors.New("unexpected Query")
	}
	return f.queryFn(peer, argv)
}

func (f *fakeLab) Logs(
	_ context.Context,
	peer string,
	lines int,
) (interoplab.LogResult, error) {
	if f.logsFn == nil {
		return interoplab.LogResult{Available: true}, nil
	}
	return f.logsFn(peer, lines)
}

func (f *fakeLab) PeerPID(context.Context, string) (int, error) {
	return 0, errors.New("unexpected PeerPID")
}

func (f *fakeLab) PeerImage(context.Context, string) (string, error) {
	return "", errors.New("fake lab observes no peer image")
}

func (f *fakeLab) Pause(context.Context, string) error {
	return errors.New("unexpected Pause")
}

func (f *fakeLab) Unpause(context.Context, string) error {
	return errors.New("unexpected Unpause")
}

func (f *fakeLab) Signal(context.Context, string, string) error {
	return errors.New("unexpected Signal")
}

func (f *fakeLab) Start(context.Context, string) error {
	return errors.New("unexpected Start")
}

func (f *fakeLab) Stop(_ context.Context, peer string, grace int) error {
	f.stopPeer = peer
	f.stopGrace = grace
	if f.stopFn == nil {
		return nil
	}
	return f.stopFn(peer, grace)
}

func TestZeClientScenarioProvesAccelAndDataplane(t *testing.T) {
	// VALIDATES: Ze completes CHAP/IPCP with accel-ppp, installs the point-to-point
	// address, forwards ICMP, and tears the accel-ppp session down on stop.
	// PREVENTS: A checker that accepts a local PPP interface without consulting
	// accel-ppp or exercising the data plane.
	stopped := false
	pinged := false
	lab := &fakeLab{}
	lab.execFn = func(peer string, argv []string) (interoplab.CommandResult, error) {
		command := strings.Join(argv, " ")
		switch command {
		case "ip -o link show type ppp":
			return interoplab.CommandResult{Stdout: "12: ppp0: <POINTOPOINT> mtu 1492\n"}, nil
		case "ip -o addr show dev ppp0":
			return interoplab.CommandResult{Stdout: "12: ppp0 inet 10.11.0.2 peer 10.11.0.1/32\n"}, nil
		case "ip -o route show 10.11.0.1":
			return interoplab.CommandResult{Stdout: "10.11.0.1 dev ppp0 scope link src 10.11.0.2\n"}, nil
		case "ping -c 3 -W 3 10.11.0.1":
			pinged = true
			return interoplab.CommandResult{ExitCode: 0}, nil
		case strings.Join(zeResolvConfArgv, " "):
			// 01-pppoe-chap-ipv4's accel-ppp.conf offers [dns] dns1=192.0.2.53
			// dns2=192.0.2.54 and its ze.conf sets no static name-server, so
			// Ze's resolv.conf holds the two IPCP-learned servers, primary first.
			if peer != zeImageName {
				return interoplab.CommandResult{}, errors.New("resolv.conf read from " + peer + ", want " + zeImageName)
			}
			return interoplab.CommandResult{Stdout: zeResolvConfPresent + zeLearnedResolvConf}, nil
		default:
			return interoplab.CommandResult{}, errors.New("unexpected command: " + peer + " " + command)
		}
	}
	showAsked := false
	lab.queryFn = func(peer string, argv []string) (string, error) {
		if isShowPPPoEClientQuery(peer, argv) {
			if stopped {
				return "", errors.New("show interface pppoe-client asked after Ze stopped")
			}
			showAsked = true
			return zeShowPPPoEClientLearned, nil
		}
		if peer != accelImageName || strings.Join(argv, " ") != "accel-cmd show sessions" {
			return "", errors.New("unexpected query")
		}
		if stopped {
			return "ifname | username\n", nil
		}
		return "ifname | username\nppp0 | alice\n", nil
	}
	lab.logsFn = func(string, int) (interoplab.LogResult, error) {
		return interoplab.LogResult{Text: accelCHAPTrace, Available: true}, nil
	}
	lab.stopFn = func(peer string, grace int) error {
		stopped = true
		return nil
	}

	err := checkZeClient(context.Background(), &interoplab.CheckContext{Lab: lab})
	if err != nil {
		t.Fatalf("check Ze client scenario: %v", err)
	}
	if !showAsked {
		t.Fatal("checker never read dns-servers from show interface pppoe-client")
	}
	if !pinged {
		t.Fatal("checker never exercised the PPPoE dataplane ping")
	}
	if lab.stopPeer != zeImageName || lab.stopGrace != 5 {
		t.Fatalf("stop = (%q, %d), want (ze, 5)", lab.stopPeer, lab.stopGrace)
	}
	if len(lab.queryCalls) < 2 {
		t.Fatalf("accel session queries = %d, want active and gone", len(lab.queryCalls))
	}
}

// zeLearnedResolvConf is the resolv.conf Ze writes (resolv_linux.go) once
// its PPPoE client learned 01-pppoe-chap-ipv4's two IPCP servers.
const zeLearnedResolvConf = "# Generated by ze\nnameserver 192.0.2.53\nnameserver 192.0.2.54\n"

func TestZeClientScenarioRefusesUnlearnedResolvers(t *testing.T) {
	// VALIDATES: The Ze-client checker refuses a session whose resolv.conf does
	// not list exactly the two IPCP-learned servers, primary first, and stops
	// before the session proof.
	// PREVENTS: A checker that accepts a live PPP session while the learned DNS
	// servers never reached Ze's resolver file.
	// The PPP link and its address answer at once, so each case spends only
	// the context's short deadline waiting on the resolv.conf it refuses.
	tests := []struct {
		name   string
		result interoplab.CommandResult
	}{
		{"file absent", interoplab.CommandResult{Stdout: zeResolvConfAbsent}},
		{"no servers", interoplab.CommandResult{Stdout: zeResolvConfPresent + "# Generated by ze\n"}},
		{"secondary missing", interoplab.CommandResult{Stdout: zeResolvConfPresent + "# Generated by ze\nnameserver 192.0.2.53\n"}},
		{"order swapped", interoplab.CommandResult{Stdout: zeResolvConfPresent + "# Generated by ze\nnameserver 192.0.2.54\nnameserver 192.0.2.53\n"}},
		{"header missing", interoplab.CommandResult{Stdout: zeResolvConfPresent + "nameserver 192.0.2.53\nnameserver 192.0.2.54\n"}},
		{"extra server", interoplab.CommandResult{Stdout: zeResolvConfPresent + zeLearnedResolvConf + "nameserver 192.0.2.55\n"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			lab := &fakeLab{}
			lab.execFn = func(peer string, argv []string) (interoplab.CommandResult, error) {
				command := strings.Join(argv, " ")
				switch command {
				case "ip -o link show type ppp":
					return interoplab.CommandResult{Stdout: "12: ppp0: <POINTOPOINT> mtu 1492\n"}, nil
				case "ip -o addr show dev ppp0":
					return interoplab.CommandResult{Stdout: "12: ppp0 inet 10.11.0.2 peer 10.11.0.1/32\n"}, nil
				case strings.Join(zeResolvConfArgv, " "):
					return test.result, nil
				default:
					return interoplab.CommandResult{}, errors.New("unexpected command: " + peer + " " + command)
				}
			}
			lab.logsFn = func(string, int) (interoplab.LogResult, error) {
				return interoplab.LogResult{Text: accelCHAPTrace, Available: true}, nil
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			err := checkZeClient(ctx, &interoplab.CheckContext{Lab: lab})
			if err == nil {
				t.Fatalf("resolv.conf %q accepted, want the two learned servers", test.result.Stdout)
			}
			if !strings.Contains(err.Error(), "ze resolv.conf "+zeResolvConf) {
				t.Fatalf("error = %v, want the resolv.conf refusal", err)
			}
			if lab.stopPeer != "" {
				t.Fatalf("checker stopped %q after refusing resolv.conf, want no session proof", lab.stopPeer)
			}
		})
	}
}

func TestAccelCHAPEvidenceRequiresCompletedMD5Exchange(t *testing.T) {
	// VALIDATES: Actual CHAP-MD5 negotiation and a completed challenge/response
	// pass; PAP success or an incomplete CHAP exchange cannot satisfy the oracle.
	// PREVENTS: A live PPP/IPCP session standing in for measured CHAP authentication.
	pap := "recv [PAP AuthReq id=1 <alice>]\nsend [PAP AuthAck id=1 \"Authentication succeeded\"]"
	tests := []struct {
		name  string
		trace string
		want  string
	}{
		{"complete CHAP-MD5", accelCHAPTrace, ""},
		{"empty", "", "Configure-Request"},
		{"PAP success", pap, "PAP appeared"},
		{
			"CHAP offered then PAP succeeds",
			"send [LCP ConfReq id=1 <auth CHAP-md5>]\n" + pap,
			"PAP appeared",
		},
		{
			"wrong algorithm",
			strings.ReplaceAll(accelCHAPTrace, "<auth CHAP-md5>", "<auth MSCHAP-v2>"),
			"Configure-Request",
		},
		{
			"unacknowledged offer",
			strings.Replace(accelCHAPTrace, "recv [LCP ConfAck", "recv [LCP ConfNak", 1),
			"Configure-Ack",
		},
		{
			"no challenge",
			strings.Replace(accelCHAPTrace, "send [CHAP Challenge", "send [CHAP Failure", 1),
			"Challenge",
		},
		{
			"no response",
			strings.Replace(accelCHAPTrace, "recv [CHAP Response", "recv [CHAP Failure", 1),
			"Response",
		},
		{
			"wrong subscriber",
			strings.Replace(accelCHAPTrace, `name="alice"`, `name="bob"`, 1),
			"Response",
		},
		{
			"authentication rejected",
			strings.Replace(accelCHAPTrace, "send [CHAP Success", "send [CHAP Failure", 1),
			"Success",
		},
		{
			"success precedes exchange",
			"send [CHAP Success id=1 \"Authentication succeeded\"]\n" +
				strings.Replace(accelCHAPTrace, "send [CHAP Success", "send [CHAP Failure", 1),
			"Success",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := accelCHAPEvidence(test.trace)
			if test.want == "" {
				if err != nil {
					t.Fatalf("completed CHAP-MD5 exchange refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("incomplete or non-MD5 authentication accepted")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAccelSessionQueryRefusesEmptyOutput(t *testing.T) {
	// VALIDATES: An unread accel-ppp session table fails closed.
	// PREVENTS: Empty peer output being interpreted as zero sessions.
	lab := &fakeLab{queryFn: func(string, []string) (string, error) { return "", nil }}
	_, err := accelSessionCount(context.Background(), lab)
	if err == nil || !strings.Contains(err.Error(), "empty output") {
		t.Fatalf("empty accel query error = %v", err)
	}
}

func TestPreflightRefusesUnmeasuredOrMissingKernelState(t *testing.T) {
	// VALIDATES: The host probe proves both /dev/ppp and PPPoE kernel support.
	// PREVENTS: Empty probe output or one positive check being accepted as full proof.
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"empty", "", "/dev/ppp (the PPP device, module ppp_generic), PPPoE sockets (module pppoe)"},
		{"device only", "DEV_PPP=ok\nPPPOE=missing\n", "it lacks PPPoE sockets (module pppoe)."},
		{"module only", "DEV_PPP=missing\nPPPOE=ok\n", "it lacks /dev/ppp (the PPP device, module ppp_generic)."},
		{"both", "DEV_PPP=ok\nPPPOE=ok\n", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validatePreflightOutput(test.output)
			if test.want == "" {
				if err != nil {
					t.Fatalf("preflight error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("preflight error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAccessConcentratorFailureIncludesPPPDTrace(t *testing.T) {
	// VALIDATES: AC failures carry the negotiation trace redirected by pppd_dial.
	// PREVENTS: Docker logs alone hiding discovery, LCP, CHAP, and IPCP diagnostics.
	lab := &fakeLab{execFn: func(peer string, argv []string) (interoplab.CommandResult, error) {
		if peer != clientImageName ||
			strings.Join(argv, " ") != "sh -c cat /var/log/ppp/dial.log 2>/dev/null" {
			return interoplab.CommandResult{}, errors.New("unexpected diagnostic command")
		}
		return interoplab.CommandResult{Stdout: "rcvd [CHAP Failure id=3]\n"}, nil
	}}
	err := appendPPPDLog(context.Background(), lab, errors.New("auth failed"))
	if err == nil ||
		!strings.Contains(err.Error(), "auth failed") ||
		!strings.Contains(err.Error(), "rcvd [CHAP Failure id=3]") {
		t.Fatalf("diagnostic error = %v", err)
	}
}

func TestZeAccessConcentratorScenarioExercisesEveryStage(t *testing.T) {
	// VALIDATES: A real pppd-shaped trace proves discovery, bidirectional LCP,
	// CHAP success and refusal, IPCP, positive ICMP, PADT, and empty teardown state.
	// PREVENTS: A success-only AC check that never dials the wrong credential.
	goodLog := strings.Join([]string{
		"PADI",
		"PADO",
		"PADR",
		"PADS",
		"sent [LCP ConfReq id=1 <mru 1492> <magic 0x1111>]",
		"rcvd [LCP ConfAck id=1]",
		"rcvd [LCP ConfReq id=2 <mru 1492> <magic 0x2222> <auth chap MD5>]",
		"sent [LCP ConfAck id=2]",
		"rcvd [CHAP Challenge id=3]",
		"sent [CHAP Response id=3 name = \"alice\"]",
		"rcvd [CHAP Success id=3]",
		"rcvd [IPCP ConfAck id=4]",
	}, "\n")
	rejectedLog := strings.Join([]string{
		"PADO",
		"PADS",
		"rcvd [LCP ConfReq id=2 <auth chap MD5>]",
		"sent [LCP ConfAck id=2]",
		"rcvd [LCP ConfAck id=1]",
		"rcvd [CHAP Challenge id=3]",
		"rcvd [CHAP Failure id=3]",
	}, "\n")

	restCalls := 0
	logCalls := 0
	dials := 0
	pinged := false
	stopped := false
	lab := &fakeLab{}
	lab.logsFn = func(peer string, _ int) (interoplab.LogResult, error) {
		if peer == zeImageName {
			return interoplab.LogResult{Text: "PPPoE interface configured", Available: true}, nil
		}
		return interoplab.LogResult{Available: true}, nil
	}
	lab.detachedFn = func(peer string, argv []string) error {
		if peer != clientImageName || len(argv) != 3 || argv[0] != "sh" || argv[1] != "-c" {
			return errors.New("unexpected detached pppd command")
		}
		dials++
		stopped = dials == 2
		return nil
	}
	lab.execFn = func(peer string, argv []string) (interoplab.CommandResult, error) {
		command := strings.Join(argv, " ")
		switch command {
		case "sh -c rm -f /var/log/ppp/dial.log":
			return interoplab.CommandResult{}, nil
		case "ip -o link show type ppp":
			if dials == 1 && !stopped {
				return interoplab.CommandResult{Stdout: "9: ppp0: <POINTOPOINT>\n"}, nil
			}
			return interoplab.CommandResult{}, nil
		case "ip -o addr show dev ppp0":
			return interoplab.CommandResult{Stdout: "9: ppp0 inet 10.20.0.2 peer 10.20.0.1/32\n"}, nil
		case "ip -o route show 10.20.0.1":
			return interoplab.CommandResult{Stdout: "10.20.0.1 dev ppp0 scope link src 10.20.0.2\n"}, nil
		case "ping -c 3 -W 3 -I ppp0 10.20.0.1":
			pinged = true
			return interoplab.CommandResult{}, nil
		case "pkill -TERM -x pppd":
			stopped = true
			return interoplab.CommandResult{}, nil
		case "pgrep -x pppd":
			if stopped || dials == 2 {
				return interoplab.CommandResult{ExitCode: 1}, errors.New("exit 1")
			}
			return interoplab.CommandResult{}, nil
		case "sh -c cat /var/log/ppp/dial.log 2>/dev/null":
			return interoplab.CommandResult{Stdout: goodLog}, nil
		default:
			return interoplab.CommandResult{}, errors.New("unexpected command: " + peer + " " + command)
		}
	}
	lab.queryFn = func(peer string, argv []string) (string, error) {
		command := strings.Join(argv, " ")
		if peer == zeImageName && strings.HasPrefix(command, "curl ") {
			restCalls++
			if restCalls == 2 {
				return `{"status":"done","data":{"sessions":[{"sid":7,"service-name":"internet","interface":"eth0"}]}}`, nil
			}
			return `{"status":"done","data":{"sessions":[]}}`, nil
		}
		if peer == clientImageName && command == "sh -c cat /var/log/ppp/dial.log 2>/dev/null" {
			logCalls++
			switch logCalls {
			case 1:
				return goodLog, nil
			case 2:
				return goodLog + "\nSent PADT\n", nil
			default:
				return rejectedLog, nil
			}
		}
		return "", errors.New("unexpected query: " + peer + " " + command)
	}

	err := checkZeAccessConcentrator(
		context.Background(),
		&interoplab.CheckContext{Lab: lab},
	)
	if err != nil {
		t.Fatalf("check Ze access concentrator: %v", err)
	}
	if !pinged {
		t.Fatal("checker never exercised client-to-Ze ICMP")
	}
	if len(lab.detachedCalls) != 2 {
		t.Fatalf("pppd dials = %d, want success and refusal", len(lab.detachedCalls))
	}
	wantGood := "exec pppd plugin pppoe.so nic-eth0 user alice password s3cr3t noauth " +
		"refuse-pap refuse-eap refuse-mschap refuse-mschap-v2 noipdefault nodefaultroute " +
		"noaccomp nopcomp mtu 1492 mru 1492 lcp-echo-interval 10 lcp-echo-failure 5 " +
		"maxfail 1 nodetach debug rp_pppoe_service internet >/var/log/ppp/dial.log 2>&1"
	wantBad := strings.Replace(wantGood, "password s3cr3t", "password wrong-secret", 1)
	if got := lab.detachedCalls[0][3]; got != wantGood {
		t.Fatalf("good pppd argv shell = %q\nwant %q", got, wantGood)
	}
	if got := lab.detachedCalls[1][3]; got != wantBad {
		t.Fatalf("bad pppd argv shell = %q\nwant %q", got, wantBad)
	}
}

func TestRESTSessionQueryRefusesEmptyOutput(t *testing.T) {
	// VALIDATES: An unread Ze REST response fails closed.
	// PREVENTS: Empty peer output being interpreted as an empty session list.
	lab := &fakeLab{queryFn: func(string, []string) (string, error) { return "", nil }}
	_, err := zeSessions(context.Background(), lab)
	if err == nil || !strings.Contains(err.Error(), "empty output") {
		t.Fatalf("empty REST query error = %v", err)
	}
}

func TestScenarioPlansPreserveImagesConfigsAndArguments(t *testing.T) {
	// VALIDATES: The native suite builds the three reviewed images and mounts
	// the checked-in config files with the exact container argv.
	// PREVENTS: A native plan silently substituting a different peer or config.
	root := t.TempDir()
	suite := filepath.Join(root, suitePath)
	scenarioClient := filepath.Join(suite, "scenarios", "01-pppoe-chap-ipv4")
	scenarioAC := filepath.Join(suite, "scenarios", "02-ze-ac-pppd-client")
	for _, file := range []string{
		filepath.Join(scenarioClient, "accel-ppp.conf"),
		filepath.Join(scenarioClient, "chap-secrets"),
		filepath.Join(scenarioClient, "ze.conf"),
		filepath.Join(scenarioAC, "ze.conf"),
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(scenarioClient, "role"), []byte(roleZeClient+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarioAC, "role"), []byte(roleZeAC+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	source := interoplab.ScenarioSource{
		Name:      "01-pppoe-chap-ipv4",
		Directory: scenarioClient,
		Checker:   checkZeClient,
	}
	plan, err := scenarioPlan(source, "parity")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Network.Name != "ze-pppoe-parity" ||
		len(plan.Network.Candidates) != 1 ||
		plan.Network.Candidates[0].IPv4.String() != "172.30.0.0/24" {
		t.Fatalf("network plan = %#v", plan.Network)
	}
	wantContainers := []string{
		"ze-pppoe-ze-parity",
		"ze-pppoe-accel-parity",
		"ze-pppoe-client-parity",
	}
	if !reflect.DeepEqual(plan.Containers, wantContainers) {
		t.Fatalf("cleanup containers = %v, want %v", plan.Containers, wantContainers)
	}

	images := imageBuilds(root)
	wantTags := []string{zeImageTag, accelImageTag, clientImageTag}
	gotTags := []string{images[0].Tag, images[1].Tag, images[2].Tag}
	if !reflect.DeepEqual(gotTags, wantTags) {
		t.Fatalf("image tags = %v, want %v", gotTags, wantTags)
	}
	if images[0].Context != root || images[1].Context != suite || images[2].Context != suite {
		t.Fatalf("image contexts = %#v", images)
	}
	// No image declares a Timeout, so each takes the machine build budget.
	// A declared number here SHORTENS the bound to below that budget, which is
	// how this suite once capped its ze image at 10 minutes against a build
	// measured at 40m39s on a loaded host.
	for _, image := range images {
		if image.Timeout != 0 {
			t.Fatalf("image %q declares a %s build timeout, which caps the machine budget", image.Name, image.Timeout)
		}
	}

	clientPeers, err := prepareZeClient(
		interoplab.ScenarioSource{Name: "01-pppoe-chap-ipv4", Directory: scenarioClient},
		containerNames("parity"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if clientPeers[0].Image != accelImageTag || clientPeers[1].Image != zeImageTag {
		t.Fatalf("Ze-client peer order = %q then %q", clientPeers[0].Image, clientPeers[1].Image)
	}
	if got := clientPeers[0].Ready.Command; !reflect.DeepEqual(got, []string{"accel-cmd", "show", "stat"}) {
		t.Fatalf("accel readiness argv = %v", got)
	}
	if got := clientPeers[1].Arguments; !reflect.DeepEqual(got, []string{
		"--device", "/dev/ppp", "-e", "ze.log.interface=debug",
	}) {
		t.Fatalf("Ze-client docker arguments = %v", got)
	}
	if got := clientPeers[1].Command; !reflect.DeepEqual(got, []string{"start", "/etc/ze/ze.conf"}) {
		t.Fatalf("Ze-client command = %v", got)
	}
	if clientPeers[0].Mounts[0].Source != filepath.Join(scenarioClient, "accel-ppp.conf") ||
		clientPeers[0].Mounts[1].Source != filepath.Join(scenarioClient, "chap-secrets") ||
		clientPeers[1].Mounts[0].Source != filepath.Join(scenarioClient, "ze.conf") {
		t.Fatalf("Ze-client mounts = %#v / %#v", clientPeers[0].Mounts, clientPeers[1].Mounts)
	}

	acPeers, err := prepareZeAccessConcentrator(
		interoplab.ScenarioSource{Name: "02-ze-ac-pppd-client", Directory: scenarioAC},
		containerNames("parity"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if acPeers[0].Image != zeImageTag || acPeers[1].Image != clientImageTag {
		t.Fatalf("Ze-AC peer order = %q then %q", acPeers[0].Image, acPeers[1].Image)
	}
	wantACArguments := []string{
		"--device", "/dev/ppp",
		"-e", "ze.log.pppoe=debug",
		"-e", "ze.log.l2tp=debug",
	}
	if !reflect.DeepEqual(acPeers[0].Arguments, wantACArguments) {
		t.Fatalf("Ze-AC docker arguments = %v, want %v", acPeers[0].Arguments, wantACArguments)
	}
}

func TestPlannedImagesNamesAForeignImageOnce(t *testing.T) {
	// VALIDATES: two planned scenarios whose peers both name the FreeRADIUS
	// image plan it once, after the suite's own images in their order.
	// PREVENTS: a run that resolves, pulls or builds one foreign image twice
	// because each scenario that starts it appended it again.
	root := t.TempDir()
	plans := []interoplab.ScenarioPlan{
		{Peers: []interoplab.PeerConfig{{Image: zeImageTag}, {Image: interoplab.FreeRADIUSImageName}}},
		{Peers: []interoplab.PeerConfig{{Image: interoplab.FreeRADIUSImageName}, {Image: clientImageTag}}},
	}
	images, err := plannedImages(root, plans)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, build := range imageBuilds(root) {
		want = append(want, build.Name)
	}
	want = append(want, interoplab.FreeRADIUSImageName)
	got := make([]string, 0, len(images))
	for _, build := range images {
		got = append(got, build.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("planned images = %v, want %v", got, want)
	}
}

func TestPPPDFailureStagePreservesEveryDiagnosticBranch(t *testing.T) {
	// VALIDATES: Every reviewed diagnostic branch remains callable natively.
	// PREVENTS: Collapsing discovery, LCP, auth, and IPCP failures into one timeout.
	tests := []struct {
		name string
		log  string
		want string
	}{
		{"no PADO", "", "discovery: the AC sent no PADO"},
		{"no PADS", "PADO", "discovery: the AC sent no PADS"},
		{"auth refused", "PADO PADS rcvd [CHAP Failure", "auth: the AC refused the credential"},
		{"no AC LCP request", "PADO PADS", "lcp: the AC never sent its own Configure-Request"},
		{"missing ack", "PADO PADS rcvd [LCP ConfReq", "lcp: a Configure-Ack is missing in one direction"},
		{
			"auth never started",
			"PADO PADS rcvd [LCP ConfReq sent [LCP ConfAck rcvd [LCP ConfAck",
			"auth: the AC asked for a method and never started it",
		},
		{
			"no IPCP",
			"PADO PADS rcvd [LCP ConfReq sent [LCP ConfAck rcvd [LCP ConfAck rcvd [CHAP Challenge",
			"ipcp: no address was agreed",
		},
		{
			"after IPCP",
			"PADO PADS rcvd [LCP ConfReq sent [LCP ConfAck rcvd [LCP ConfAck rcvd [CHAP Challenge rcvd [IPCP ConfAck",
			"after IPCP",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := pppdFailureStage(test.log); got != test.want {
				t.Fatalf("stage = %q, want %q", got, test.want)
			}
		})
	}
}

func TestScenarioRoleFailsClosed(t *testing.T) {
	// VALIDATES: Each scenario explicitly selects Ze client or access-concentrator topology.
	// PREVENTS: A missing or unknown role silently running the wrong peer layout.
	directory := t.TempDir()
	if _, err := readRole(directory); err == nil || !strings.Contains(err.Error(), "missing role file") {
		t.Fatalf("missing role error = %v", err)
	}
	rolePath := filepath.Join(directory, "role")
	if err := os.WriteFile(rolePath, []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readRole(directory); err == nil || !strings.Contains(err.Error(), "unknown role") {
		t.Fatalf("unknown role error = %v", err)
	}
	for _, role := range []string{roleZeClient, roleZeAC} {
		if err := os.WriteFile(rolePath, []byte(role+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := readRole(directory)
		if err != nil || got != role {
			t.Fatalf("role = %q, error = %v, want %q", got, err, role)
		}
	}
}

// TestScenarioPlanRefusesMissingPeerInputs reaches each role's preparation
// through the production plan builder. Repairing the input must then succeed.
func TestScenarioPlanRefusesMissingPeerInputs(t *testing.T) {
	for _, role := range []string{roleZeClient, roleZeAC} {
		files := []string{"ze.conf"}
		if role == roleZeClient {
			files = append(files, "accel-ppp.conf", "chap-secrets")
		}
		for _, missing := range files {
			for _, directoryInstead := range []bool{false, true} {
				name := role + "/" + missing
				if directoryInstead {
					name += "/directory"
				}
				t.Run(name, func(t *testing.T) {
					directory := t.TempDir()
					if err := os.WriteFile(filepath.Join(directory, "role"), []byte(role), 0o600); err != nil {
						t.Fatal(err)
					}
					for _, file := range files {
						if file == missing {
							continue
						}
						if err := os.WriteFile(filepath.Join(directory, file), []byte("peer input\n"), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					path := filepath.Join(directory, missing)
					if directoryInstead {
						if err := os.Mkdir(path, 0o700); err != nil {
							t.Fatal(err)
						}
					}
					source := interoplab.ScenarioSource{Name: "missing-input", Directory: directory}
					plan, err := scenarioPlan(source, "setup-test")
					if err == nil || !strings.Contains(err.Error(), "missing "+missing+" in missing-input") {
						t.Fatalf("plan error = %v, want missing %s", err, missing)
					}
					if len(plan.Peers) != 0 {
						t.Fatalf("failed plan returned runnable peers: %+v", plan.Peers)
					}
					if directoryInstead {
						if err := os.Remove(path); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.WriteFile(path, []byte("repaired peer input\n"), 0o600); err != nil {
						t.Fatal(err)
					}
					if _, err := scenarioPlan(source, "setup-test"); err != nil {
						t.Fatalf("repaired peer input still rejected: %v", err)
					}
				})
			}
		}
	}
}

func TestZeClientResolversEmptyWantReadsAbsentFile(t *testing.T) {
	// VALIDATES: A session that learned no server (IPCP DNS rejected, or an
	// accel-ppp with no [dns]) passes on an absent resolv.conf, and on one
	// holding only the generated header, and is refused on a listed server.
	// PREVENTS: The probe answering an absent file as a failed exec, as a
	// plain cat did against real Docker: Wait then never showed the predicate
	// a measured value, so every empty-want scenario was red on a correct Ze.
	tests := []struct {
		name   string
		result interoplab.CommandResult
		pass   bool
	}{
		{"file absent", interoplab.CommandResult{Stdout: zeResolvConfAbsent}, true},
		{"header only", interoplab.CommandResult{Stdout: zeResolvConfPresent + "# Generated by ze\n"}, true},
		{"server listed", interoplab.CommandResult{Stdout: zeResolvConfPresent + "# Generated by ze\nnameserver 192.0.2.53\n"}, false},
		{"unrecognized output", interoplab.CommandResult{Stdout: "# Generated by ze\n"}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			lab := &fakeLab{}
			lab.execFn = func(peer string, argv []string) (interoplab.CommandResult, error) {
				command := strings.Join(argv, " ")
				switch command {
				case "ip -o link show type ppp":
					return interoplab.CommandResult{Stdout: "12: ppp0: <POINTOPOINT> mtu 1492\n"}, nil
				case "ip -o addr show dev ppp0":
					return interoplab.CommandResult{Stdout: "12: ppp0 inet 10.11.0.2 peer 10.11.0.1/32\n"}, nil
				case strings.Join(zeResolvConfArgv, " "):
					return test.result, nil
				default:
					return interoplab.CommandResult{}, errors.New("unexpected command: " + peer + " " + command)
				}
			}
			lab.logsFn = func(string, int) (interoplab.LogResult, error) {
				return interoplab.LogResult{Text: accelCHAPTrace, Available: true}, nil
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			err := checkZeClientResolvers(ctx, &interoplab.CheckContext{Lab: lab}, "")
			if test.pass {
				if err != nil {
					t.Fatalf("resolv.conf probe %q refused, want the empty answer accepted: %v", test.result.Stdout, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("resolv.conf probe %q accepted, want a refusal", test.result.Stdout)
			}
		})
	}
}

func TestZeResolvConfProbeShell(t *testing.T) {
	// VALIDATES: The probe script exits 0 and prints the absent marker for a
	// missing file, and the present marker then the bytes for a written one.
	// PREVENTS: A probe whose shell differs from what the predicate parses.
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")
	run := func() string {
		t.Helper()
		out, err := osexec.CommandContext(t.Context(), zeResolvConfArgv[0], zeResolvConfArgv[1], zeResolvConfArgv[2], zeResolvConfArgv[3], path).Output()
		if err != nil {
			t.Fatalf("probe on %s: %v", path, err)
		}
		return string(out)
	}
	if got := run(); got != zeResolvConfAbsent {
		t.Fatalf("absent file probe = %q, want %q", got, zeResolvConfAbsent)
	}
	if err := os.WriteFile(path, []byte(zeLearnedResolvConf), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(); got != zeResolvConfPresent+zeLearnedResolvConf {
		t.Fatalf("written file probe = %q, want %q", got, zeResolvConfPresent+zeLearnedResolvConf)
	}
}
