package gokrazy

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gokrazy/internal/deviceconfig"
	"github.com/gokrazy/internal/gpt"
	"github.com/gokrazy/internal/rootdev"
	"ze.invalid/updatesig"
)

const (
	imageSigningKeysPath    = "/etc/ze/image-signing.pub"
	imageStatementFloorPath = "/perm/ze/image-statement.json"
	buildManifestPath       = "/perm/ze/build.json"

	// maxStatementEnvelopeBytes bounds the PUT /update/ze-statement JSON body.
	maxStatementEnvelopeBytes = updatesig.MaxStatementBytes + updatesig.MaxSignatureBytes + 4096
	// maxBootPayloadBytes caps in-memory buffering of /update/boot and /update/bootonly
	// before disk write so a signed statement cannot exhaust appliance RAM.
	maxBootPayloadBytes int64 = 128 * 1024 * 1024
	// maxMBRPayloadBytes caps MBR boot-code payloads to one 512-byte sector.
	maxMBRPayloadBytes int64 = 512
	// mbrBootCodeBytes is the length of BIOS MBR boot code before the disk
	// signature and partition table.
	mbrBootCodeBytes   = 440
	mbrKernelLBAOffset = 432
	mbrCmdLBAOffset    = 436

	// divertDisabledMessage is the operator refusal for /divert and /uploadtemp/.
	divertDisabledMessage = "gokrazy run and divert are disabled on Ze images\n" +
		"They run code no signature covers\n" +
		"ze appliance build <name> and ze appliance push <name>"
)

type zeStatementEnvelope struct {
	Statement string `json:"statement"`
	Signature string `json:"signature"`
}

type signedUpdateSession struct {
	statement    updatesig.ImageStatement
	rawStatement []byte
	rootMatched  bool
	bootMatched  bool
	mbrMatched   bool
}

// signedUpdateVerifier gates every gokrazy /update/* write and slot switch
// behind an OpenSSH SSHSIG-verified ImageStatement trusted by the running root
// filesystem and strictly newer than the persisted downgrade floor. Once a
// switch or testboot starts, it refuses every further update until the reboot.
// Safe for concurrent use.
type signedUpdateVerifier struct {
	mu               sync.Mutex
	commitStarted    bool   // guarded by mu; set before a commit writes, cleared only by a reboot
	slotRefusal      string // why this boot takes no update, "" when it takes one; never changes
	keysPath         string
	floorPath        string
	buildManifest    string
	arch             string
	switchRootFn     func(newRootPartition int) error
	enableTestbootFn func() error
	activeRootFn     func() int
	bootPartUUIDFn   func() string
	pending          *signedUpdateSession
}

// newSignedUpdateVerifier takes what targetSlotRefusal answered for the root
// slot that updates write.
func newSignedUpdateVerifier(slotRefusal string) *signedUpdateVerifier {
	return &signedUpdateVerifier{
		slotRefusal:      slotRefusal,
		keysPath:         imageSigningKeysPath,
		floorPath:        imageStatementFloorPath,
		buildManifest:    buildManifestPath,
		arch:             runtime.GOARCH,
		switchRootFn:     switchRootPartition,
		enableTestbootFn: enableTestboot,
		activeRootFn:     rootdev.ActiveRootPartition,
		bootPartUUIDFn:   rootdev.PARTUUID,
	}
}

func handleDivertDisabled(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, divertDisabledMessage, http.StatusForbidden)
}

func noStatementRefusal(part string) string {
	return "The device refused " + part + ": no accepted signed image statement\n" +
		"The device installs only signed images\n" +
		"ze appliance push <name>"
}

// rebootFirstRefusal is worded to hold for a commit that failed too: it can
// have changed the boot command line before its error.
func rebootFirstRefusal(part string) string {
	return "The device refused " + part + ": an earlier update already reached the step that selects the next boot, and the device has not rebooted since\n" +
		"Another update writes to the root slot that boot can start before its bytes are verified, so push it after the reboot\n" +
		"ssh -p <ssh-port> <username>@<device-address> \"request reboot\""
}

// targetSlotRefusal answers why the device takes no update during this boot,
// from what runsFromPartition found for the root slot that updates write, and
// "" when it takes one. After a testboot the device runs from that slot, and
// the other slot is the one the next boot starts, so neither can be written.
func targetSlotRefusal(running bool, err error) string {
	const next = "ssh -p <ssh-port> <username>@<device-address> \"request reboot\""
	if err != nil {
		return "The device refused the image statement: it cannot tell which root slot it runs from: " + err.Error() + "\n" +
			"An update could overwrite the running system, so push it after a reboot\n" +
			next
	}
	if running {
		return "The device refused the image statement: it runs a test boot, from the root slot this update would overwrite\n" +
			"The next boot starts the previous root, and an update can then replace the tested one, so push it after the reboot\n" +
			next
	}
	return ""
}

