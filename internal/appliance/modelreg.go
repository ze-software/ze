// Design: docs/architecture/appliance/kernel-profiles.md -- hardware model registry, discovered as the kernel profiles are
// Detail: modelconsole.go -- the rule of the console value
// Detail: modeldrivers.go -- a model's drivers against the runtime kernel's fragments
// Related: cmd_model.go -- the commands that print what the registry finds

package appliance

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// modelDir holds the hardware model files, one <name>.model per box. It is
	// read relative to the working directory, as the kernel profiles are.
	modelDir = "deploy/appliance/models"

	// genericModelName is the name of having no hardware model. It is not a
	// file: it states no fact of a box, and naming it reads no directory.
	genericModelName = "generic"

	// modelSuffix ends the name of a model file.
	modelSuffix = ".model"

	// The bounds of a model file are the format's own: each is well above what
	// a real model needs, and keeps a mistaken file off the terminal.
	modelFileMaxBytes        = 16384
	modelDescriptionMaxChars = 120
	modelDTBMaxChars         = 128
	modelBIOSVersionMaxChars = 64
	modelVPPPlatformMaxChars = 32

	// modelQuoteMaxChars is how much of a refused value a refusal repeats.
	modelQuoteMaxChars = 64

	// onieAMD64Prefix starts the ONIE platform string of every amd64 box.
	onieAMD64Prefix = "x86_64-"

	// jsonWhiteSpace is what JSON lets stand around a value.
	jsonWhiteSpace = " \t\r\n"

	// jsonNull is how JSON writes a value that states nothing.
	jsonNull = "null"

	// modelObjectForm is the accepted form of a whole model file.
	modelObjectForm = "one JSON object, with nothing after it but white space"

	// keyMissing says that a file leaves out a key it has to state.
	keyMissing = "The key is missing"
)

var errNotJSONObject = errors.New("the text is not a JSON object")

// driverKind is how a box needs one of its drivers in the runtime kernel.
type driverKind uint8

const (
	driverKindUnspecified driverKind = iota
	// driverBootCritical is a driver the box cannot boot without: built in.
	driverBootCritical
	// driverNIC is a network card's driver: loadable.
	driverNIC

	// The words a model file writes for the kinds.
	driverBootCriticalWord = "boot-critical"
	driverNICWord          = "nic"
)

// String answers the word a model file writes for the kind.
func (k driverKind) String() string {
	switch k {
	case driverBootCritical:
		return driverBootCriticalWord
	case driverNIC:
		return driverNICWord
	case driverKindUnspecified:
		panic("BUG: a hardware model driver has no kind")
	default:
		panic("BUG: unknown hardware model driver kind")
	}
}

// firmwareMode is one way a box's firmware can start a boot program.
type firmwareMode uint8

const (
	firmwareUnspecified firmwareMode = iota
	firmwareBIOS
	firmwareUEFI
	firmwareUBoot

	// The words a model file writes for the modes.
	firmwareBIOSWord  = "bios"
	firmwareUEFIWord  = "uefi"
	firmwareUBootWord = "u-boot"
)

// String answers the word a model file writes for the mode.
func (m firmwareMode) String() string {
	switch m {
	case firmwareBIOS:
		return firmwareBIOSWord
	case firmwareUEFI:
		return firmwareUEFIWord
	case firmwareUBoot:
		return firmwareUBootWord
	case firmwareUnspecified:
		panic("BUG: a hardware model lists an unspecified firmware mode")
	default:
		panic("BUG: unknown hardware model firmware mode")
	}
}

// modelDriver is one driver a box needs. The symbol is a Kconfig symbol
// without its CONFIG_ prefix.
type modelDriver struct {
	symbol string
	kind   driverKind
}

// hardwareModel is a model whose file passed every rule of the format. Only
// the registry's decoder builds one, so a holder never checks a field again.
// The name, description and architecture are always set. Every other field is
// empty when the file leaves its key out, which is the one way a file states
// nothing: the decoder refuses an empty value.
type hardwareModel struct {
	name          string
	description   string
	arch          string
	kernelProfile string
	firmware      []firmwareMode
	dtb           string
	drivers       []modelDriver
	oniePlatforms []string
	console       serialConsole
	biosVersion   string
	vppPlatform   string
}

