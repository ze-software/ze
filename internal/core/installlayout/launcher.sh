#!/bin/sh
# Design: docs/architecture/appliance/release-build.md -- versioned install launcher
#
# Single declaration of the Ze versioned-install launcher. The release build
# places these exact bytes at <prefix>/bin/ze in the tarball, DEB, RPM and
# Homebrew keg, and ze doctor compares the installed launcher against this file.
#
# Contract with a version directory (AC-41):
#   1. A real (non-symlink) directory under <prefix>/lib/ze named YY.WW.DR
#      (matching internal/core/version.ParseRelease).
#   2. A regular, non-symlink, executable file named ze inside that directory.
#   3. One environment variable, ZE_VERSION, exported with the chosen release.
#
# Contract for complete removal: `ze uninstall all` of the chosen version exits
# $ze_removal_complete once it has finished a real removal, and only then does
# this launcher delete the versions and itself. Success (0) also answers a dry
# run and a request for help, and it is what a version older than this contract
# answers, so it deletes nothing. The launcher never reads the program's flags.
# On that call alone it says which status it waits for, in ZE_REMOVAL_REPORT. A
# version that does not find the variable refuses, because an older launcher
# deletes on success.
#
# This launcher performs NO owner and NO caller identity checks (N-6 (b), AC-54).
set -eu

# installlayout.ExitRemovalComplete holds the same value.
ze_removal_complete=10

# The versions stand beside the launcher itself, so a symbolic link that leads to
# it is followed first. The kernel already followed the same chain to start this
# script, so the chain ends.
ze_launcher_path=$0
while [ -L "$ze_launcher_path" ]; do
	ze_link=$(readlink "$ze_launcher_path")
	case "$ze_link" in
	/*) ze_launcher_path=$ze_link ;;
	*) ze_launcher_path="$(dirname "$ze_launcher_path")/$ze_link" ;;
	esac
done
ze_launcher_dir=$(CDPATH= cd -P "$(dirname "$ze_launcher_path")" && pwd -P)
ze_launcher_name=$(basename "$ze_launcher_path")
if [ "$ze_launcher_dir" = "/" ]; then
	ze_launcher_path="/$ze_launcher_name"
else
	ze_launcher_path="$ze_launcher_dir/$ze_launcher_name"
fi

case "$ze_launcher_dir" in
/bin)
	ze_prefix="/"
	ze_home="/lib/ze"
	;;
*/bin)
	ze_prefix=${ze_launcher_dir%/bin}
	ze_home="$ze_prefix/lib/ze"
	;;
*)
	ze_prefix=$(dirname "$ze_launcher_dir")
	if [ "$ze_prefix" = "/" ]; then
		ze_home="/lib/ze"
	else
		ze_home="$ze_prefix/lib/ze"
	fi
	;;
esac

# Prints $1 as one shell word, for a command the operator pastes.
quote_path() {
	ze_quote="'"
	ze_q_rest=$1
	ze_q_word=""
	while :; do
		case "$ze_q_rest" in
		*"$ze_quote"*)
			ze_q_head=${ze_q_rest%%"$ze_quote"*}
			ze_q_word="$ze_q_word$ze_q_head'\\''"
			ze_q_rest=${ze_q_rest#*"$ze_quote"}
			;;
		*) break ;;
		esac
	done
	printf '%s\n' "'$ze_q_word$ze_q_rest'"
}

