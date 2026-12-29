// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- VPP traffic and firewall stub functional fixtures

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppMsgPolicerAddDel        = "policer_add_del"
	vppMsgPolicerDel           = "policer_del"
	vppMsgClassifyAddDelTable  = "classify_add_del_table"
	vppMsgClassifyAddDelSess   = "classify_add_del_session"
	vppMsgPolicerClassifyIface = "policer_classify_set_interface"
	vppMsgACLIfaceSetList      = "acl_interface_set_acl_list"
	vppMsgNat44PluginEnable    = "nat44_ed_plugin_enable_disable"
	vppMsgNat44StaticMapping   = "nat44_add_del_static_mapping_v2"
	vppMsgNat44OutputIface     = "nat44_ed_add_del_output_interface"
	vppMsgNat44AddrRange       = "nat44_add_del_address_range"
	vppMsgControlPing          = "control_ping"

	vppFieldNInput = "n_input"
	vppFieldEnable = "enable"

	vppEnvTrafficReplyTimeout = "ze.traffic.vpp.reply-timeout"
)

func vppTrafficPolicyBlock(rate string) string {
	var tb textbuf.Buffer
	tb.Str("traffic {\n\tcontrol {\n\t\tbackend vpp;\n\t\tinterface loop0 {\n\t\t\tqdisc {\n\t\t\t\ttype htb;\n\t\t\t\tclass cs6 {\n\t\t\t\t\trate ").
		Str(rate).
		Str(";\n\t\t\t\t\tmatch dscp {\n\t\t\t\t\t\tvalue cs6;\n\t\t\t\t\t}\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t}\n}\n")
	return tb.String()
}

func vppTrafficTwoClassBlock() string {
	return "traffic {\n\tcontrol {\n\t\tbackend vpp;\n\t\tinterface loop0 {\n\t\t\tqdisc {\n\t\t\t\ttype htb;\n\t\t\t\tclass cs6 {\n\t\t\t\t\trate 10mbit;\n\t\t\t\t\tmatch dscp {\n\t\t\t\t\t\tvalue cs6;\n\t\t\t\t\t}\n\t\t\t\t}\n\t\t\t\tclass ef {\n\t\t\t\t\trate 20mbit;\n\t\t\t\t\tmatch dscp {\n\t\t\t\t\t\tvalue 46;\n\t\t\t\t\t}\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t}\n}\n"
}

func vppCountEntries(entries []plugin16VPPEntry, msg string) int {
	n := 0
	for _, entry := range entries {
		if entry.Message == msg {
			n++
		}
	}
	return n
}

// vppTrafficApplyStubDriver proves `traffic control backend vpp` programs
// policer + classify tables/sessions + interface binding, and removes them cleanly
// on reload when traffic control config is deleted.
func vppTrafficApplyStubDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-traffic-apply takes no arguments")
	}
	dir, socket, log, err := vppWorkPaths("vpp-traffic-apply-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	ifaceBody := `interface {
	backend vpp;
	dummy loop0 {
		unit 0 {
			ipv4 {
				address [ 10.50.0.1/24 ];
			}
		}
	}
}
`
	withTraffic := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{}, ifaceBody+vppTrafficPolicyBlock("10mbit"))
	ze, err := startVPPZe(ctx, withTraffic, vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:    dir,
		envLogVPP:       logLevelInfo,
		envLogInterface: logLevelInfo,
		envLogBGP:       logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	for _, msg := range []string{vppMsgPolicerAddDel, vppMsgClassifyAddDelTable, vppMsgClassifyAddDelSess, vppMsgPolicerClassifyIface} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, target+" is_add=true", func(e plugin16VPPEntry) bool {
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			return e.Message == target && ok && isAdd
		}); err != nil {
			return err
		}
	}

	beforeDel, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	delOffset := len(beforeDel)

	// Keep traffic { control { backend vpp; } } so policer_plugin.so stays loaded
	// without restarting the managed VPP stub while removing loop0 QoS rules.
	withoutTraffic := vppIfaceBaseConfig(socket, vppIfaceConfigOpts{}, ifaceBody+"traffic {\n\tcontrol {\n\t\tbackend vpp;\n\t}\n}\n")
	if err := vppReloadConfig(ctx, ze, dir, withoutTraffic, false); err != nil {
		return err
	}
	for _, msg := range []string{vppMsgPolicerClassifyIface, vppMsgClassifyAddDelTable} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log, delOffset, 20, 120, target+" is_add=false", func(e plugin16VPPEntry) bool {
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			return e.Message == target && ok && !isAdd
		}); err != nil {
			return err
		}
	}
	if _, err := vppWaitEntryAfter(ctx, log, delOffset, 20, 120, vppMsgPolicerDel, func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgPolicerDel
	}); err != nil {
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: traffic control apply and removal verified against strict VPP stub with zero unhandled")
	return nil
}

// vppFirewallACLNATStubDriver verifies firewall ACL creation/binding and NAT44
// ED plugin enablement, SNAT range, output interface, and DNAT static mapping.
func vppFirewallACLNATStubDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-firewall-acl-nat takes no arguments")
	}
	dir, socket, log, err := vppWorkPaths("vpp-fw-acl-nat-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", log, 90, true)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	fwBody := `interface {
	backend vpp;
	dummy loop0 {
		unit 0 {
			ipv4 {
				address [ 10.80.0.1/24 ];
			}
		}
	}
}