// malformedModel is a .model entry the registry refused. The name is the entry's
// name without its suffix, and can break the model name rule.
type malformedModel struct {
	name    string
	refusal *opererr.Error
}

// modelScan is what one reading of the model directory found. A malformed file
// never hides a well-formed one, so both lists can be filled.
//
// At most one of absent and unreadable is set, and then both lists are empty.
// The zero value is a directory that was read and holds no model.
type modelScan struct {
	// models are the well-formed models, sorted by name.
	models []hardwareModel
	// malformed holds one refusal for each malformed file, sorted by name.
	malformed []malformedModel
	// absent says that modelDir does not exist, which is not an error.
	absent bool
	// unreadable is the refusal of a modelDir that exists and cannot be read.
	unreadable *opererr.Error
}

// scanModels reads modelDir, and the installer kernel profiles its files name,
// under the working directory. A name without the model suffix is ignored.
func scanModels() modelScan {
	entries, err := os.ReadDir(modelDir)
	if errors.Is(err, fs.ErrNotExist) {
		return modelScan{absent: true}
	}
	if err != nil {
		return modelScan{unreadable: opererr.Wrap(err,
			"Cannot read the hardware model directory "+modelDir,
			"No model can be found until it is a directory the builder can read. Correct it, then list the models again. The system's error",
			modelListCommand,
		)}
	}

	var profiles kernelProfileNames
	profiles.names, profiles.err = registeredKernelProfiles(kernelInstallerConfigDir)

	var scan modelScan
	for _, entry := range entries {
		name, isModel := strings.CutSuffix(entry.Name(), modelSuffix)
		if !isModel {
			continue
		}
		model, fault := readModel(name, &profiles)
		if fault != nil {
			scan.malformed = append(scan.malformed, malformedModel{name: name, refusal: fault.refusal(name)})
			continue
		}
		scan.models = append(scan.models, model)
	}
	// The directory is sorted with the suffix on, which puts a-b before a.
	slices.SortFunc(scan.models, func(a, b hardwareModel) int { return strings.Compare(a.name, b.name) })
	slices.SortFunc(scan.malformed, func(a, b malformedModel) int { return strings.Compare(a.name, b.name) })
	return scan
}

// kernelProfileNames is the answer of registeredKernelProfiles, held for the
// models that name a profile. A model that names none survives its error.
type kernelProfileNames struct {
	names []string
	err   error
}

// modelFault is the first rule a model file breaks.
type modelFault struct {
	// key is the key at fault, empty when the fault has no key to name.
	key string
	// driver is the position of the driver entry at fault, counted from 1. It
	// is 0 for a fault outside the driver entries.
	driver int
	// found says what the file holds, as a sentence without its full stop.
	found string
	// accepted is the form the file has to take.
	accepted string
	// repair says what to do before the models are listed again, as a sentence
	// without its full stop. It is empty when the file is what to correct.
	repair string
	// cause is the system's or the JSON decoder's error, when there is one.
	cause error
}

// refusal words the fault as the operator error of the model file called name.
func (f *modelFault) refusal(name string) *opererr.Error {
	problem := textbuf.New().Str("Malformed hardware model file ").
		Str(strconv.Quote(modelPath(name)))
	if f.driver != 0 {
		problem.Str(": key ").Str(strconv.Quote(modelKeyDrivers)).
			Str(", entry ").Int(int64(f.driver))
		if f.key != "" {
			problem.Str(", key ").Str(quoteStated(f.key))
		}
	} else if f.key != "" {
		problem.Str(": key ").Str(quoteStated(f.key))
	}

	repair := f.repair
	if repair == "" {
		repair = "Correct the file"
	}
	why := textbuf.New().Str(f.found).Str(". Accepted: ").Str(f.accepted).
		Str(". ").Str(repair).Str(", then list the models again")
	if f.cause != nil {
		why.Str(". The error")
		return opererr.Wrap(f.cause, problem.String(), why.String(), modelListCommand)
	}
	return opererr.New(problem.String(), why.String(), modelListCommand)
}