# True when $1 is a valid Ze release name YY.WW.DR, matching
# internal/core/version.ParseRelease: exactly 8 characters, WW from 01 to the
# last ISO 8601 week of ISO year 20YY (52 or 53), D the ISO weekday 1-7, R 0-9.
is_valid_release() {
	case "$1" in
	[0-9][0-9].[0-9][0-9].[0-9][0-9]) ;;
	*) return 1 ;;
	esac

	ze_vr_yy=${1%%.*}
	ze_vr_rest=${1#*.}
	ze_vr_ww=${ze_vr_rest%%.*}
	ze_vr_nn=${ze_vr_rest#*.}

	case "$ze_vr_nn" in
	[1-7][0-9]) ;;
	*) return 1 ;;
	esac
	case "$ze_vr_ww" in
	0[1-9] | [1-4][0-9] | 5[0-2]) return 0 ;;
	53) ;;
	*) return 1 ;;
	esac

	# ISO year Y has 53 weeks when p(Y) is 4 or p(Y-1) is 3, where
	# p(Y) = (Y + Y/4 - Y/100 + Y/400) mod 7: 1 January is then a Thursday,
	# or a Wednesday of a leap year.
	ze_vr_y=$((2000 + ${ze_vr_yy#0}))
	ze_vr_p=$(((ze_vr_y + ze_vr_y / 4 - ze_vr_y / 100 + ze_vr_y / 400) % 7))
	[ "$ze_vr_p" -ne 4 ] || return 0
	ze_vr_y=$((ze_vr_y - 1))
	ze_vr_p=$(((ze_vr_y + ze_vr_y / 4 - ze_vr_y / 100 + ze_vr_y / 400) % 7))
	[ "$ze_vr_p" -eq 3 ]
}

# True when valid release $1 is strictly newer than valid release $2. Every
# field has a fixed width, so the names with their dots removed compare as
# decimal numbers; leading zeros are stripped to stay octal-safe in POSIX sh.
release_gt() {
	ze_a_rest=${1#*.}
	ze_a=${1%%.*}${ze_a_rest%%.*}${ze_a_rest#*.}
	ze_a=${ze_a#"${ze_a%%[!0]*}"}
	ze_b_rest=${2#*.}
	ze_b=${2%%.*}${ze_b_rest%%.*}${ze_b_rest#*.}
	ze_b=${ze_b#"${ze_b%%[!0]*}"}
	[ "${ze_a:-0}" -gt "${ze_b:-0}" ]
}

# True when the path $1 is a version: a directory named as a release, with a
# runnable ze in it.
holds_version() {
	is_valid_release "${1##*/}" || return 1
	holds_program "$1"
}

# True when $1 is a real directory with a runnable ze in it, whatever its name.
holds_program() {
	[ -d "$1" ] || return 1
	[ ! -L "$1" ] || return 1
	[ -f "$1/ze" ] || return 1
	[ ! -L "$1/ze" ] || return 1
	[ -x "$1/ze" ] || return 1
}

# True when $1 names a valid, runnable version directory under $ze_home.
is_installed_version() {
	is_valid_release "$1" || return 1
	holds_version "$ze_home/$1"
}

# True while the process with number $1 runs. The process of another account
# answers "not permitted", which also means that it runs.
process_runs() {
	ze_kill=$(LC_ALL=C kill -0 "$1" 2>&1) && return 0
	case "$ze_kill" in
	*[Nn]"ot permitted"*) return 0 ;;
	esac
	return 1
}

# Reads the path $1 of a replaced version, .replaced-<release>.<pid>, into
# $ze_old_rel and $ze_old_pid. False when the name has another form.
read_replaced() {
	ze_old_rel=${1##*/.replaced-}
	ze_old_pid=${ze_old_rel##*.}
	ze_old_rel=${ze_old_rel%.*}
	is_valid_release "$ze_old_rel" || return 1
	case "$ze_old_pid" in
	"" | *[!0-9]*) return 1 ;;
	esac
}

# An install that replaces a version renames the old one to
# .replaced-<release>.<pid>, and then the new one into place. A stop between the
# two leaves neither visible, so this puts the old one back once its process has
# ended. One that this user may not rename stays hidden (find_hidden).
restore_replaced() {
	for ze_replaced in "$ze_home"/.replaced-*; do
		read_replaced "$ze_replaced" || continue
		[ ! -e "$ze_home/$ze_old_rel" ] || continue
		[ ! -L "$ze_home/$ze_old_rel" ] || continue
		if [ "$ze_old_pid" != "$$" ] && process_runs "$ze_old_pid"; then
			continue
		fi
		mv "$ze_replaced" "$ze_home/$ze_old_rel" 2>/dev/null || :
	done
}

# Sets $ze_hidden to the newest replaced version whose release is not visible, or
# to that of release $1 when $1 is given, and to "" when there is none.
# $ze_hidden_rel is its release.
find_hidden() {
	ze_hidden=""
	ze_hidden_rel=""
	for ze_replaced in "$ze_home"/.replaced-*; do
		read_replaced "$ze_replaced" || continue
		if [ -n "${1:-}" ] && [ "$ze_old_rel" != "$1" ]; then
			continue
		fi
		[ ! -e "$ze_home/$ze_old_rel" ] || continue
		[ ! -L "$ze_home/$ze_old_rel" ] || continue
		holds_program "$ze_replaced" || continue
		if [ -z "$ze_hidden" ] || release_gt "$ze_old_rel" "$ze_hidden_rel"; then
			ze_hidden=$ze_replaced
			ze_hidden_rel=$ze_old_rel
		fi
	done
}

# Explains why $ze_hidden cannot be chosen, and prints how to put it back.
print_hidden_version() {
	printf '%s\n' "ze: Ze $ze_hidden_rel in $ze_home is hidden, because an installation that replaces it has not finished."
	printf '%s\n' "wait for that installation. If none runs, it was interrupted: the command below puts the version back."
	printf '%s\n' "fix: sudo mv $(quote_path "$ze_hidden") $(quote_path "$ze_home/$ze_hidden_rel")"
}

# Warns when $ze_chosen runs only because a newer version is hidden. A version
# that ZE_VERSION names was asked for, so it needs no warning. Only the start of a
# version calls this: the launcher's own install and removal choose a version to
# ask it one question, so a warning there would describe a start that is not made.
warn_hidden_version() {
	[ -z "${ZE_VERSION:-}" ] || return 0
	[ -n "$ze_hidden" ] || return 0
	release_gt "$ze_hidden_rel" "$ze_chosen" || return 0
	printf '%s\n' "ze: warning: Ze $ze_chosen runs instead of the newer Ze $ze_hidden_rel, which is hidden in $ze_home."
	printf '%s\n' "an installation that replaces Ze $ze_hidden_rel has not finished. Wait for it. If none runs, it was interrupted: the command below puts Ze $ze_hidden_rel back for the next start."
	printf '%s\n' "fix: sudo mv $(quote_path "$ze_hidden") $(quote_path "$ze_home/$ze_hidden_rel")"
}

# Puts back an interrupted replacement, then scans $ze_home and sets $ze_latest
# (newest valid release, or ""), $ze_installed (comma-separated list of valid
# installed releases) and $ze_hidden (find_hidden).
scan_versions() {
	ze_latest=""
	ze_installed=""
	ze_hidden=""
	ze_hidden_rel=""
	[ -d "$ze_home" ] || return 0
	restore_replaced
	find_hidden
	for ze_entry in "$ze_home"/*; do
		holds_version "$ze_entry" || continue
		ze_name=${ze_entry##*/}
		if [ -z "$ze_installed" ]; then
			ze_installed=$ze_name
		else
			ze_installed="$ze_installed, $ze_name"
		fi
		if [ -z "$ze_latest" ] || release_gt "$ze_name" "$ze_latest"; then
			ze_latest=$ze_name
		fi
	done
}

# Reads the package manager's marker. $ze_marker is absent, known, unknown or
# unreadable, and $ze_method is the value it holds, or "". A symbolic link is read
# through, as installlayout.InstallMethod does, and one that leads nowhere is
# unreadable.
read_install_method() {
	ze_method=""
	ze_marker=absent
	if [ "$ze_prefix" = "/" ]; then
		ze_method_file="/share/ze/install-method"
	else
		ze_method_file="$ze_prefix/share/ze/install-method"
	fi
	if [ ! -e "$ze_method_file" ] && [ ! -L "$ze_method_file" ]; then
		return 0
	fi
	ze_marker=unreadable
	[ -f "$ze_method_file" ] || return 0
	[ -r "$ze_method_file" ] || return 0
	ze_method=$(sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' "$ze_method_file" 2>/dev/null) || return 0
	case "$ze_method" in
	deb | rpm | homebrew) ze_marker=known ;;
	*) ze_marker=unknown ;;
	esac
}

# Refuses to install $ze_tarball under a marker that names no known package
# manager. The words are those of installlayout.InstallMethod.
refuse_marker() {
	ze_retry="sudo $(quote_path "$ze_launcher_path") install release $(quote_path "$ze_tarball")"
	if [ "$ze_marker" = unknown ]; then
		printf '%s\n' "ze: unknown install method $(quote_path "$ze_method") in $ze_method_file" >&2
		printf '%s\n' "expected deb, rpm, or homebrew in the install-method marker. Nothing was installed." >&2
	else
		printf '%s\n' "ze: cannot read install-method marker $ze_method_file" >&2
		printf '%s\n' "Ze requires a readable install-method marker to determine whether a package manager owns this installation. Nothing was installed." >&2
		if [ -f "$ze_method_file" ] && [ ! -r "$ze_method_file" ]; then
			printf '%s\n' "this user may not read the marker, and root may." >&2
			printf '%s\n' "fix: $ze_retry" >&2
			exit 1
		fi
	fi
	printf '%s\n' "if a package placed Ze here, reinstall that package. If none did, the command below removes the marker and installs the archive." >&2
	printf '%s\n' "fix: sudo rm -rf $(quote_path "$ze_method_file") && $ze_retry" >&2
	exit 1
}

# Prints the fix line for an empty Ze home, matching any install-method marker.
print_no_version_fix() {
	read_install_method
	case "$ze_method" in
	deb)
		printf '%s\n' "fix: sudo apt install --reinstall ze"
		;;
	rpm)
		printf '%s\n' "fix: sudo dnf reinstall ze"
		;;
	homebrew)
		printf '%s\n' "fix: brew reinstall ze"
		;;
	*)
		case "$(uname -s)" in
		Darwin) ze_archive="ze_<release>_darwin_<arch>.tar.gz" ;;
		*) ze_archive="ze_<release>_linux_<arch>.tar.gz" ;;
		esac
		case "$ze_prefix" in
		/ | /usr | /usr/local)
			printf '%s\n' "fix: sudo tar -C / -xzf $ze_archive"
			;;
		*)
			printf '%s\n' "fix: sudo tar -C $(quote_path "$ze_prefix") --strip-components=2 -xzf $ze_archive"
			;;
		esac
		;;
	esac
}

