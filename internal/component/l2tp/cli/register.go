// Design: docs/architecture/api/commands.md — l2tp command ownership
//
// Register the `l2tp` root command with the importable command registry.
// This is the owner package: the offline L2TP CLI (packet decode, show) lives
// with internal/component/l2tp, not under cmd/ze.

// codegen:skip -- cmd/ze/dispatch_l2tp.go carries the import. The skip was made because
// the harness registered a `l2tp` SUITE root of its own and linked plugin/all, so
// a generated blank import put two `l2tp` roots in one binary and
// MustRegisterRootHandler panicked at init. Since the harness became
// `le test <name>` (spec-le-subject-first-command-tree, D-8) it registers
// no root, so that collision no longer exists; the skip stands until the
// composition root is regenerated without it.

package cli

import "github.com/ze-software/ze/internal/component/command/registry"

// commandL2TP is the root command name, and the daemon grammar token that
// follows the verb in every command this package forwards.
const commandL2TP = "l2tp"

// shortHelp is the one-line summary of `ze l2tp`, shown by `ze help` and on
// the command's own help page.
const shortHelp = "L2TP tools"

func init() {
	// The tunnel and session alternatives in Subs are a copy of the
	// `clear l2tp tunnel` and `clear l2tp session` children declared in
	// internal/component/l2tp/cmd/yang/ze-l2tp-cmd.yang, the source to change
	// first. They are copied because neither registry.Meta nor the command
	// package exposes the YANG command tree to an offline root: the only
	// loader, cli/client.YANGCommandTree, blank-imports plugin/all, which this
	// component package must not import. The usage lines in show.go and the
	// help page of main.go carry the same copy.
	registry.MustRegisterRootHandler(commandL2TP, func(_ *registry.RuntimeContext, args []string) int {
		return Run(args)
	}, registry.Meta{
		ShortHelp: shortHelp,
		Mode:      "offline",
		Section:   registry.SectionConfiguration,
		Subs:      "decode, show [--user] <query>, tunnel [--user] {id <id> | all}, session [--user] {id <id> | user <subscriber-name> | address <ipv4> | all}",
	})

	// Flag inventory for shell completion (registration over hardcoding).
	// Mirrors the FlagSet clientFlags declares in show.go for the three
	// daemon-forwarding verbs. Every other token these verbs take belongs to
	// the daemon grammar and is forwarded unchanged, so --user is the whole
	// client-side flag surface.
	userFlag := []registry.FlagSpec{
		{Name: "--user", Description: "SSH login username (overrides zefs super-admin)", ValueHint: registry.FlagValueNone},
	}
	registry.RegisterCommandFlags("l2tp show", userFlag)
	registry.RegisterCommandFlags("l2tp tunnel", userFlag)
	registry.RegisterCommandFlags("l2tp session", userFlag)
}