func modelPath(name string) string {
	return filepath.Join(modelDir, name+modelSuffix)
}

// quoteStated quotes text a model file states, cut to a length a terminal line
// can hold.
func quoteStated(text string) string {
	count := 0
	for at := range text {
		if count == modelQuoteMaxChars {
			return strconv.Quote(text[:at]) + "..."
		}
		count++
	}
	return strconv.Quote(text)
}

// modelKey is one key of the format, with the form its value takes.
type modelKey struct {
	name string
	form string
}

const (
	modelKeyDescription   = "description"
	modelKeyArch          = "arch"
	modelKeyKernelProfile = "kernel-profile"
	modelKeyFirmware      = "firmware"
	modelKeyDTB           = "dtb"
	modelKeyDrivers       = "drivers"
	modelKeyONIEPlatforms = "onie-platforms"
	modelKeyConsole       = "console"
	modelKeyBIOSVersion   = "bios-version"
	modelKeyVPPPlatform   = "vpp-platform"

	driverKeySymbol = "symbol"
	driverKeyKind   = "kind"
)

// modelKeys are the keys of a model file, in the order their values are checked.
var modelKeys = []modelKey{
	{modelKeyDescription, "a string of 1 to 120 characters, none of them a control character"},
	{modelKeyArch, `the string "amd64" or "arm64"`},
	{modelKeyKernelProfile, "a string that names an installer kernel profile, a <name>.config with its <name>.require in " + kernelInstallerConfigDir},
	{modelKeyFirmware, `a list of at least one of the strings "bios", "uefi" and "u-boot", none twice, with "u-boot" only when arch is arm64`},
	{modelKeyDTB, "a string that names a <name>.dtb file, 5 to 128 letters, digits, dots, underscores and hyphens with no path, only when firmware lists u-boot"},
	{modelKeyDrivers, "a list of at least one object that holds a symbol and a kind, no symbol twice"},
	{modelKeyONIEPlatforms, `a list of at least one string of the form <arch>-<machine>-r<revision>, such as "x86_64-acme_box1-r0", none twice, only when arch is amd64 and with x86_64 as its <arch>`},
	{modelKeyConsole, "a string that holds a serial port, ttyS0 to ttyS7, or ttyAMA0 to ttyAMA13 only when arch is arm64, then one comma, " +
		"a speed of 9600, 19200, 38400, 57600 or 115200, and then nothing or one of n8, n7, e8, e7, o8 and o7, such as \"ttyS0,115200n8\""},
	{modelKeyBIOSVersion, "a string of 1 to 64 letters, digits, dots, underscores and hyphens"},
	{modelKeyVPPPlatform, "a string of 1 to 32 lowercase letters, digits and hyphens that starts with a letter or a digit"},
}

// driverKeys are the keys of one entry of the drivers list.
var driverKeys = []modelKey{
	{driverKeySymbol, "a string that holds a Kconfig symbol without its CONFIG_ prefix, in uppercase letters, digits and underscores, stated once in the list"},
	{driverKeyKind, `the string "boot-critical" or "nic"`},
}

func isModelKey(keys []modelKey, name string) bool {
	return slices.ContainsFunc(keys, func(key modelKey) bool { return key.name == name })
}

// acceptedForm answers the form of the key called name. For a name that is no
// key of the format it answers the keys themselves.
func acceptedForm(keys []modelKey, name string) string {
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		if key.name == name {
			return key.form
		}
		names = append(names, key.name)
	}
	return "each of the keys " + strings.Join(names, ", ") + " at most once, in lowercase"
}

func faultOfKey(name, found string) *modelFault {
	return &modelFault{key: name, found: found, accepted: acceptedForm(modelKeys, name)}
}