# Chooses the release into $ze_chosen, or exits 2 with an operator refusal.
# Passes the original invocation arguments so the ZE_VERSION refusal names
# the exact command that works without ZE_VERSION.
select_version() {
	scan_versions
	if [ -n "${ZE_VERSION:-}" ]; then
		if is_installed_version "$ZE_VERSION"; then
			ze_chosen=$ZE_VERSION
			return 0
		fi
		find_hidden "$ZE_VERSION"
		if [ -n "$ze_hidden" ]; then
			print_hidden_version >&2
			exit 2
		fi
		find_hidden
	fi
	if [ -z "$ze_latest" ] && [ -n "$ze_hidden" ]; then
		print_hidden_version >&2
		exit 2
	fi
	if [ -n "${ZE_VERSION:-}" ]; then
		if [ -n "$ze_installed" ]; then
			printf '%s\n' "ze: ZE_VERSION names '$ZE_VERSION', which is not installed in $ze_home." >&2
			printf '%s\n' "installed versions: $ze_installed" >&2
			if [ "$#" -gt 0 ]; then
				printf '%s\n' "fix: env -u ZE_VERSION ze $*" >&2
			else
				printf '%s\n' "fix: env -u ZE_VERSION ze" >&2
			fi
		else
			printf '%s\n' "ze: ZE_VERSION names '$ZE_VERSION', which is not installed in $ze_home (no Ze version is installed)." >&2
			print_no_version_fix >&2
		fi
		exit 2
	fi

	if [ -z "$ze_latest" ]; then
		printf '%s\n' "ze: no Ze version is installed in $ze_home." >&2
		printf '%s\n' "the launcher needs at least one release directory holding an executable ze binary." >&2
		print_no_version_fix >&2
		exit 2
	fi
	ze_chosen=$ze_latest
}