func digestMismatchRefusal(part string) string {
	return "The device refused " + part + ": its digest differs from the signed statement\n" +
		"The bytes changed after signing\n" +
		"ze appliance build <name> then ze appliance push <name>"
}

func (v *signedUpdateVerifier) handleStatement(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "expected a PUT request", http.StatusBadRequest)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxStatementEnvelopeBytes+1))
	if err != nil {
		http.Error(w, "read signed image statement: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(body) > maxStatementEnvelopeBytes {
		http.Error(w, "signed image statement exceeds maximum size of "+strconv.Itoa(maxStatementEnvelopeBytes)+" bytes", http.StatusRequestEntityTooLarge)
		return
	}

	var env zeStatementEnvelope
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		http.Error(w, "decode signed image statement: "+err.Error(), http.StatusBadRequest)
		return
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		http.Error(w, "decode signed image statement: unexpected trailing JSON data", http.StatusBadRequest)
		return
	}
	if env.Statement == "" {
		http.Error(w, "signed image statement is missing statement field", http.StatusBadRequest)
		return
	}
	if env.Signature == "" {
		http.Error(w, "signed image statement is missing signature field", http.StatusBadRequest)
		return
	}

	rawStmt, err := base64.StdEncoding.DecodeString(env.Statement)
	if err != nil {
		http.Error(w, "decode statement base64: "+err.Error(), http.StatusBadRequest)
		return
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	if v.commitStarted {
		http.Error(w, rebootFirstRefusal("the image statement"), http.StatusForbidden)
		return
	}
	v.pending = nil

	trustedKeys, err := v.loadTrustedKeys()
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	verified, err := updatesig.VerifyImage(rawStmt, []byte(env.Signature), trustedKeys)
	if err != nil {
		http.Error(w,
			"The device refused the image statement: "+err.Error()+"\n"+
				"The device installs only images signed by a key it trusts\n"+
				"ze appliance sign image <name> <img>",
			http.StatusForbidden,
		)
		return
	}

	if verified.Statement.Arch != v.arch {
		http.Error(w,
			"The device refused the image statement: arch "+strconv.Quote(verified.Statement.Arch)+
				" does not match device arch "+strconv.Quote(v.arch)+"\n"+
				"An image built for another architecture cannot boot on this device\n"+
				"ze appliance build <name>",
			http.StatusForbidden,
		)
		return
	}

	if err := v.checkApplianceName(verified.Statement.Appliance); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	if err := v.checkIssuedFloor(verified.Statement.Issued); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	// Without an accepted statement every write, switch and testboot is
	// refused, so this one check covers them all.
	if v.slotRefusal != "" {
		http.Error(w, v.slotRefusal, http.StatusForbidden)
		return
	}

	v.pending = &signedUpdateSession{
		statement:    verified.Statement,
		rawStatement: verified.RawStatement,
	}
	w.WriteHeader(http.StatusOK)
}

func (v *signedUpdateVerifier) loadTrustedKeys() ([]updatesig.PublicKey, error) {
	data, err := os.ReadFile(v.keysPath)
	if err != nil {
		return nil, fmt.Errorf(
			"The device has no readable image signing keys at %s: %v\n"+
				"The device installs only signed images\n"+
				"ze appliance build <name> then reinstall the appliance image",
			v.keysPath, err,
		)
	}
	keys, err := updatesig.ParseAuthorizedKeys(data)
	if err != nil {
		return nil, fmt.Errorf(
			"The device image signing keys at %s are malformed: %v\n"+
				"The device installs only signed images\n"+
				"ze appliance build <name> then reinstall the appliance image",
			v.keysPath, err,
		)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf(
			"The device has no trusted image signing keys in %s\n"+
				"The device installs only signed images\n"+
				"ze appliance key generate <name> then ze appliance build <name>",
			v.keysPath,
		)
	}
	return keys, nil
}