// faultOfValue is the fault of a stated value that breaks the form of its key.
func faultOfValue(name, value string) *modelFault {
	return faultOfKey(name, statement(value))
}

// statement says what a key states, for the found part of a fault.
func statement(value string) string {
	return "It states " + quoteStated(value)
}

func faultOfRepeat(name, value string) *modelFault {
	return faultOfKey(name, "It lists "+quoteStated(value)+" twice")
}

// readModel reads the file of the model called name through every rule of the
// format, in the order the format gives them.
func readModel(name string, profiles *kernelProfileNames) (hardwareModel, *modelFault) {
	if fault := checkModelName(name); fault != nil {
		return hardwareModel{}, fault
	}
	data, fault := readModelFile(modelPath(name))
	if fault != nil {
		return hardwareModel{}, fault
	}
	file, fault := decodeModelFile(data)
	if fault != nil {
		return hardwareModel{}, fault
	}
	model, fault := buildModel(name, file, profiles)
	if fault != nil {
		return hardwareModel{}, fault
	}
	if fault := checkModelKeysAgree(&model); fault != nil {
		return hardwareModel{}, fault
	}
	return model, nil
}

func checkModelName(name string) *modelFault {
	if name == genericModelName {
		return &modelFault{
			found:    "The name generic stands for having no hardware model",
			accepted: "any other model name",
		}
	}
	if !validKernelProfileRe.MatchString(name) {
		return &modelFault{
			found:    "The file name breaks the model name rule",
			accepted: "<name>" + modelSuffix + ", where the name holds lowercase letters, digits and hyphens and starts with a letter or a digit",
		}
	}
	return nil
}

// readModelFile reads the file at path, never more than one byte past the size
// bound. The entry is checked before it is opened, because opening a named pipe
// would wait for a writer.
func readModelFile(path string) ([]byte, *modelFault) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, faultOfRead(err)
	}
	if !info.Mode().IsRegular() {
		return nil, &modelFault{
			found:    "The entry is not a regular file",
			accepted: "a regular file, and no directory, symbolic link or device",
		}
	}
	file, err := os.Open(path) //nolint:gosec // G304: an entry of the model directory whose name passed the name rule.
	if err != nil {
		return nil, faultOfRead(err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, modelFileMaxBytes+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, faultOfRead(err)
	}
	if len(data) > modelFileMaxBytes {
		return nil, &modelFault{
			found:    "The file is too large",
			accepted: "a file of at most " + strconv.Itoa(modelFileMaxBytes) + " bytes",
		}
	}
	return data, nil
}

func faultOfRead(err error) *modelFault {
	return &modelFault{
		found:    "The file cannot be read",
		accepted: "a regular file the builder can read",
		cause:    err,
	}
}

// modelFile is a model file as its JSON states it. A nil field is a key the
// file leaves out.
type modelFile struct {
	Description   *string           `json:"description"`
	Arch          *string           `json:"arch"`
	KernelProfile *string           `json:"kernel-profile"`
	Firmware      []string          `json:"firmware"`
	DTB           *string           `json:"dtb"`
	Drivers       []json.RawMessage `json:"drivers"`
	ONIEPlatforms []string          `json:"onie-platforms"`
	Console       *string           `json:"console"`
	BIOSVersion   *string           `json:"bios-version"`
	VPPPlatform   *string           `json:"vpp-platform"`

	// driverEntries are the entries of Drivers, each decoded on its own so that
	// a fault can name the entry's position.
	driverEntries []modelFileDriver
}

// modelFileDriver is one driver entry as its JSON states it.
type modelFileDriver struct {
	Symbol *string `json:"symbol"`
	Kind   *string `json:"kind"`
}

// jsonField is one key of a JSON object and its undecoded value.
type jsonField struct {
	key   string
	value json.RawMessage
}