# True when any argument is -h or --help, the two spellings of a request for help
# (ai/rules/cli.md), so that the program answers it. -help is not a third: one dash
# introduces a cluster of short options. No removal and no extraction depends on
# this list: `uninstall version` passes any other spelling to the program's check,
# which refuses it, `install release` refuses it itself, and `uninstall all` does
# not ask.
has_help_flag() {
	for ze_arg in "$@"; do
		case "$ze_arg" in
		-h | --help) return 0 ;;
		esac
	done
	return 1
}

# Atomically hides one valid version directory under a dot-prefixed name and
# removes it so a half-removed directory is never visible as a version.
remove_version_dir() {
	ze_rm_rel=$1
	is_valid_release "$ze_rm_rel" || return 1
	ze_rm_dir="$ze_home/$ze_rm_rel"
	[ -d "$ze_rm_dir" ] || return 1
	[ ! -L "$ze_rm_dir" ] || return 1
	ze_rm_tmp="$ze_home/.removing-$ze_rm_rel.$$"
	mv "$ze_rm_dir" "$ze_rm_tmp"
	rm -rf "$ze_rm_tmp"
}

# Deletes every replaced copy of release $1, or refuses. The process number in the
# name does not matter here: another process can have the number by now, and a copy
# that stays would come back as release $1 at a later start.
remove_replaced() {
	for ze_left in "$ze_home/.replaced-$1".*; do
		if [ ! -e "$ze_left" ] && [ ! -L "$ze_left" ]; then
			continue
		fi
		ze_error=$(rm -rf "$ze_left" 2>&1) && continue
		printf '%s\n' "ze: Ze $1 was not removed, because its older copy $ze_left could not be deleted: $ze_error" >&2
		printf '%s\n' "an interrupted installation left that copy, and a later start would put it back as Ze $1. The command below deletes it and then removes Ze $1." >&2
		printf '%s\n' "fix: sudo rm -rf $(quote_path "$ze_left") && sudo $(quote_path "$ze_launcher_path") uninstall version $1" >&2
		exit 1
	done
}

# Removes what an interrupted run left hidden. Each name ends in the number of
# the process that made it, and one that still runs keeps its files. A replaced
# version goes only when the version that replaced it is installed.
clear_leftovers() {
	for ze_left in "$ze_home"/.installing-* "$ze_home"/.removing-* "$ze_home"/.replaced-* "$ze_launcher_dir"/.ze-installing-*; do
		[ -e "$ze_left" ] || continue
		ze_left_pid=${ze_left##*[!0-9]}
		[ -n "$ze_left_pid" ] || continue
		if [ "$ze_left_pid" != "$$" ] && process_runs "$ze_left_pid"; then
			continue
		fi
		case "${ze_left##*/}" in
		.replaced-*)
			read_replaced "$ze_left" || continue
			is_installed_version "$ze_old_rel" || continue
			;;
		esac
		rm -rf "$ze_left" || :
	done
}