firewall {
	backend vpp;
	table edge {
		family ip;
		chain filter-in {
			type filter;
			hook prerouting;
			priority -150;
			policy drop;
			term allow-https {
				when { protocol tcp; destination-port 443; }
				then { accept; }
			}
		}
		chain nat-out {
			type nat;
			hook postrouting;
			priority 100;
			policy accept;
			term snat-out {
				when { output-interface loop0; }
				then { snat { to 203.0.113.1; } }
			}
		}
		chain nat-in {
			type nat;
			hook prerouting;
			priority -100;
			policy accept;
			term dnat-web {
				when {
					input-interface loop0;
					destination-address 203.0.113.1/32;
					protocol tcp;
					destination-port 80;
				}
				then { dnat { to 10.80.0.10:8080; } }
			}
		}
	}
}
`
	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{}, fwBody), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:        dir,
		envLogVPP:           logLevelInfo,
		envLogInterface:     logLevelInfo,
		vppFWEnvLogFirewall: logLevelInfo,
		envLogBGP:           logLevelWarn,
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgACLAddReplace, func(e plugin16VPPEntry) bool {
		rules, ok := vppNumberField(e, vppFieldRuleCount)
		return e.Message == vppMsgACLAddReplace && ok && rules >= 1
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgACLIfaceSetList, func(e plugin16VPPEntry) bool {
		nIn, ok := vppNumberField(e, vppFieldNInput)
		return e.Message == vppMsgACLIfaceSetList && ok && nIn >= 1
	}); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, vppMsgNat44PluginEnable, func(e plugin16VPPEntry) bool {
		en, ok := vppBoolField(e, vppFieldEnable)
		return e.Message == vppMsgNat44PluginEnable && ok && en
	}); err != nil {
		return err
	}
	for _, msg := range []string{vppMsgNat44StaticMapping, vppMsgNat44OutputIface, vppMsgNat44AddrRange} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, target+" is_add=true", func(e plugin16VPPEntry) bool {
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			return e.Message == target && ok && isAdd
		}); err != nil {
			return err
		}
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: firewall ACL and NAT44 ED SNAT+DNAT verified against strict VPP stub with zero unhandled")
	return nil
}

// vppTrafficReplyTimeoutStubDriver proves ze.traffic.vpp.reply-timeout bounds
// an unanswered policer_add_del while keeping VPP keepalives and CLI healthy,
// and that removing the fault lets a subsequent reload apply cleanly.
func vppTrafficReplyTimeoutStubDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vpp/vpp-traffic-reply-timeout <ssh-port>, got %d args", len(args))
	}
	sshPort, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid ssh port %q: %w", args[0], err)
	}
	dir, socket, log, err := vppWorkPaths("vpp-traffic-timeout-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	trigger := filepath.Join(dir, "withhold-policer")
	injectSpec := vppMsgPolicerAddDel + ":no-reply:while=" + trigger
	bundle, err := installVPPStubBundle(dir, socket, "", log, 120, true, "--inject", injectSpec)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	cliEnv, err := vppInitSSHCLI(ctx, dir, sshPort)
	if err != nil {
		return err
	}

	ifaceBody := `interface {
	backend vpp;
	dummy loop0 {
		unit 0 {
			ipv4 {
				address [ 10.51.0.1/24 ];
			}
		}
	}
}
`
	// Boot with initial traffic policy so the traffic plugin is active before SIGHUP,
	// ensuring timeout testing does not restart vpp via dynamic plugin auto-load.
	ze, err := startVPPZe(ctx, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, ifaceBody+vppTrafficPolicyBlock("5mbit")), vppBundleZeEnv(bundle, map[string]string{
		envConfigDir:              dir,
		vppEnvXDGDataHome:         dir,
		envLogVPP:                 logLevelInfo,
		envLogInterface:           logLevelInfo,
		envLogBGP:                 logLevelWarn,
		envSSHPasswordDotted:      valueTestPassword,
		envSSHUsername:            vppBatchingAdminUser,
		vppEnvTrafficReplyTimeout: "1s",
	}))
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, log); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "initial policer_add_del", func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		return e.Message == vppMsgPolicerAddDel && ok && isAdd
	}); err != nil {
		return err
	}

	// Arm no-reply fault before reloading traffic control policy.
	if err := os.WriteFile(trigger, []byte("block\n"), 0o600); err != nil {
		return err
	}
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, ifaceBody+vppTrafficTwoClassBlock()), true); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, 0, 20, 120, "withheld policer_add_del", func(e plugin16VPPEntry) bool {
		withheld, ok := vppBoolField(e, vppFieldWithheld)
		return e.Message == vppMsgPolicerAddDel && ok && withheld
	}); err != nil {
		return err
	}

	// While the no-reply trigger is still armed, prove VPP keepalive and CLI stay healthy.
	afterFault, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	pingOffset := len(afterFault)
	if connCount := vppCountEntries(afterFault, vppMsgConnect); connCount != 1 {
		return fmt.Errorf("expected single sockclnt_create across traffic reply timeout, got %d", connCount)
	}
	if _, err := vppWaitEntryAfter(ctx, log, pingOffset, 20, 120, "keepalive control_ping during fault", func(e plugin16VPPEntry) bool {
		return e.Message == vppMsgControlPing
	}); err != nil {
		return err
	}
	code, _, verErr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", "show version | json")
	if runErr != nil {
		return fmt.Errorf("ze CLI unhealthy while traffic reply timed out: %w: %s", runErr, verErr)
	}
	if code != 0 {
		return fmt.Errorf("ze CLI show version exited %d while traffic reply timed out: %s", code, verErr)
	}

	// Clear the trigger and prove a subsequent reload succeeds end-to-end.
	if err := os.Remove(trigger); err != nil {
		return err
	}
	afterClear, err := plugin16ReadVPPLog(log)
	if err != nil {
		return err
	}
	applyOffset := len(afterClear)
	if err := vppReloadConfig(ctx, ze, dir, vppIfaceBaseConfig(socket, vppIfaceConfigOpts{sshPort: sshPort}, ifaceBody+vppTrafficTwoClassBlock()), false); err != nil {
		return err
	}
	if _, err := vppWaitEntryAfter(ctx, log, applyOffset, 20, 120, "recovered policer_add_del", func(e plugin16VPPEntry) bool {
		isAdd, ok := vppBoolField(e, vppFieldIsAdd)
		withheld, _ := vppBoolField(e, vppFieldWithheld)
		return e.Message == vppMsgPolicerAddDel && ok && isAdd && !withheld
	}); err != nil {
		return err
	}
	for _, msg := range []string{vppMsgClassifyAddDelTable, vppMsgClassifyAddDelSess, vppMsgPolicerClassifyIface} {
		target := msg
		if _, err := vppWaitEntryAfter(ctx, log, applyOffset, 20, 120, target+" after recovery", func(e plugin16VPPEntry) bool {
			isAdd, ok := vppBoolField(e, vppFieldIsAdd)
			return e.Message == target && ok && isAdd
		}); err != nil {
			return err
		}
	}

	stopFixtureProcess(ze, 3*time.Second)
	bundle.stopRunningStub(false)
	if err := assertNoUnhandledVPPStub(log); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: traffic reply-timeout bounded without killing VPP keepalive/CLI, and recovered on next reload")
	return nil
}