// readJSONObject reads the object data opens with, key by key and in the order
// it states them, repeated keys included. It answers the offset the object ends
// at. The decoder consumes data at each step, which bounds the loop.
func readJSONObject(data []byte) (fields []jsonField, end int64, err error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil {
		return nil, 0, err
	}
	if opening != json.Delim('{') {
		return nil, 0, errNotJSONObject
	}
	// Token alone finds the end: More would turn the end of a file that is cut
	// short into a syntax error.
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, 0, err
		}
		if token == json.Delim('}') {
			return fields, decoder.InputOffset(), nil
		}
		key, isString := token.(string)
		if !isString {
			return nil, 0, errNotJSONObject
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, 0, err
		}
		fields = append(fields, jsonField{key: key, value: value})
	}
}

// decodeModelFile decodes the one JSON object data has to hold. It checks the
// keys and the JSON types, and leaves each value's own form to buildModel.
func decodeModelFile(data []byte) (*modelFile, *modelFault) {
	// The JSON decoder would replace such a byte and say nothing.
	if !utf8.Valid(data) {
		return nil, &modelFault{found: "The file is not JSON: it holds bytes that are not UTF-8", accepted: modelObjectForm}
	}
	if len(bytes.Trim(data, jsonWhiteSpace)) == 0 {
		return nil, &modelFault{found: "The file is empty and does not hold a JSON object", accepted: modelObjectForm}
	}
	fields, end, err := readJSONObject(data)
	switch {
	case err == nil:
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return nil, &modelFault{found: "The file ends too early and does not hold a JSON object", accepted: modelObjectForm}
	default:
		return nil, &modelFault{found: "The file does not hold a JSON object", accepted: modelObjectForm, cause: err}
	}
	if fault := checkKeySpelling(fields, modelKeys); fault != nil {
		return nil, fault
	}
	if fault := checkDriverKeySpelling(fields); fault != nil {
		return nil, fault
	}

	file := &modelFile{}
	if fault := decodeStrictly(data[:end], fields, modelKeys, file); fault != nil {
		return nil, fault
	}
	if fault := checkLists(fields); fault != nil {
		return nil, fault
	}
	for i, entry := range file.Drivers {
		driver, fault := decodeDriver(entry)
		if fault != nil {
			fault.driver = i + 1
			return nil, fault
		}
		file.driverEntries = append(file.driverEntries, driver)
	}

	if len(bytes.Trim(data[end:], jsonWhiteSpace)) != 0 {
		return nil, &modelFault{found: "The file holds more text after its JSON object", accepted: modelObjectForm}
	}
	return file, nil
}

// checkKeySpelling refuses a key stated twice, and one that is a key of the
// format in another letter case. The JSON decoder would take both.
func checkKeySpelling(fields []jsonField, keys []modelKey) *modelFault {
	stated := make(map[string]bool, len(fields))
	for _, field := range fields {
		for _, key := range keys {
			if field.key == key.name {
				continue
			}
			if strings.EqualFold(field.key, key.name) {
				return &modelFault{
					key:      field.key,
					found:    "The key differs in letter case from " + strconv.Quote(key.name),
					accepted: acceptedForm(keys, field.key),
				}
			}
		}
		if stated[field.key] {
			return &modelFault{
				key:      field.key,
				found:    "The key is stated twice in one object",
				accepted: "the key stated once, with " + acceptedForm(keys, field.key),
			}
		}
		stated[field.key] = true
	}
	return nil
}

// checkDriverKeySpelling is checkKeySpelling for each driver entry. A list or
// an entry of another JSON type has no key to check here, and its decoding
// refuses it.
func checkDriverKeySpelling(fields []jsonField) *modelFault {
	for _, field := range fields {
		if field.key != modelKeyDrivers {
			continue
		}
		var entries []json.RawMessage
		if json.Unmarshal(field.value, &entries) != nil {
			return nil
		}
		for i, entry := range entries {
			entryFields, _, err := readJSONObject(entry)
			if err != nil {
				continue
			}
			if fault := checkKeySpelling(entryFields, driverKeys); fault != nil {
				fault.driver = i + 1
				return fault
			}
		}
	}
	return nil
}