# Refuses the command $1 when $ze_home is reached through a symbolic link. The
# versions there can stand beside another launcher, and two launchers over one
# set of versions would each remove or replace what the other one runs.
refuse_linked_home() {
	ze_real_home=$(CDPATH= cd -P "$ze_home" 2>/dev/null && pwd -P) || ze_real_home=""
	if [ -z "$ze_real_home" ]; then
		[ -L "$ze_home" ] || return 0
		ze_real_home=$(readlink "$ze_home")
	fi
	[ "$ze_real_home" != "$ze_home" ] || return 0
	printf '%s\n' "ze: refused, because $ze_home leads through a symbolic link to $ze_real_home." >&2
	ze_other="${ze_real_home%/lib/ze}/bin/ze"
	if [ "$ze_other" != "$ze_real_home/bin/ze" ] && [ -x "$ze_other" ]; then
		printf '%s\n' "the versions there belong to the launcher $ze_other, and this launcher would change them." >&2
		printf '%s\n' "fix: sudo $(quote_path "$ze_other") $1" >&2
	else
		printf '%s\n' "another installation can use the same directory, and this launcher would change its versions. Make $ze_home a real directory, then run this command again. The command below shows where the link leads." >&2
		printf '%s\n' "fix: cd $(quote_path "$ze_home") && pwd -P" >&2
	fi
	exit 1
}

# Refuses the archive $ze_tarball for the reason $1, before any version changed.
refuse_archive() {
	printf '%s\n' "ze: the archive '$ze_tarball' $1." >&2
	printf '%s\n' "nothing was installed, and every installed version is unchanged. Download the archive again before you retry." >&2
	printf '%s\n' "fix: ze install release <tarball>" >&2
	exit 1
}

# Refuses because the directory $1 could not be written. $2 is the message of the
# command that failed, and it decides the fix: sudo helps against a missing
# permission, and not against a full or read-only file system.
refuse_unwritable() {
	printf '%s\n' "ze: cannot write to $1: $2" >&2
	printf '%s\n' "installing a release adds a version to $ze_home and can replace the launcher in $ze_launcher_dir. Nothing was installed." >&2
	case "$2" in
	*"ermission denied"*)
		printf '%s\n' "fix: sudo $(quote_path "$ze_launcher_path") install release $(quote_path "$ze_tarball")" >&2
		;;
	*)
		printf '%s\n' "the file system can be full or mounted read-only. The command below shows it and its free space. Correct the cause, then install again." >&2
		printf '%s\n' "fix: df -h $(quote_path "$1")" >&2
		;;
	esac
	exit 1
}

# Refuses because the launcher of the archive could not be written to $ze_work,
# before any version changed.
refuse_launcher_copy() {
	printf '%s\n' "ze: cannot write the new launcher into $ze_launcher_dir. Nothing was installed." >&2
	printf '%s\n' "the message above names the cause, and every installed version is unchanged. The command below shows the free space. Correct the cause, then install again." >&2
	printf '%s\n' "fix: df -h $(quote_path "$ze_launcher_dir")" >&2
	exit 1
}

# Refuses because Ze $ze_new could not be renamed into place. What was installed
# before is still in place.
refuse_rename() {
	printf '%s\n' "ze: cannot place Ze $ze_new in $ze_home. Nothing was installed." >&2
	printf '%s\n' "the message of mv above names the cause, and every installed version is unchanged. The command below shows the file system. Correct the cause, then install again." >&2
	printf '%s\n' "fix: df -h $(quote_path "$ze_home")" >&2
	exit 1
}

# Refuses because the new Ze $ze_new could not be renamed into place, and the one
# it replaces could not be renamed back.
refuse_rollback() {
	printf '%s\n' "ze: Ze $ze_new could not be replaced, and the installed one could not be put back. Ze $ze_new is now hidden, so it does not start." >&2
	printf '%s\n' "the messages of mv above name the cause. The version that was installed is complete in $ze_old. Correct the cause, then run the command below, which puts it back." >&2
	printf '%s\n' "fix: sudo mv $(quote_path "$ze_old") $(quote_path "$ze_home/$ze_new")" >&2
	exit 1
}