func (v *signedUpdateVerifier) checkApplianceName(stmtAppliance string) error {
	data, err := os.ReadFile(v.buildManifest)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf(
			"The device could not read %s: %v\n"+
				"The device cannot verify which appliance this image was built for\n"+
				"check /perm storage health on the device",
			v.buildManifest, err,
		)
	}
	var manifest struct {
		Appliance string `json:"appliance"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf(
			"The device build manifest %s is malformed: %v\n"+
				"The device cannot verify which appliance this image was built for\n"+
				"check /perm storage health on the device",
			v.buildManifest, err,
		)
	}
	if manifest.Appliance != "" {
		if manifest.Appliance != stmtAppliance {
			return fmt.Errorf(
				"The device refused the image statement: appliance %q does not match device appliance %q\n"+
					"An image signed for another appliance cannot be installed here\n"+
					"ze appliance build %s then ze appliance push %s",
				stmtAppliance, manifest.Appliance, manifest.Appliance, manifest.Appliance,
			)
		}
	}
	return nil
}

func (v *signedUpdateVerifier) checkIssuedFloor(issued time.Time) error {
	data, err := os.ReadFile(v.floorPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf(
			"The device could not read the persisted image floor %s: %v\n"+
				"Without the floor the device cannot verify downgrade protection\n"+
				"check /perm storage health on the device",
			v.floorPath, err,
		)
	}
	floor, err := updatesig.ParseImageStatement(data)
	if err != nil {
		return fmt.Errorf(
			"The persisted image statement floor %s is corrupt: %v\n"+
				"Without a valid floor the device refuses updates rather than risking downgrade\n"+
				"reinstall the appliance image",
			v.floorPath, err,
		)
	}
	if !issued.After(floor.Issued) {
		return fmt.Errorf(
			"The device refused the image statement: issued time %s is not newer than the persisted floor %s\n"+
				"A signed older image cannot downgrade the appliance without being freshly re-signed\n"+
				"ze appliance sign image <name> <img>",
			issued.UTC().Format(time.RFC3339Nano),
			floor.Issued.UTC().Format(time.RFC3339Nano),
		)
	}
	return nil
}

func (v *signedUpdateVerifier) handleRoot(dest string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "expected a PUT request", http.StatusBadRequest)
			return
		}

		v.mu.Lock()
		defer v.mu.Unlock()

		if v.commitStarted {
			http.Error(w, rebootFirstRefusal("root"), http.StatusForbidden)
			return
		}
		if v.pending == nil {
			http.Error(w, noStatementRefusal("root"), http.StatusForbidden)
			return
		}
		v.pending.rootMatched = false

		digest, matched, err := streamAndVerifyRoot(dest, v.pending.statement.Root, r.Header.Get("X-Gokrazy-Update-Hash"), r.Body)
		if err != nil {
			slog.Error("updating root partition failed", "dest", dest, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !matched {
			http.Error(w, digestMismatchRefusal("root"), http.StatusUnprocessableEntity)
			return
		}
		v.pending.rootMatched = true
		_, _ = io.WriteString(w, hex.EncodeToString(digest))
	}
}

func streamAndVerifyRoot(dest string, expected updatesig.PartDigest, updateHashHeader string, body io.Reader) ([]byte, bool, error) {
	f, err := os.OpenFile(dest, os.O_WRONLY, 0o600)
	if err != nil {
		return nil, false, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = f.Close()
		}
	}()

	sha := sha256.New()
	var respHash hash.Hash = sha
	var dst io.Writer
	if updateHashHeader == "crc32" {
		crc := crc32.NewIEEE()
		respHash = crc
		dst = io.MultiWriter(f, sha, crc)
	} else {
		dst = io.MultiWriter(f, sha)
	}

	written, copyErr := io.Copy(dst, io.LimitReader(body, expected.Size))
	if copyErr != nil {
		return nil, false, copyErr
	}
	extra, extraErr := io.Copy(io.Discard, io.LimitReader(body, 1))
	if extraErr != nil {
		return nil, false, extraErr
	}
	if err := f.Sync(); err != nil {
		return nil, false, err
	}
	closed = true
	if err := f.Close(); err != nil {
		return nil, false, err
	}

	if extra > 0 {
		return nil, false, nil
	}
	if written != expected.Size {
		return nil, false, nil
	}
	if hex.EncodeToString(sha.Sum(nil)) != expected.SHA256 {
		return nil, false, nil
	}
	return respHash.Sum(nil), true, nil
}

// handleBoot serves /update/boot and /update/bootonly alike; bootOnly only names
// the endpoint in a refusal. The boot image names root slot 2, so both put the
// active root back: only a switch or a testboot changes what the device boots.
func (v *signedUpdateVerifier) handleBoot(dest string, bootOnly bool) http.HandlerFunc {
	partName := "boot"
	if bootOnly {
		partName = "bootonly"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "expected a PUT request", http.StatusBadRequest)
			return
		}

		v.mu.Lock()
		defer v.mu.Unlock()

		if v.commitStarted {
			http.Error(w, rebootFirstRefusal(partName), http.StatusForbidden)
			return
		}
		if v.pending == nil {
			http.Error(w, noStatementRefusal(partName), http.StatusForbidden)
			return
		}
		v.pending.bootMatched = false

		expected := v.pending.statement.Boot
		if expected.Size > maxBootPayloadBytes {
			http.Error(w,
				"The device refused boot: signed boot size "+formatDecimalInt64(expected.Size)+
					" exceeds device limit "+formatDecimalInt64(maxBootPayloadBytes)+"\n"+
					"The boot payload does not fit in the device verification buffer\n"+
					"ze appliance build <name>",
				http.StatusUnprocessableEntity,
			)
			return
		}

		buf, err := io.ReadAll(io.LimitReader(r.Body, expected.Size+1))
		if err != nil {
			http.Error(w, "read boot payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256(buf)
		if int64(len(buf)) != expected.Size {
			http.Error(w, digestMismatchRefusal("boot"), http.StatusUnprocessableEntity)
			return
		}
		if hex.EncodeToString(sum[:]) != expected.SHA256 {
			http.Error(w, digestMismatchRefusal("boot"), http.StatusUnprocessableEntity)
			return
		}

		if err := streamRequestTo(dest, 0, bytes.NewReader(buf)); err != nil {
			slog.Error("updating boot partition failed", "dest", dest, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		activeRoot := v.activeRootFn()
		if err := v.switchRootFn(activeRoot); err != nil {
			slog.Error("switching root partition failed", "partition", activeRoot, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		v.pending.bootMatched = true
		writeUpdateDigest(w, r.Header.Get("X-Gokrazy-Update-Hash"), buf, sum[:])
	}
}

func (v *signedUpdateVerifier) handleMBR(dest string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "expected a PUT request", http.StatusBadRequest)
			return
		}

		v.mu.Lock()
		defer v.mu.Unlock()

		if v.commitStarted {
			http.Error(w, rebootFirstRefusal("mbr"), http.StatusForbidden)
			return
		}
		if v.pending == nil {
			http.Error(w, noStatementRefusal("mbr"), http.StatusForbidden)
			return
		}
		v.pending.mbrMatched = false

		expected := v.pending.statement.MBR
		if expected.Size > maxMBRPayloadBytes {
			http.Error(w, digestMismatchRefusal("mbr"), http.StatusUnprocessableEntity)
			return
		}

		buf, err := io.ReadAll(io.LimitReader(r.Body, expected.Size+1))
		if err != nil {
			http.Error(w, "read mbr payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256(buf)
		if int64(len(buf)) != expected.Size {
			http.Error(w, digestMismatchRefusal("mbr"), http.StatusUnprocessableEntity)
			return
		}
		if hex.EncodeToString(sum[:]) != expected.SHA256 {
			http.Error(w, digestMismatchRefusal("mbr"), http.StatusUnprocessableEntity)
			return
		}

		var bootPartUUID string
		if v.bootPartUUIDFn != nil {
			bootPartUUID = v.bootPartUUIDFn()
		}
		shift, err := bootPartitionShift(dest, bootPartUUID)
		if err != nil {
			slog.Error("determining boot partition shift failed", "dest", dest, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		toWrite, err := retargetMBRCode(buf, shift)
		if err != nil {
			slog.Error("retargeting mbr boot code failed", "dest", dest, "shift", shift, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := streamRequestTo(dest, 0, bytes.NewReader(toWrite)); err != nil {
			slog.Error("updating mbr failed", "dest", dest, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		v.pending.mbrMatched = true
		writeUpdateDigest(w, r.Header.Get("X-Gokrazy-Update-Hash"), buf, sum[:])
	}
}

func bootPartitionShift(dest, bootPartUUID string) (uint64, error) {
	if !strings.Contains(bootPartUUID, "-") {
		return 0, nil
	}
	f, err := os.Open(dest)
	if err != nil {
		return 0, fmt.Errorf("open %s for GPT boot partition shift: %w", dest, err)
	}
	defer f.Close()
	entries, err := gpt.PartitionEntries(f)
	if err != nil {
		return 0, fmt.Errorf("read GPT entries from %s: %w", dest, err)
	}
	for _, entry := range entries {
		if !strings.EqualFold(gpt.GUIDFromBytes(entry.GUID[:]), bootPartUUID) {
			continue
		}
		base := uint64(deviceconfig.DefaultBootPartitionStartLBA)
		if entry.FirstLBA < base {
			return 0, fmt.Errorf("boot partition %s starts at sector %d, before packer default %d", bootPartUUID, entry.FirstLBA, base)
		}
		return entry.FirstLBA - base, nil
	}
	return 0, fmt.Errorf("boot partition %s not found in GPT on %s", bootPartUUID, dest)
}

func retargetMBRCode(code []byte, shift uint64) ([]byte, error) {
	if shift == 0 {
		return code, nil
	}
	if len(code) < mbrBootCodeBytes {
		return nil, fmt.Errorf("mbr payload is %d bytes, shorter than %d-byte boot code", len(code), mbrBootCodeBytes)
	}
	out := make([]byte, mbrBootCodeBytes)
	copy(out, code[:mbrBootCodeBytes])
	for _, offset := range []int{mbrKernelLBAOffset, mbrCmdLBAOffset} {
		orig := uint64(binary.LittleEndian.Uint32(out[offset : offset+4]))
		if shift > uint64(math.MaxUint32)-orig {
			return nil, fmt.Errorf("mbr sector %d + shift %d overflows uint32", orig, shift)
		}
		binary.LittleEndian.PutUint32(out[offset:offset+4], uint32(orig+shift))
	}
	return out, nil
}

func writeUpdateDigest(w http.ResponseWriter, updateHashHeader string, payload, sha256Sum []byte) {
	if updateHashHeader == "crc32" {
		h := crc32.NewIEEE()
		_, _ = h.Write(payload)
		_, _ = io.WriteString(w, hex.EncodeToString(h.Sum(nil)))
		return
	}
	_, _ = io.WriteString(w, hex.EncodeToString(sha256Sum))
}

func (v *signedUpdateVerifier) handleSwitch(newRootPartition int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v.handleCommit(w, r, "switch", func() error {
			return v.switchRootFn(newRootPartition)
		})
	}
}

func (v *signedUpdateVerifier) handleTestboot(newRootPartition int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v.handleCommit(w, r, "testboot", func() error {
			return v.enableTestbootFn()
		})
	}
}

func (v *signedUpdateVerifier) handleCommit(w http.ResponseWriter, r *http.Request, op string, commitFn func() error) {
	if r.Method != http.MethodPost {
		http.Error(w, "expected a POST request", http.StatusBadRequest)
		return
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.commitStarted {
		http.Error(w, rebootFirstRefusal(op), http.StatusForbidden)
		return
	}
	if v.pending == nil {
		http.Error(w, noStatementRefusal(op), http.StatusForbidden)
		return
	}

	var missing []string
	if !v.pending.rootMatched {
		missing = append(missing, "root")
	}
	if !v.pending.bootMatched {
		missing = append(missing, "boot")
	}
	if !v.pending.mbrMatched {
		missing = append(missing, "mbr")
	}
	if len(missing) > 0 {
		http.Error(w,
			"The device refused "+op+": unverified payload(s): "+strings.Join(missing, ", ")+"\n"+
				"Every partition listed in the signed statement must match before switching slots\n"+
				"ze appliance push <name>",
			http.StatusForbidden,
		)
		return
	}

	// commitFn edits two files in place, so an error can leave the next boot
	// already changed. The refusal therefore starts here, not on success.
	v.commitStarted = true
	if err := commitFn(); err != nil {
		slog.Error("signed update commit failed", "op", op, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := writeFloorAtomically(v.floorPath, v.pending.rawStatement); err != nil {
		slog.Error("persisting signed image floor failed", "path", v.floorPath, "error", err)
		http.Error(w, "persist image statement floor: "+err.Error(), http.StatusInternalServerError)
		return
	}

	v.pending = nil
	w.WriteHeader(http.StatusOK)
}

func formatDecimalInt64(n int64) string {
	var buf [20]byte
	return string(strconv.AppendInt(buf[:0], n, 10))
}

// writeFloorAtomically durably publishes rawStatement to path using a staging
// file in the same directory, fsyncing the file before Rename and the parent
// directory afterward.
func writeFloorAtomically(path string, rawStatement []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".image-statement-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.Write(rawStatement); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanupTmp()
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanupTmp()
		return err
	}
	dirFD, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := dirFD.Sync()
	closeErr := dirFD.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