// decodeStrictly decodes object, whose keys are fields, into target. It refuses
// a null, a key that is not one of keys, and a value of the wrong JSON type.
func decodeStrictly(object []byte, fields []jsonField, keys []modelKey, target any) *modelFault {
	decoder := json.NewDecoder(bytes.NewReader(object))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)

	// The decoder reads a null as a key left out, and names an unknown key in
	// its message alone, so both are looked up in the fields.
	for _, field := range fields {
		if !isModelKey(keys, field.key) {
			return &modelFault{key: field.key, found: "The key is not one of the format", accepted: acceptedForm(keys, field.key)}
		}
		if string(field.value) == jsonNull {
			return &modelFault{key: field.key, found: "It states null", accepted: acceptedForm(keys, field.key) + ", or the key left out"}
		}
	}
	if err == nil {
		return nil
	}
	if typeErr, isType := errors.AsType[*json.UnmarshalTypeError](err); isType {
		// The field is a path from the object: a list's element follows its key.
		key, _, _ := strings.Cut(typeErr.Field, ".")
		return &modelFault{key: key, found: "The value has the wrong JSON type", accepted: acceptedForm(keys, key)}
	}
	return &modelFault{found: "The file cannot be decoded", accepted: modelObjectForm, cause: err}
}

// checkLists refuses an empty list and a null inside a list: leaving the key out
// is the one way to state nothing, and the JSON decoder reads a null entry as an
// empty string. It reads the lists in the order of the format, not of the file.
//
// The fields MUST have passed decodeStrictly, so a list stands only where the
// format has one.
func checkLists(fields []jsonField) *modelFault {
	for _, key := range modelKeys {
		at := slices.IndexFunc(fields, func(field jsonField) bool { return field.key == key.name })
		if at < 0 {
			continue
		}
		var entries []json.RawMessage
		if json.Unmarshal(fields[at].value, &entries) != nil {
			continue // The key takes a string.
		}
		if len(entries) == 0 {
			return faultOfKey(key.name, "The list is empty")
		}
		for i, entry := range entries {
			if string(entry) == jsonNull {
				return faultOfKey(key.name, "The list holds null, as its entry "+strconv.Itoa(i+1))
			}
		}
	}
	return nil
}

func decodeDriver(entry json.RawMessage) (modelFileDriver, *modelFault) {
	var driver modelFileDriver
	fields, _, err := readJSONObject(entry)
	if err != nil {
		return driver, &modelFault{found: "The entry is not a JSON object", accepted: "an object that holds a symbol and a kind"}
	}
	fault := decodeStrictly(entry, fields, driverKeys, &driver)
	return driver, fault
}

var (
	modelDTBRe         = regexp.MustCompile(`^[a-zA-Z0-9._-]+\.dtb$`)
	modelBIOSVersionRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	driverSymbolRe     = regexp.MustCompile(`^[A-Z0-9_]+$`)
	// The first hyphen ends the architecture and the last -r opens the revision.
	oniePlatformRe = regexp.MustCompile(`^[a-zA-Z0-9_]+-[a-zA-Z0-9][a-zA-Z0-9_-]*-r\d+$`)
)