# Copies $ze_tarball and the signature files beside it into $ze_work, and sets
# $ze_copy to the copy. Another user may be able to write the original, so the
# check and the extraction both read a copy that nobody else can reach. $ze_work
# stands beside the launcher and not in $ze_home, which the ze account owns.
copy_archive() {
	ze_work="$ze_launcher_dir/.ze-installing-$$"
	ze_stage="$ze_home/.installing-$$"
	clear_leftovers
	trap 'rm -rf "$ze_work" "$ze_stage"' EXIT
	trap 'exit 1' HUP INT TERM
	ze_error=$(LC_ALL=C mkdir -m 700 "$ze_work" 2>&1) || refuse_unwritable "$ze_launcher_dir" "$ze_error"

	ze_copy="$ze_work/${ze_tarball##*/}"
	ze_stem=${ze_tarball%.tar.gz}
	for ze_file in "$ze_tarball" "$ze_tarball.statement" "$ze_tarball.statement.sig" \
		"$ze_stem.ze-update.json" "$ze_stem.ze-update.json.sig"; do
		[ -f "$ze_file" ] || continue
		cp "$ze_file" "$ze_work/" && continue
		printf '%s\n' "ze: cannot copy '$ze_file' into $ze_launcher_dir. Nothing was installed." >&2
		printf '%s\n' "Ze checks and extracts a private copy, which is deleted afterwards. The file must be readable, and the disk needs room for a second copy of the archive and for the extracted version. The command below shows the free space." >&2
		printf '%s\n' "fix: df -h $(quote_path "$ze_launcher_dir")" >&2
		exit 1
	done
}

# Writes the launcher of $ze_copy to $ze_next_launcher, or leaves that file absent
# when the launcher in place has to stay. It comes straight from the private copy:
# the ze account owns the Ze home, so it could change a launcher staged there, and
# root runs the launcher. Both archive builders name the member exactly
# usr/local/bin/ze. An archive without it brings a version alone.
stage_launcher() {
	ze_next_launcher="$ze_work/.launcher"
	if [ -e "$ze_launcher_path" ]; then
		# An older launcher can lack a contract that a newer version relies on.
		find_hidden
		for ze_name in "$ze_latest" "$ze_hidden_rel"; do
			[ -n "$ze_name" ] || continue
			if release_gt "$ze_name" "$ze_new"; then
				return 0
			fi
		done
	fi
	tar -C "$ze_work" -tzf "$ze_copy" >"$ze_work/.members" || refuse_launcher_copy
	grep -qxF usr/local/bin/ze "$ze_work/.members" || return 0
	tar -C "$ze_work" -O -xzf "$ze_copy" usr/local/bin/ze >"$ze_next_launcher" || refuse_launcher_copy
	if [ ! -s "$ze_next_launcher" ]; then
		# A link has no bytes of its own, and it is no launcher.
		rm -f "$ze_next_launcher"
		return 0
	fi
	chmod 755 "$ze_next_launcher" || refuse_launcher_copy
}

# Places the version and the launcher of $ze_copy. Both are written complete
# under hidden names and then renamed, so an interrupted run never leaves a
# partial version that the launcher would choose. The version is staged in the Ze
# home, because the rename needs one file system.
place_release() {
	# The ze account must read what root places, whatever umask root has.
	umask 022
	ze_error=$(LC_ALL=C mkdir -p "$ze_home" 2>&1) || refuse_unwritable "$ze_prefix" "$ze_error"
	ze_error=$(LC_ALL=C mkdir "$ze_stage" 2>&1) || refuse_unwritable "$ze_home" "$ze_error"

	# Every member is stored below usr/local, which this prefix stands for.
	tar -C "$ze_stage" --strip-components=2 -xzf "$ze_copy" ||
		refuse_archive "could not be extracted into $ze_home. The message of tar above names the cause. If the disk is full, free some space first"
	ze_new=""
	for ze_entry in "$ze_stage/lib/ze"/*; do
		holds_version "$ze_entry" || continue
		[ -z "$ze_new" ] || refuse_archive "holds more than one Ze version"
		ze_new=${ze_entry##*/}
	done
	[ -n "$ze_new" ] || refuse_archive "holds no Ze version under usr/local/lib/ze"

	stage_launcher
	sync

	# The renames are short, and a stop between them hides the version until the
	# next start of this launcher, which puts it back (restore_replaced).
	trap '' HUP INT TERM
	ze_old="$ze_home/.replaced-$ze_new.$$"
	if [ -e "$ze_home/$ze_new" ] || [ -L "$ze_home/$ze_new" ]; then
		mv "$ze_home/$ze_new" "$ze_old" || refuse_rename
	fi
	if ! mv "$ze_stage/lib/ze/$ze_new" "$ze_home/$ze_new"; then
		if [ -e "$ze_old" ] || [ -L "$ze_old" ]; then
			mv "$ze_old" "$ze_home/$ze_new" || refuse_rollback
		fi
		refuse_rename
	fi
	if [ -e "$ze_next_launcher" ] && ! mv -f "$ze_next_launcher" "$ze_launcher_path"; then
		rm -rf "$ze_old" || :
		printf '%s\n' "ze: Ze $ze_new is installed in $ze_home, but its launcher could not be placed at $ze_launcher_path." >&2
		printf '%s\n' "the message of mv above names the cause. The launcher that was there is unchanged. Correct the cause, then run the command below, which installs both again." >&2
		printf '%s\n' "fix: sudo $(quote_path "$ze_launcher_path") install release $(quote_path "$ze_tarball")" >&2
		exit 1
	fi
	sync
	# A copy that stays goes with the next installation, or with its release.
	rm -rf "$ze_old" || :
}

