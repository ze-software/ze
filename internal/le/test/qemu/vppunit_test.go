package testqemu

import (
	"strings"
	"testing"
)

func TestVPPUnitPolkitGrammarAndHostileInputs(t *testing.T) {
	valid := []string{
		"ze-vpp@26.50.31.service",
		"ze-vpp@00.01.10.service",
		"ze-vpp@99.53.79.service",
	}
	for _, unit := range valid {
		if !vppUnitReleaseRegex.MatchString(unit) {
			t.Fatalf("expected polkit regex to accept valid unit %q", unit)
		}
	}

	hostile := []string{
		"ssh.service",
		"ze.service",
		"ze-vpp@.service",
		"ze-vpp@26.00.31.service",
		"ze-vpp@26.54.31.service",
		"ze-vpp@26.50.01.service",
		"ze-vpp@26.50.81.service",
		"ze-vpp@26.50.3.service",
		"ze-vpp@../etc.service",
		"ze-vpp@26.50.31.service;rm",
		"ze-vpp@26.50.31.service\nextra",
		"ze-vpp@26.50.31.timer",
	}
	for _, unit := range hostile {
		if vppUnitReleaseRegex.MatchString(unit) {
			t.Fatalf("expected polkit regex to reject hostile/invalid unit %q", unit)
		}
	}
}

func TestVPPUnitGeneratedServicePolkitAndTmpfiles(t *testing.T) {
	unit := buildVPPUnitText()
	for _, want := range []string{
		"User=ze",
		"Group=ze",
		"NoNewPrivileges=true",
		"ProtectSystem=true",
		"LimitMEMLOCK=infinity",
		"Restart=no",
		"AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_IPC_LOCK",
		"CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_IPC_LOCK",
		"Environment=ZE_VERSION=%i",
		"ExecStartPre=+/usr/local/libexec/ze-vpp-cards start",
		"ExecStart=" + vppUnitLauncherPath + " vpp bundle exec --config /run/ze-vpp/startup.conf",
		"ExecStopPost=+/usr/local/libexec/ze-vpp-cards stop",
		"DeviceAllow=/dev/vfio/vfio rw",
		"DeviceAllow=char-vfio rw",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("ze-vpp@.service missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "EnvironmentFile=") {
		t.Fatalf("ze-vpp@.service must not contain EnvironmentFile=:\n%s", unit)
	}
	helperBody, helperMode := buildVPPCardHelperSpec()
	if helperMode != 0o755 || !strings.Contains(helperBody, "vfio_group_in_use") {
		t.Fatalf("card helper setup entry invalid (mode=%#o)", helperMode)
	}

	rule := buildVPPPolkitRule()
	if !strings.Contains(rule, vppUnitPolkitRx) {
		t.Fatalf("polkit rule missing strict YY.WW.DR regex %s:\n%s", vppUnitPolkitRx, rule)
	}

	tmpfiles := buildVPPTmpfilesText()
	for _, want := range []string{
		"d /run/ze-vpp 0750 ze ze -",
		"d /var/log/ze-vpp 0750 ze ze -",
		"d /run/ze-vpp-cards 0700 root root -",
	} {
		if !strings.Contains(tmpfiles, want) {
			t.Fatalf("tmpfiles.d missing %q:\n%s", want, tmpfiles)
		}
	}
	if strings.Contains(tmpfiles, "/dev/vhost-net") {
		t.Fatalf("tmpfiles.d must not configure /dev/vhost-net before udev:\n%s", tmpfiles)
	}

	vhostTmp := buildVPPVhstTmpfilesText()
	if !strings.Contains(vhostTmp, "a+ /dev/vhost-net - - - - u:ze:rw") {
		t.Fatalf("vhost tmpfiles fragment missing ACL line:\n%s", vhostTmp)
	}

	udevRule := buildVPPVhstUdevRule()
	if !strings.Contains(udevRule, `KERNEL=="vhost-net"`) || !strings.Contains(udevRule, "systemd-tmpfiles --create") {
		t.Fatalf("vhost udev rule missing expected trigger:\n%s", udevRule)
	}
	if strings.Contains(udevRule, "vfio") {
		t.Fatalf("vhost udev rule must never mention vfio:\n%s", udevRule)
	}
}

func TestVPPUnitActionRegistered(t *testing.T) {
	for _, action := range Actions().Actions {
		if action.Verb == vppUnitVerb {
			if action.Summary == "" || len(action.Summary) > 60 {
				t.Fatalf("action %q Summary length = %d, want 1..60", vppUnitVerb, len(action.Summary))
			}
			return
		}
	}
	t.Fatalf("action %q not registered in test qemu Actions()", vppUnitVerb)
}

func TestVPPUnitReportTextIncludesFailures(t *testing.T) {
	rep := VPPUnitReport{
		BundleKey: "abc123",
		Version:   "v26.06",
		Verdict:   RunVerdictFail,
		Guests: []VPPUnitGuestReport{{
			Guest:            "Debian 13",
			SystemdVersion:   "systemd 257",
			PolkitVersion:    "pkcheck 126",
			PolkitPreinstall: true,
			Verdict:          RunVerdictFail,
			Reason:           "polkit denied start",
			Console:          "/tmp/console.log",
			Checks: []DebianCheckReport{{
				Name:    "check-2",
				Verdict: RunVerdictFail,
				Reason:  "exit 1",
			}},
		}},
	}
	txt := rep.Text()
	for _, want := range []string{"Debian 13", "check-2: exit 1", "detail: polkit denied start"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("Text() missing %q:\n%s", want, txt)
		}
	}
}