// buildModel checks each value against the form of its key and builds the model
// from them. The rules between two keys are checkModelKeysAgree's.
func buildModel(name string, file *modelFile, profiles *kernelProfileNames) (hardwareModel, *modelFault) {
	model := hardwareModel{name: name}

	if file.Description == nil {
		return hardwareModel{}, faultOfKey(modelKeyDescription, keyMissing)
	}
	if fault := checkDescription(*file.Description); fault != nil {
		return hardwareModel{}, fault
	}
	model.description = *file.Description

	if file.Arch == nil {
		return hardwareModel{}, faultOfKey(modelKeyArch, keyMissing)
	}
	switch *file.Arch {
	case archAMD64, archARM64:
		model.arch = *file.Arch
	default:
		return hardwareModel{}, faultOfValue(modelKeyArch, *file.Arch)
	}

	if file.KernelProfile != nil {
		if fault := checkKernelProfile(*file.KernelProfile, profiles); fault != nil {
			return hardwareModel{}, fault
		}
		model.kernelProfile = *file.KernelProfile
	}

	for _, stated := range file.Firmware {
		mode, isMode := parseFirmwareMode(stated)
		if !isMode {
			return hardwareModel{}, faultOfValue(modelKeyFirmware, stated)
		}
		if slices.Contains(model.firmware, mode) {
			return hardwareModel{}, faultOfRepeat(modelKeyFirmware, stated)
		}
		model.firmware = append(model.firmware, mode)
	}

	if file.DTB != nil {
		if !matchesWithin(modelDTBRe, *file.DTB, modelDTBMaxChars) {
			return hardwareModel{}, faultOfValue(modelKeyDTB, *file.DTB)
		}
		model.dtb = *file.DTB
	}

	drivers, fault := buildDrivers(file.driverEntries)
	if fault != nil {
		return hardwareModel{}, fault
	}
	model.drivers = drivers

	for _, platform := range file.ONIEPlatforms {
		if !oniePlatformRe.MatchString(platform) {
			return hardwareModel{}, faultOfValue(modelKeyONIEPlatforms, platform)
		}
		if slices.Contains(model.oniePlatforms, platform) {
			return hardwareModel{}, faultOfRepeat(modelKeyONIEPlatforms, platform)
		}
		model.oniePlatforms = append(model.oniePlatforms, platform)
	}

	if file.Console != nil {
		console, isConsole := parseSerialConsole(*file.Console)
		if !isConsole {
			return hardwareModel{}, faultOfValue(modelKeyConsole, *file.Console)
		}
		model.console = console
	}

	if file.BIOSVersion != nil {
		if !matchesWithin(modelBIOSVersionRe, *file.BIOSVersion, modelBIOSVersionMaxChars) {
			return hardwareModel{}, faultOfValue(modelKeyBIOSVersion, *file.BIOSVersion)
		}
		model.biosVersion = *file.BIOSVersion
	}

	if file.VPPPlatform != nil {
		if !matchesWithin(validKernelProfileRe, *file.VPPPlatform, modelVPPPlatformMaxChars) {
			return hardwareModel{}, faultOfValue(modelKeyVPPPlatform, *file.VPPPlatform)
		}
		model.vppPlatform = *file.VPPPlatform
	}
	return model, nil
}

// matchesWithin answers whether text matches form and is at most limit long.
// Every form it is given admits ASCII alone, so a byte is a character.
func matchesWithin(form *regexp.Regexp, text string, limit int) bool {
	return len(text) <= limit && form.MatchString(text)
}

// checkDescription holds the description to a text that a terminal shows as it
// is written, on one line. Beside the control characters of category Cc, a
// format character (Cf) can reorder or hide text, and Zl and Zp end a line.
func checkDescription(description string) *modelFault {
	length := utf8.RuneCountInString(description)
	if length == 0 {
		return faultOfKey(modelKeyDescription, "It is empty")
	}
	if length > modelDescriptionMaxChars {
		return faultOfKey(modelKeyDescription, "It holds "+strconv.Itoa(length)+" characters")
	}
	for _, char := range description {
		// The JSON decoder writes it for half of a surrogate pair, such as \ud83d.
		if char == utf8.RuneError {
			return faultOfKey(modelKeyDescription, "It holds U+FFFD, which stands for a broken character or a broken \\u escape")
		}
		if unicode.In(char, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return faultOfKey(modelKeyDescription, "It holds the control character "+strconv.QuoteRuneToASCII(char))
		}
	}
	return nil
}

func checkKernelProfile(profile string, profiles *kernelProfileNames) *modelFault {
	if profiles.err != nil {
		fault := faultOfKey(modelKeyKernelProfile, "It cannot be looked up, because the kernel profiles cannot be read")
		fault.repair = "Make " + kernelInstallerConfigDir + " a directory the builder can read"
		fault.cause = profiles.err
		return fault
	}
	if !slices.Contains(profiles.names, profile) {
		return faultOfKey(modelKeyKernelProfile, statement(profile)+", which names no kernel profile")
	}
	return nil
}

