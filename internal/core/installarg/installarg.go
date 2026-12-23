// Design: docs/architecture/appliance/on-device-installer.md -- shared reformat kernel argument
//
// Package installarg declares the single spelling of the operator's answer to
// "may the installer erase what this disk holds?" (an unusable persistent
// partition, or data that is not Ze's): the reformat parameter (ze.reformat / --reformat /
// service image-server reformat) so the ISO builder, image server, on-device
// installer, and ONIE installer agree on its name, three modes, defaults, and
// mapping into gptdisk.ReformatAnswer.
//
// Safe for concurrent use: no function holds state.
package installarg

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/gptdisk"
)

// The parameter, the flag, and the three answers.
//
// enumeration: gated by internal/plugins/imageserver:TestReformatValuesMatchTheModel
const (
	// Param is the kernel command-line key parsed by the installer.
	Param = "ze.reformat"
	// Flag is the CLI flag name accepted by ze appliance iso.
	Flag = "reformat"

	// ValueAccept authorizes erasing an unusable persistent partition, or a disk
	// that holds other data.
	ValueAccept = "accept"
	// ValueRefuse refuses to erase either of them.
	ValueRefuse = "refuse"
	// ValueAsk prompts interactively before erasing either when a TTY is attached,
	// and refuses immediately without hanging when no TTY is attached.
	ValueAsk = "ask"
)

// Mode is one of the three operator-facing reformat policies.
type Mode uint8

const (
	// ModeUnspecified is the zero value and is never produced by Parse.
	ModeUnspecified Mode = iota
	// ModeAccept authorizes erasing an unusable persistent partition, or a disk
	// that holds other data.
	ModeAccept
	// ModeRefuse refuses to erase either of them.
	ModeRefuse
	// ModeAsk prompts interactively before erasing either when a TTY is
	// attached, and refuses immediately otherwise.
	ModeAsk
)

// Defaults per surface (C-8).
const (
	DefaultKernel = ModeRefuse
	DefaultPXE    = ModeRefuse
	DefaultISO    = ModeAsk
)

// ErrInvalidMode is returned when a raw reformat value is not accept, refuse,
// or ask.
var ErrInvalidMode = errors.New("invalid reformat value")

// String returns the canonical spelling of m, or "" for ModeUnspecified.
func (m Mode) String() string {
	switch m {
	case ModeAccept:
		return ValueAccept
	case ModeRefuse:
		return ValueRefuse
	case ModeAsk:
		return ValueAsk
	case ModeUnspecified:
		return ""
	default:
		return ""
	}
}

// Parse parses a raw kernel command-line value. An empty string yields
// DefaultKernel (ModeRefuse), never ModeUnspecified.
func Parse(raw string) (Mode, error) {
	if raw == "" {
		return DefaultKernel, nil
	}
	switch raw {
	case ValueAccept:
		return ModeAccept, nil
	case ValueRefuse:
		return ModeRefuse, nil
	case ValueAsk:
		return ModeAsk, nil
	default:
		return ModeUnspecified, fmt.Errorf("%w %q: expected %s, %s, or %s", ErrInvalidMode, raw, ValueAccept, ValueRefuse, ValueAsk)
	}
}

// ParseFlag parses a CLI flag or config leaf value, returning defaultMode when
// raw is empty.
func ParseFlag(raw string, defaultMode Mode) (Mode, error) {
	if raw == "" {
		switch defaultMode {
		case ModeAccept, ModeRefuse, ModeAsk:
			return defaultMode, nil
		case ModeUnspecified:
			return ModeUnspecified, fmt.Errorf("%w: default mode is required", ErrInvalidMode)
		default:
			return ModeUnspecified, fmt.Errorf("%w: unknown default mode %d", ErrInvalidMode, defaultMode)
		}
	}
	return Parse(raw)
}

// ToReformatAnswer converts a decided Mode to gptdisk.ReformatAnswer. ModeAsk
// and ModeUnspecified return false because the caller must resolve them first.
func (m Mode) ToReformatAnswer() (gptdisk.ReformatAnswer, bool) {
	switch m {
	case ModeAccept:
		return gptdisk.ReformatAccept, true
	case ModeRefuse:
		return gptdisk.ReformatRefuse, true
	case ModeAsk, ModeUnspecified:
		return gptdisk.ReformatAnswerUnspecified, false
	default:
		return gptdisk.ReformatAnswerUnspecified, false
	}
}

// FormatCmdline formats m as "ze.reformat=<value>". ModeUnspecified formats as
// DefaultKernel.
func FormatCmdline(m Mode) string {
	switch m {
	case ModeAccept, ModeRefuse, ModeAsk:
		return Param + "=" + m.String()
	case ModeUnspecified:
		return Param + "=" + DefaultKernel.String()
	default:
		return Param + "=" + DefaultKernel.String()
	}
}
