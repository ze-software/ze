// Design: docs/architecture/system-architecture.md -- daemon privilege dropping and capabilities without root
// Overview: drop.go -- user/group resolution
// Related: drop_caps.go -- capability mask, status parsing, securebits pre-check, and post-drop verification
// Related: check_linux.go -- readStatusCapabilities
// Related: capabilities.go -- DaemonCapabilities, the retained capability ceiling
// Related: membership.go -- CapabilityRemedy, used in operator refusal errors

//go:build linux

package privilege

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Drop resolves the configured user/group and switches supplementary groups,
// gid, and uid away from root while retaining and narrowing Linux capabilities
// across every OS thread in the process.
//
// Returns nil when not running as root (nothing to drop).
//
// On Linux, Drop computes the retainable subset of DaemonCapabilities held by
// the launching process (DaemonCapabilities & CapPrm & (CapBnd | CapInh)),
// pre-checks PR_GET_SECUREBITS before any irreversible user switch, sets
// PR_SET_KEEPCAPS across all OS threads when needed, runs setgroups -> setgid
// -> setuid, clears PR_SET_KEEPCAPS if Drop enabled it, narrows CapEff,
// CapPrm, and CapInh to that exact mask across all OS threads using two-word
// LINUX_CAPABILITY_VERSION_3 capset(2), raises the same mask as ambient
// capabilities across all OS threads so forked plugins inherit it, and verifies
// uid, gid, and all four capability sets from /proc/self/status. CapBnd and
// PR_SET_NO_NEW_PRIVS are left untouched so restricted root environments
// without CAP_SETPCAP and external file-capability helpers keep working.
func Drop(cfg DropConfig) error {
	if os.Getuid() != 0 {
		return nil
	}

	uid, gid, suppGroups, err := resolveIDs(cfg)
	if err != nil {
		return dropResolveError(cfg, err)
	}

	pre, err := readStatusCapabilities()
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot read daemon capabilities from "+selfStatusPath+" before dropping privileges",
			"ze must inspect its current capability sets before setuid so held daemon capabilities are preserved",
			CapabilityRemedy(),
		)
	}

	wantMask := retainedDaemonCapabilityMask(pre)
	wantNames := capabilityNamesForMask(wantMask)

	needKeepCaps := false
	if wantMask != 0 {
		secbits, secErr := unix.PrctlRetInt(unix.PR_GET_SECUREBITS, 0, 0, 0, 0)
		if secErr != nil {
			return opererr.Wrap(
				secErr,
				dropCapabilitiesProblem("cannot read securebits before dropping privileges while keeping", wantNames, wantMask),
				"ze checks securebits before setuid so locked capability policies refuse cleanly instead of losing capabilities silently",
				CapabilityRemedy(wantNames...),
			)
		}
		if err := checkDropSecurebits(uintptr(secbits), wantMask); err != nil {
			return err
		}
		needKeepCaps = (uintptr(secbits) & secbitKeepCaps) == 0
		if needKeepCaps {
			if err := allThreadsPrctl(unix.PR_SET_KEEPCAPS, 1, 0); err != nil {
				return opererr.Wrap(
					err,
					dropCapabilitiesProblem("cannot enable PR_SET_KEEPCAPS across all threads while keeping", wantNames, wantMask),
					"without PR_SET_KEEPCAPS Linux clears permitted capabilities when switching from uid 0",
					CapabilityRemedy(wantNames...),
				)
			}
		}
	}

	if err := switchCredentials(uid, gid, suppGroups, needKeepCaps); err != nil {
		return err
	}

	if needKeepCaps {
		if err := allThreadsPrctl(unix.PR_SET_KEEPCAPS, 0, 0); err != nil {
			return opererr.Wrap(
				err,
				dropCapabilitiesProblem("cannot clear PR_SET_KEEPCAPS across all threads after switching user while keeping", wantNames, wantMask),
				"leaving SECURE_KEEP_CAPS enabled alters subsequent UID transitions in the daemon and forked child processes",
				CapabilityRemedy(wantNames...),
			)
		}
	}

	if err := applyRetainedCapabilities(wantMask, wantNames); err != nil {
		return err
	}

	if err := verifyDroppedIDs(uid, gid); err != nil {
		return err
	}

	post, err := readStatusCapabilities()
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot read "+selfStatusPath+" to verify capabilities after dropping privileges",
			"ze must confirm that CapEff, CapPrm, CapInh, and CapAmb match the retained daemon capability set",
			CapabilityRemedy(wantNames...),
		)
	}

	return verifyDroppedCapabilities(post, wantMask)
}