func parseFirmwareMode(stated string) (firmwareMode, bool) {
	switch stated {
	case firmwareBIOSWord:
		return firmwareBIOS, true
	case firmwareUEFIWord:
		return firmwareUEFI, true
	case firmwareUBootWord:
		return firmwareUBoot, true
	default:
		return firmwareUnspecified, false
	}
}

func parseDriverKind(stated string) (driverKind, bool) {
	switch stated {
	case driverBootCriticalWord:
		return driverBootCritical, true
	case driverNICWord:
		return driverNIC, true
	default:
		return driverKindUnspecified, false
	}
}

func buildDrivers(entries []modelFileDriver) ([]modelDriver, *modelFault) {
	drivers := make([]modelDriver, 0, len(entries))
	symbols := make(map[string]bool, len(entries))
	for i, entry := range entries {
		refuse := func(key, found string) *modelFault {
			return &modelFault{driver: i + 1, key: key, found: found, accepted: acceptedForm(driverKeys, key)}
		}
		if entry.Symbol == nil {
			return nil, refuse(driverKeySymbol, keyMissing)
		}
		symbol := *entry.Symbol
		if strings.HasPrefix(symbol, "CONFIG_") {
			return nil, refuse(driverKeySymbol, statement(symbol)+", with the prefix")
		}
		if !driverSymbolRe.MatchString(symbol) {
			return nil, refuse(driverKeySymbol, statement(symbol))
		}
		if symbols[symbol] {
			return nil, refuse(driverKeySymbol, "An earlier entry states "+quoteStated(symbol)+" too")
		}
		if entry.Kind == nil {
			return nil, refuse(driverKeyKind, keyMissing)
		}
		kind, isKind := parseDriverKind(*entry.Kind)
		if !isKind {
			return nil, refuse(driverKeyKind, statement(*entry.Kind))
		}
		symbols[symbol] = true
		drivers = append(drivers, modelDriver{symbol: symbol, kind: kind})
	}
	return drivers, nil
}

// checkModelKeysAgree refuses a model whose keys contradict each other. Each
// value has already passed its own form.
func checkModelKeysAgree(model *hardwareModel) *modelFault {
	hasUBoot := slices.Contains(model.firmware, firmwareUBoot)
	if hasUBoot && model.arch != archARM64 {
		return faultOfKey(modelKeyFirmware, "It lists u-boot, which needs arch arm64, and arch is "+model.arch)
	}
	if model.dtb != "" && !hasUBoot {
		return faultOfKey(modelKeyDTB, "It needs u-boot in firmware, which does not list it")
	}
	for _, platform := range model.oniePlatforms {
		if model.arch != archAMD64 {
			return faultOfKey(modelKeyONIEPlatforms, "It needs arch amd64, and arch is "+model.arch)
		}
		if !strings.HasPrefix(platform, onieAMD64Prefix) {
			return faultOfKey(modelKeyONIEPlatforms, statement(platform)+", and arch amd64 needs strings that start with "+onieAMD64Prefix)
		}
	}
	if model.console.device == consoleTTYAMA && model.arch != archARM64 {
		return faultOfKey(modelKeyConsole, statement(model.console.text)+", which needs arch arm64, and arch is "+model.arch)
	}
	return nil
}

// find answers the well-formed model called name.
func (s *modelScan) find(name string) (*hardwareModel, bool) {
	for i := range s.models {
		if s.models[i].name == name {
			return &s.models[i], true
		}
	}
	return nil, false
}

// refused answers whether the file of the model called name is malformed.
func (s *modelScan) refused(name string) bool {
	for i := range s.malformed {
		if s.malformed[i].name == name {
			return true
		}
	}
	return false
}

// names answers every name a command accepts: generic, then the well-formed
// models in their sorted order.
func (s *modelScan) names() []string {
	names := make([]string, 0, len(s.models)+1)
	names = append(names, genericModelName)
	for i := range s.models {
		names = append(names, s.models[i].name)
	}
	return names
}
