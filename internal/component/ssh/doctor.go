// Design: docs/architecture/system-architecture.md -- the readiness check this component owns
// Overview: register.go -- the init() that installs the registration below
// Related: ssh.go -- NewServer and loadStoredHostKey, which name and read the host key this check asks for
//
// The check lived in internal/component/doctor and the runner reached it by
// writing its name out. A check over environment/ssh/host-key and
// host-certificate belongs to the component that loads them
// (ai/patterns/registration.md, "Doctor Check Registry"), so it is owned here
// now and dropping this component drops its check with it.

package ssh

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeSSHHostKeyMissing names a host key or host certificate the config points at
// and the server will not find, or that doctor could not look for. internal/core/diagnostic/codes.go
// declares it, so `ze show diagnostic doctor-ssh-hostkey-missing` answers.
const codeSSHHostKeyMissing = "doctor-ssh-hostkey-missing"

// configLeafTrue is the spelling of a true boolean leaf in the config tree.
const configLeafTrue = "true"

// componentSSH is the shared identity for this component and its SSH surfaces.
const componentSSH = "ssh"

// sshHostKeyDoctorCheck describes the check. register.go registers it.
//
// Order 2010 reproduces the sequence the doctor runner printed before the
// check moved onto the registry: it was the first check the runner called
// after its own phase dispatch, so it sorts first in the 2000 band that
// internal/component/doctor/doctor_checks.go reserves for those, before the
// disk-space check at 2020.
var sshHostKeyDoctorCheck = diagnostic.DoctorCheck{
	Name:         "ssh-host-key",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2010,
	Component:    componentSSH,
	Dependencies: []string{"store", "filesystem"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeSSHHostKeyMissing},
	Check:        checkSSHHostKey,
}

// checkSSHHostKey reports the host key an enabled ssh block will load when Ze's
// store does not hold it, as a warning because the server generates one, and the
// host certificate when it is absent, as an error because nothing generates that.
//
// It asks the places the server reads, by the names the server uses: the store
// for the key (loadStoredHostKey, the legacy ed25519 name included), and the
// store then the disk for the certificate (hostKeyWithCertOption). With no store
// open, or one that refuses the question, it says it could not check, never that
// the key is missing.
//
// A run that knows no config directory cannot name the default key the way the
// daemon will, so it reports nothing rather than asking about the wrong one.
//
// A nil tree is the missing-config phase, which this check does not run in, and
// a context carrying anything else is a runner defect the runner's own type
// assertion reports (doctorTree, internal/component/doctor/registry.go).
func checkSSHHostKey(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	if ctx.ConfigDir == "" {
		return nil
	}

	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return nil
	}
	sshBlock := envBlock.GetContainer("ssh")
	if sshBlock == nil {
		return nil
	}
	enabled, _ := sshBlock.Get("enabled")
	if enabled != configLeafTrue {
		return nil
	}

	configured, _ := sshBlock.Get("host-key")
	keyPath := configured
	names := []string{keyPath}
	if keyPath == "" {
		keyPath = filepath.Join(ctx.ConfigDir, defaultHostKeyFile)
		names = []string{keyPath, filepath.Join(ctx.ConfigDir, legacyDefaultHostKeyFile)}
	}
	var diags []diagnostic.Diagnostic
	if refused := storeRefuses(ctx.Store, configured); refused != nil {
		diags = append(diags, hostKeyOutsideStore(configured, refused))
	} else {
		diags = checkStoredHostKey(ctx.Store, keyPath, names)
	}

	if certPath, ok := sshBlock.Get("host-certificate"); ok && certPath != "" {
		diags = append(diags, checkHostCertificate(ctx.Store, certPath)...)
	}
	return diags
}

// checkStoredHostKey reports the host key at keyPath unless store holds one of
// names, the names the server loads it under.
func checkStoredHostKey(store storage.Storage, keyPath string, names []string) []diagnostic.Diagnostic {
	for _, name := range names {
		held, err := storeHolds(store, name)
		if err != nil {
			return []diagnostic.Diagnostic{sshHostFileUnchecked("SSH host key ", name, err)}
		}
		if held {
			return nil
		}
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeSSHHostKeyMissing,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("SSH host key not found in Ze's store: ").Str(keyPath).Str(" (will be auto-generated on first start)").String(),
		Path:     keyPath,
		Fix:      "ze start",
	}}
}

// storeRefuses answers why an open store takes no file called name, nil when it
// takes it, or when there is no store or no name to judge.
func storeRefuses(store storage.Storage, name string) error {
	if store == nil {
		return nil
	}
	if name == "" {
		return nil
	}
	err := store.CheckName(name)
	if errors.Is(err, fs.ErrClosed) {
		// A closed store judges no name. storeHolds then says it did not answer.
		return nil
	}
	return err
}

// hostKeyOutsideStore is the finding for a configured host key the store refuses
// by its name. The server reads and writes its key in the store alone, so it can
// neither load this one nor make it, and SSH does not start.
func hostKeyOutsideStore(path string, refused error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     codeSSHHostKeyMissing,
		Severity: diagnostic.SeverityError,
		Message: tb.Str("SSH cannot start with the host key ").Str(path).
			Str(": Ze keeps this key in its own store, which refuses that name: ").Err(refused).
			Str(". Without the setting, Ze makes a key in its store").String(),
		Path: path,
		Fix:  "delete environment ssh host-key",
	}
}

// checkHostCertificate reports the host certificate at path when neither store
// nor the disk holds it.
func checkHostCertificate(store storage.Storage, path string) []diagnostic.Diagnostic {
	var storeErr error
	// A store that refuses the name does not hold it, and the server then reads the
	// disk, so the disk alone answers.
	if storeRefuses(store, path) == nil {
		var held bool
		held, storeErr = storeHolds(store, path)
		if held {
			return nil
		}
	}
	_, diskErr := os.Stat(path)
	if diskErr == nil {
		return nil
	}
	if storeErr != nil {
		return []diagnostic.Diagnostic{sshHostFileUnchecked("SSH host certificate ", path, storeErr)}
	}
	if !errors.Is(diskErr, fs.ErrNotExist) {
		return []diagnostic.Diagnostic{sshHostFileUnchecked("SSH host certificate ", path, diskErr)}
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeSSHHostKeyMissing,
		Severity: diagnostic.SeverityError,
		Message:  tb.Str("SSH host certificate not found: ").Str(path).Str(". SSH does not start without it: put the file there, or remove the setting").String(),
		Path:     path,
		Fix:      "delete environment ssh host-certificate",
	}}
}

// errStoreNotOpen is the answer of storeHolds with no store to ask. The runner
// reports why it could not open one in a finding of its own.
var errStoreNotOpen = errors.New("the configuration store of Ze is not open")

// storeHolds reports whether store holds name. An error means the store did not
// answer, which is not the same as a name it does not hold.
func storeHolds(store storage.Storage, name string) (bool, error) {
	if store == nil {
		return false, errStoreNotOpen
	}
	if store.Exists(name) {
		return true, nil
	}
	// Exists answers false for a store that refuses the name, or is closed, as
	// well as for a name it does not hold. The read says which.
	_, err := store.ReadFile(name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// sshHostFileUnchecked is the finding for a file the check could not look for.
func sshHostFileUnchecked(what, path string, cause error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     codeSSHHostKeyMissing,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.Str("could not check the ").Str(what).Str(path).Str(": ").Err(cause).String(),
		Path:     path,
		Fix:      "ze doctor",
	}
}
