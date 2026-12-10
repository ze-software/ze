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
# This launcher performs NO owner and NO caller identity checks (N-6 (b), AC-54).
set -eu

ze_launcher_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
ze_launcher_name=$(basename "$0")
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

case "$ze_prefix" in
/usr/local) ze_extract_root="/" ;;
*/usr/local) ze_extract_root=${ze_prefix%/usr/local} ;;
*) ze_extract_root="/" ;;
esac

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

# True when $1 names a valid, runnable version directory under $ze_home.
is_installed_version() {
	is_valid_release "$1" || return 1
	ze_cand="$ze_home/$1"
	[ -d "$ze_cand" ] || return 1
	[ ! -L "$ze_cand" ] || return 1
	[ -f "$ze_cand/ze" ] || return 1
	[ ! -L "$ze_cand/ze" ] || return 1
	[ -x "$ze_cand/ze" ] || return 1
}

# Scans $ze_home and sets $ze_latest (newest valid release, or "") and
# $ze_installed (comma-separated list of valid installed releases).
scan_versions() {
	ze_latest=""
	ze_installed=""
	[ -d "$ze_home" ] || return 0
	for ze_entry in "$ze_home"/*; do
		[ -d "$ze_entry" ] || continue
		[ ! -L "$ze_entry" ] || continue
		ze_name=${ze_entry##*/}
		is_valid_release "$ze_name" || continue
		[ -f "$ze_entry/ze" ] || continue
		[ ! -L "$ze_entry/ze" ] || continue
		[ -x "$ze_entry/ze" ] || continue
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

# Prints the fix line for an empty Ze home, matching any install-method marker.
print_no_version_fix() {
	ze_method=""
	if [ "$ze_prefix" = "/" ]; then
		ze_method_file="/share/ze/install-method"
	else
		ze_method_file="$ze_prefix/share/ze/install-method"
	fi
	if [ -f "$ze_method_file" ] && [ ! -L "$ze_method_file" ]; then
		ze_method=$(tr -d ' \t\r\n' <"$ze_method_file" 2>/dev/null || :)
	fi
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
		printf '%s\n' "fix: sudo tar -C / -xzf ze_<release>_linux_<arch>.tar.gz"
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

# True when any argument is a help flag so intercepted commands pass through.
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

# Intercepted launcher install function: ze install release <tarball>.
handle_install_release() {
	if [ "$#" -lt 3 ] || [ -z "${3:-}" ]; then
		printf '%s\n' "ze: install release requires a release tarball path." >&2
		printf '%s\n' "provide the path to a downloaded ze_<release>_<os>_<arch>.tar.gz archive." >&2
		printf '%s\n' "fix: ze install release <tarball>" >&2
		exit 1
	fi
	ze_tarball=$3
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

	scan_versions
	if [ -n "$ze_latest" ]; then
		if [ -n "${ZE_VERSION:-}" ]; then
			select_version install release "$ze_tarball" "$@"
		else
			ze_chosen=$ze_latest
		fi
		ZE_VERSION=$ze_chosen "$ze_home/$ze_chosen/ze" install verify-release "$ze_tarball" "$@"
	fi

	tar -C "$ze_extract_root" -xzf "$ze_tarball"
	exit 0
}

# Intercepted launcher uninstall function: ze uninstall version <release>.
handle_uninstall_version() {
	select_version "$@"
	shift 2
	ZE_VERSION=$ze_chosen "$ze_home/$ze_chosen/ze" uninstall check-version "$@"
	ze_target_rel=${1:-}
	if ! is_valid_release "$ze_target_rel"; then
		printf '%s\n' "ze: refused to remove '$ze_target_rel': not a valid release name." >&2
		printf '%s\n' "fix: ze uninstall version <release>" >&2
		exit 1
	fi
	remove_version_dir "$ze_target_rel"
	exit 0
}

# Intercepted launcher complete removal function: ze uninstall all [flags].
handle_uninstall_all() {
	select_version "$@"
	shift 2
	ZE_VERSION=$ze_chosen "$ze_home/$ze_chosen/ze" uninstall all "$@"
	if [ -d "$ze_home" ]; then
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
	exit 0
}

# Intercept launcher-owned install and uninstall verbs (Q-1 (a), Q-8 (a)).
if [ "$#" -eq 1 ] && [ "$1" = "uninstall" ]; then
	printf '%s\n' "ze: bare 'ze uninstall' is refused; specify whether to remove one release or the entire installation." >&2
	printf '%s\n' "use 'ze uninstall version <release>' to remove one release, or 'ze uninstall all' to remove every version, the launcher and the service." >&2
	printf '%s\n' "fix: ze uninstall version <release>   (or: ze uninstall all)" >&2
	exit 1
fi

if [ "$#" -ge 2 ] && ! has_help_flag "$@"; then
	case "$1:$2" in
	install:release)
		handle_install_release "$@"
		;;
	uninstall:version)
		handle_uninstall_version "$@"
		;;
	uninstall:all)
		handle_uninstall_all "$@"
		;;
	esac
fi

select_version "$@"
ZE_VERSION=$ze_chosen
export ZE_VERSION
exec "$ze_home/$ze_chosen/ze" "$@"