// switchCredentials executes setgroups -> setgid -> setuid and clears
// PR_SET_KEEPCAPS on a failed pre-drop step when Drop itself enabled it.
func switchCredentials(uid, gid int, suppGroups []int, needKeepCaps bool) error {
	if err := syscall.Setgroups(suppGroups); err != nil {
		clearKeepCapsOnFailure(needKeepCaps)
		return dropCredentialSwitchError("setgroups", "CAP_SETGID", gid, err)
	}
	if err := syscall.Setgid(gid); err != nil {
		clearKeepCapsOnFailure(needKeepCaps)
		return dropCredentialSwitchError("setgid", "CAP_SETGID", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		clearKeepCapsOnFailure(needKeepCaps)
		return dropCredentialSwitchError("setuid", "CAP_SETUID", uid, err)
	}
	return nil
}

// clearKeepCapsOnFailure resets PR_SET_KEEPCAPS back to 0 across all threads
// when Drop enabled it and a credential switch syscall then failed.
func clearKeepCapsOnFailure(needKeepCaps bool) {
	if !needKeepCaps {
		return
	}
	_ = allThreadsPrctl(unix.PR_SET_KEEPCAPS, 0, 0) //nolint:errcheck // best-effort cleanup after failed credential switch
}

// applyRetainedCapabilities narrows CapEff, CapPrm, and CapInh to wantMask
// across all OS threads using LINUX_CAPABILITY_VERSION_3 capset(2), clears
// ambient capabilities, and raises each bit of wantMask in CapAmb across all
// OS threads.
func applyRetainedCapabilities(wantMask uint64, wantNames []string) error {
	low, high := capabilityMaskWords(wantMask)
	hdr := unix.CapUserHeader{
		Version: unix.LINUX_CAPABILITY_VERSION_3,
		Pid:     0,
	}
	data := [2]unix.CapUserData{
		{Effective: low, Permitted: low, Inheritable: low},
		{Effective: high, Permitted: high, Inheritable: high},
	}
	if err := allThreadsCapset(&hdr, &data); err != nil {
		return opererr.Wrap(
			err,
			dropCapabilitiesProblem("cannot apply retained daemon capabilities across all threads for", wantNames, wantMask),
			"capset(2) must narrow CapEff, CapPrm, and CapInh to the retained daemon set and shed all other root capabilities",
			CapabilityRemedy(wantNames...),
		)
	}

	if err := allThreadsPrctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0); err != nil {
		return opererr.Wrap(
			err,
			dropCapabilitiesProblem("cannot clear ambient capabilities across all threads while keeping", wantNames, wantMask),
			"ambient capabilities outside the retained daemon set must not propagate to forked plugins",
			CapabilityRemedy(wantNames...),
		)
	}

	for _, c := range daemonCapabilities {
		if wantMask&(uint64(1)<<c.Bit) == 0 {
			continue
		}
		if err := allThreadsPrctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_RAISE, uintptr(c.Bit)); err != nil {
			return opererr.Wrap(
				err,
				dropCapabilitiesProblem("cannot raise ambient capability across all threads for", []string{c.Name}, uint64(1)<<c.Bit),
				"without ambient capabilities, forked plugin processes lose "+c.Name+" across exec",
				CapabilityRemedy(c.Name),
			)
		}
	}
	return nil
}

// verifyDroppedIDs checks real and effective uid and gid after setuid/setgid.
func verifyDroppedIDs(uid, gid int) error {
	realUID := os.Getuid()
	effUID := os.Geteuid()
	if realUID != uid {
		return dropIDVerifyError("uid", uid, realUID, effUID)
	}
	if effUID != uid {
		return dropIDVerifyError("uid", uid, realUID, effUID)
	}
	realGID := os.Getgid()
	effGID := os.Getegid()
	if realGID != gid {
		return dropIDVerifyError("gid", gid, realGID, effGID)
	}
	if effGID != gid {
		return dropIDVerifyError("gid", gid, realGID, effGID)
	}
	return nil
}

// allThreadsPrctl invokes prctl(2) across every OS thread in this process so
// permanently OS-locked worker threads such as plugin.StartChild's runSpawner
// receive the same capability flags as the calling thread.
func allThreadsPrctl(option, arg2, arg3 uintptr) error {
	_, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, option, arg2, arg3, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

// allThreadsCapset invokes capset(2) across every OS thread in this process so
// CapEff, CapPrm, and CapInh are narrowed identically on every OS thread.
func allThreadsCapset(hdr *unix.CapUserHeader, data *[2]unix.CapUserData) error {
	//nolint:gosec // G103: Linux capset(2) takes pointers to CapUserHeader and [2]CapUserData; runtime.KeepAlive pins both across the syscall.
	_, _, errno := syscall.AllThreadsSyscall(
		unix.SYS_CAPSET,
		uintptr(unsafe.Pointer(hdr)),
		uintptr(unsafe.Pointer(&data[0])),
		0,
	)
	runtime.KeepAlive(hdr)
	runtime.KeepAlive(data)
	if errno != 0 {
		return errno
	}
	return nil
}

// dropResolveError builds an operator error for a failed ze.user/ze.group
// resolution.
func dropResolveError(cfg DropConfig, err error) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("cannot resolve privilege-drop account ").Quoted(cfg.User)
	if cfg.Group != "" {
		problem.Str(" with group ").Quoted(cfg.Group)
	}
	return opererr.Wrap(
		err,
		problem.String(),
		"ze cannot drop privileges away from root without a valid local user and group",
		"set ze.user and ze.group (or environment { daemon { user ...; } }) to an existing local account, or create that user before starting ze",
	)
}

// dropCredentialSwitchError builds an operator error for a failed setgroups,
// setgid, or setuid syscall.
func dropCredentialSwitchError(op, capName string, target int, err error) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("cannot switch daemon credentials with ").Str(op).Byte('(').Int(int64(target)).Byte(')')
	var why textbuf.Buffer
	why.Str("switching the daemon away from root requires ").Str(capName)
	return opererr.Wrap(err, problem.String(), why.String(), CapabilityRemedy(capName))
}

// dropIDVerifyError builds an operator error when post-drop uid/gid
// verification does not match the target ID.
func dropIDVerifyError(kind string, want, realID, effID int) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("privilege drop verification failed for ").Str(kind)
	var why textbuf.Buffer
	why.Str("want ").Str(kind).Byte(' ').Int(int64(want)).Str(", got real=").Int(int64(realID)).Str(" effective=").Int(int64(effID))
	return opererr.New(
		problem.String(),
		why.String(),
		"verify ze.user and ze.group resolve to a valid local account and start ze with permission to switch user credentials",
	)
}