# Intercepted launcher install function: ze install release <tarball>.
handle_install_release() {
	if [ "$#" -lt 3 ] || [ -z "${3:-}" ]; then
		printf '%s\n' "ze: install release requires a release tarball path." >&2
		printf '%s\n' "provide the path to a downloaded ze_<release>_<os>_<arch>.tar.gz archive." >&2
		printf '%s\n' "fix: ze install release <tarball>" >&2
		exit 1
	fi
	ze_tarball=$3
	case "$ze_tarball" in
	-*)
		printf '%s\n' "ze: install release takes no option, and '$ze_tarball' is one." >&2
		printf '%s\n' "nothing was installed. Give the path of a downloaded archive. When the name of the file starts with a dash, put ./ before it." >&2
		printf '%s\n' "fix: $(quote_path "$ze_launcher_path") install release --help" >&2
		exit 1
		;;
	esac
	if [ ! -f "$ze_tarball" ]; then
		printf '%s\n' "ze: release archive '$ze_tarball' does not exist." >&2
		printf '%s\n' "check the file path before installing." >&2
		printf '%s\n' "fix: ze install release <path-to-tarball>" >&2
		exit 1
	fi
	case "$ze_tarball" in
	/*) ;;
	*) ze_tarball="$(pwd)/$ze_tarball" ;;
	esac
	shift 3
	if [ "$#" -gt 0 ]; then
		printf '%s\n' "ze: install release takes one archive, and '$1' is an extra argument." >&2
		printf '%s\n' "nothing was installed." >&2
		printf '%s\n' "fix: sudo $(quote_path "$ze_launcher_path") install release $(quote_path "$ze_tarball")" >&2
		exit 1
	fi
	refuse_linked_home "install release $(quote_path "$ze_tarball")"

	scan_versions
	read_install_method
	if [ -n "$ze_latest" ]; then
		if [ -n "${ZE_VERSION:-}" ]; then
			select_version install release "$ze_tarball"
		else
			ze_chosen=$ze_latest
		fi
		if [ "$ze_marker" != absent ]; then
			# The program refuses a prefix that a package owns, and a marker it
			# cannot read or does not know, before it opens the archive. It names
			# the command that upgrades the package.
			ZE_VERSION=$ze_chosen "$ze_home/$ze_chosen/ze" install verify-release "$ze_tarball"
		fi
	else
		if [ -n "$ze_hidden" ]; then
			# Without this version nothing could check the archive.
			print_hidden_version >&2
			exit 1
		fi
		case "$ze_marker" in
		unknown | unreadable) refuse_marker ;;
		known)
			printf '%s\n' "ze: cannot install an archive over the Ze that a package placed in $ze_prefix." >&2
			printf '%s\n' "the package manager owns these files, and the version it placed is missing." >&2
			print_no_version_fix >&2
			exit 1
			;;
		esac
	fi

	case "$ze_prefix" in
	/ | /usr)
		printf '%s\n' "ze: cannot install an archive into $ze_prefix, which belongs to the distribution." >&2
		printf '%s\n' "a Ze that no package placed belongs in /usr/local. The command below puts it there and checks no signature, so check the archive first." >&2
		printf '%s\n' "fix: sudo tar -C / -xzf $(quote_path "$ze_tarball")" >&2
		exit 1
		;;
	esac

	copy_archive
	if [ -n "$ze_latest" ]; then
		ze_answer=0
		ZE_VERSION=$ze_chosen "$ze_home/$ze_chosen/ze" install verify-release "$ze_copy" || ze_answer=$?
		if [ "$ze_answer" -ne 0 ]; then
			printf '%s\n' "ze: nothing was installed from '$ze_tarball'." >&2
			printf '%s\n' "the check above read a copy in $ze_work, which is now deleted. Where it names a file there, correct the file of the same name beside your archive." >&2
			printf '%s\n' "fix: sudo $(quote_path "$ze_launcher_path") install release $(quote_path "$ze_tarball")" >&2
			exit "$ze_answer"
		fi
	else
		printf '%s\n' "ze: warning: this archive was not verified, because no installed Ze could check its signature." >&2
		printf '%s\n' "compare it with the signed checksums of its release before you start Ze." >&2
	fi
	place_release
	printf '%s\n' "To validate your configuration before restarting:"
	printf '%s\n' "  ZE_VERSION=$ze_new ze config validate --local <config-file>"
	exit 0
}

# Intercepted launcher uninstall function: ze uninstall version <release>.
handle_uninstall_version() {
	refuse_linked_home "uninstall version $(quote_path "${3:-<release>}")"
	select_version "$@"
	shift 2
	ZE_VERSION=$ze_chosen "$ze_home/$ze_chosen/ze" uninstall check-version "$@"
	ze_target_rel=${1:-}
	if ! is_valid_release "$ze_target_rel"; then
		printf '%s\n' "ze: refused to remove '$ze_target_rel': not a valid release name." >&2
		printf '%s\n' "fix: ze uninstall version <release>" >&2
		exit 1
	fi
	remove_replaced "$ze_target_rel"
	clear_leftovers
	remove_version_dir "$ze_target_rel"
	exit 0
}

# Intercepted launcher complete removal function: ze uninstall all [flags].
handle_uninstall_all() {
	refuse_linked_home "uninstall all"
	select_version "$@"
	shift 2
	ze_answer=0
	ZE_REMOVAL_REPORT=$ze_removal_complete ZE_VERSION=$ze_chosen \
		"$ze_home/$ze_chosen/ze" uninstall all "$@" || ze_answer=$?
	if [ "$ze_answer" -eq 0 ]; then
		printf '%s\n' "ze: the launcher deleted nothing. Every version is still installed." >&2
		printf '%s\n' "a dry run and a request for help always end this way." >&2
		printf '%s\n' "if you asked for the removal, Ze $ze_chosen is older than this launcher and may have removed only its service. First check with 'systemctl status ze.service' that the service is gone. Then run $(quote_path "$ze_launcher_path") uninstall version <release> for each release: $ze_installed. That leaves the launcher: delete the file $(quote_path "$ze_launcher_path") last." >&2
		exit 0
	fi
	if [ "$ze_answer" -ne "$ze_removal_complete" ]; then
		exit "$ze_answer"
	fi
	if [ -d "$ze_home" ]; then
		# A replaced version is a leftover only while its release is installed,
		# so this runs before the versions go.
		clear_leftovers
		# The program answered that no daemon runs, so no self-update does.
		rm -rf "$ze_home"/.staging-* "$ze_home"/.update-archive-* || :
		for ze_entry in "$ze_home"/*; do
			[ -d "$ze_entry" ] || continue
			[ ! -L "$ze_entry" ] || continue
			ze_name=${ze_entry##*/}
			is_valid_release "$ze_name" || continue
			remove_version_dir "$ze_name"
		done
		rmdir "$ze_home" 2>/dev/null || :
	fi
	rm -f "$ze_launcher_path"
	if [ -d "$ze_home" ]; then
		ze_rest=""
		for ze_entry in "$ze_home"/* "$ze_home"/.[!.]*; do
			if [ -e "$ze_entry" ] || [ -L "$ze_entry" ]; then
				ze_rest="$ze_rest ${ze_entry##*/}"
			fi
		done
		printf '%s\n' "ze: every version and the launcher are removed, but the directory $ze_home is still there." >&2
		if [ -n "$ze_rest" ]; then
			printf '%s\n' "it holds files that are not an installed Ze version:$ze_rest. Look at them, and delete the directory if nothing needs them." >&2
		else
			printf '%s\n' "it is empty, and this user may not delete it from its parent directory." >&2
		fi
		printf '%s\n' "fix: ls -A $(quote_path "$ze_home")" >&2
	fi
	exit 0
}

# Intercept launcher-owned install and uninstall verbs (Q-1 (a), Q-8 (a)).
if [ "$#" -eq 1 ] && [ "$1" = "uninstall" ]; then
	printf '%s\n' "ze: bare 'ze uninstall' is refused; specify whether to remove one release or the entire installation." >&2
	printf '%s\n' "use 'ze uninstall version <release>' to remove one release, or 'ze uninstall all' to remove every version, the launcher and the service." >&2
	printf '%s\n' "fix: ze uninstall version <release>   (or: ze uninstall all)" >&2
	exit 1
fi

if [ "$#" -ge 2 ] && [ "$1:$2" = "uninstall:all" ]; then
	handle_uninstall_all "$@"
fi

if [ "$#" -ge 2 ] && ! has_help_flag "$@"; then
	case "$1:$2" in
	install:release)
		handle_install_release "$@"
		;;
	uninstall:version)
		handle_uninstall_version "$@"
		;;
	esac
fi

select_version "$@"
warn_hidden_version >&2
ZE_VERSION=$ze_chosen
export ZE_VERSION
exec "$ze_home/$ze_chosen/ze" "$@"
