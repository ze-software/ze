#!/bin/sh
# Download the lab's stripped Ze and the two lab configs from the nightly
# site, then start the homepage console's router first. Both daemons share
# guest loopback.
set -eu

# The nightly site as the guest reaches it: the host name the page maps to the
# nightly base URL, and Ze's directory on that site. The page answers plain
# HTTP on port 80 for this one name and refuses every other.
# TestNightlyHostNameAgrees compares nightly_host with the Go declaration the
# page renders.
nightly_host=nightly.ze-software.net
nightly_directory=ze

case "${1:-}" in
    '') mode=console ;;
    start) mode=start ;;
    *) echo "Usage: ze-lab [start]" >&2; exit 2 ;;
esac
if [ "$#" -gt 1 ]; then echo "Usage: ze-lab [start]" >&2; exit 2; fi

startup_message() {
    if [ "$mode" = start ]; then printf "$@"; fi
}
log_command() {
    if [ "$mode" = start ]; then
        printf '[%s UTC] + %s\n' "$(date -u +%H:%M:%S)" "$*"
    fi
}
trace() {
    log_command "$@"
    "$@"
}
trace export ZE_PLUGIN_STAGE_TIMEOUT=60s
trace export ZE_SSH_HANDSHAKE_TIMEOUT="${ZE_SSH_HANDSHAKE_TIMEOUT:-90s}"

# A reused PID can belong to another program. Check the exact argv before
# reusing its readiness file. Background routers get these absolute arguments.
running_router() {
    [ -f "/run/ze-lab-$1.pid" ] || return 1
    read -r pid < "/run/ze-lab-$1.pid" || return 1
    case $pid in ''|*[!0-9]*) return 1 ;; esac
    [ -r "/proc/$pid/cmdline" ] || return 1
    args=$(tr '\000' ' ' < "/proc/$pid/cmdline") || return 1
    [ "$args" = "/usr/bin/ze start /etc/ze-lab/$1/ze.conf " ]
}

# Connecting to an already-ready Ze1 must work while the launcher owns the
# startup lock for Ze2, and must never start or stop another daemon.
connect_ze1() {
    ZE_SSH_PASSWORD=lab exec /usr/bin/ze cli --remote 127.0.0.1:2200 --user lab
}
if [ "$mode" = console ] && running_router Ze1 && [ -f /run/ze-lab-Ze1.ready ]; then
    connect_ze1
fi
exec 9>/run/ze-lab.lock
if ! flock -n 9; then
    echo "The lab launcher is downloading Ze or starting Ze1. Select Startup log to follow it, then select Ze1 CLI." >&2
    exit 1
fi

# The files the nightly Ze directory publishes under these names
# (third_party/unkernel/nightly.py, ZE_LAB_ARCHIVE, ZE_LAB_CONFIGS and
# CHECKSUMS). The configs archive holds etc/ze-lab/Ze1/ze.conf and
# etc/ze-lab/Ze2/ze.conf. The Ze archive is the router lab's own: the arm64
# preview archive with its ze stripped of the debug sections, .symtab and
# .strtab, which no segment maps,
# which holds ze at its root. The full arm64 archive and its binary do not
# fit the guest's root tmpfs together while it unpacks, so the launcher never
# downloads it.
nightly_url=http://$nightly_host/$nightly_directory
checksums=SHA256SUMS
ze_archive=ze-linux-arm64-lab.tar.gz
config_archive=ze-lab-configs.tar.gz
# Downloads and the unpacked binary stay on the root file system with
# /usr/bin, so the binary is renamed into place. The record of a finished
# installation is written last: without it, the next start downloads again.
download_dir=/var/cache/ze-lab
installed=/run/ze-lab-installed.sha256
# Seconds wget waits to connect, for each line of the answer's head and for
# each read of its body (BusyBox wget -T; without it, 900). The page answers
# the connection at once and then waits on the browser's fetch, so an
# unreachable site fails the first download after one such wait.
download_timeout=20

# Hundredths of a second since boot. /proc/uptime prints two decimals.
uptime_cs() {
    read -r up_time unused < /proc/uptime
    printf '%s' "$((${up_time%%.*} * 100 + 1${up_time#*.} - 100))"
}
seconds_since() {
    elapsed_cs=$(($(uptime_cs) - $1))
    printf '%d.%02d' "$((elapsed_cs / 100))" "$((elapsed_cs % 100))"
}
# A byte count in megabytes to two decimals, rounded up as the homepage start
# card and the nightly pages round it, so a file that holds a byte never reads
# 0.00 MB.
megabytes() {
    mb_hundredths=$((($1 + 9999) / 10000))
    printf '%d.%02d' "$((mb_hundredths / 100))" "$((mb_hundredths % 100))"
}

# The base system's init brings eth0 up and asks for a DHCP lease in the
# background (/usr/lib/kw/net background, from /kw/lib/sysinit). "net wait"
# returns once that attempt has ended, and fails with its message when no
# lease came.
network() {
    if [ ! -e /sys/class/net/eth0 ]; then
        cat >&2 <<EOF
The lab's Linux guest has no network device, so it cannot download Ze. No router was started.
The page gives the guest one network route to the nightly site, and this guest was started without it.
Reload the page, then press Start lab.
EOF
        return 1
    fi
    log_command /usr/lib/kw/net wait
    if ! fetch_error=$(/usr/lib/kw/net wait 2>&1); then
        cat >&2 <<EOF
The lab's Linux guest got no network address: ${fetch_error:-no message}
Without it the guest cannot download Ze, so no router was started.
Press Start lab again to start a fresh guest.
EOF
        return 1
    fi
}

# Download one file of the nightly Ze directory whole. wget never gets -c, so
# it sends no Range or conditional header: the page forwards those to the
# site, which answers no CORS preflight for them.
download() {
    fetch_url=$nightly_url/$1
    fetch_start=$(uptime_cs)
    log_command wget -q -T "$download_timeout" -O "$download_dir/$1" "$fetch_url"
    if ! fetch_error=$(wget -q -T "$download_timeout" -O "$download_dir/$1" "$fetch_url" 2>&1); then
        cat >&2 <<EOF
Ze could not be downloaded from $fetch_url.
Error: ${fetch_error:-wget failed with no message}
The lab downloads Ze and its two configs from the nightly site at each start, so no router was started.
Open $fetch_url in a browser tab. When it loads, press Start lab again.
EOF
        return 1
    fi
    fetch_bytes=$(stat -c %s "$download_dir/$1")
    startup_message 'Downloaded %s from %s: %s MB (%s bytes) in %s s.\n' "$1" "$fetch_url" "$(megabytes "$fetch_bytes")" "$fetch_bytes" "$(seconds_since "$fetch_start")"
}

# Check an archive against its line of the nightly SHA256SUMS. Nothing is
# unpacked from either archive until both pass.
verify() {
    if ! fetch_expected=$(awk -v name="$1" '
        NF == 2 && $2 == name && length($1) == 64 && $1 !~ /[^0-9a-f]/ { print $1; found++ }
        END { exit (found != 1) }' "$download_dir/$checksums"); then
        cat >&2 <<EOF
$nightly_url/$checksums does not list exactly one SHA-256 for $1, so the archive cannot be checked. No router was started.
The nightly site may be in the middle of an update, or it answered with another page.
Open $nightly_url/$checksums in a browser tab to see what it serves, then press Start lab again.
EOF
        return 1
    fi
    printf '%s  %s\n' "$fetch_expected" "$1" > "$download_dir/$1.sha256"
    log_command sha256sum -c "$1.sha256"
    if (cd "$download_dir" && sha256sum -c "$1.sha256" >/dev/null 2>&1); then
        startup_message 'Verified %s: its SHA-256 matches %s.\n' "$1" "$checksums"
        return 0
    fi
    fetch_received=$(sha256sum "$download_dir/$1" 2>&1) || true
    cat >&2 <<EOF
$1 failed its checksum check, so nothing was unpacked and no router was started.
Expected SHA-256 (from $nightly_url/$checksums): $fetch_expected
Received SHA-256: ${fetch_received%% *}
The file changed or was cut short on its way to the lab. Press Start lab again to download it again.
EOF
    return 1
}

unpack_failed() {
    cat >&2 <<EOF
$1 passed its checksum check but could not be unpacked: ${fetch_error:-no message}
The guest may be out of memory, so no router was started.
Run free -m in the Linux shell to see the free memory, then press Start lab again.
EOF
}

# Keep the binary in the download directory until it runs and the configs
# unpack. A retry clears that directory before it needs room for another Ze.
install_ze() {
    fetch_start=$(uptime_cs)
    log_command tar -xzf "$download_dir/$ze_archive" -C "$download_dir/unpacked" ze
    if ! fetch_error=$(mkdir "$download_dir/unpacked" 2>&1 &&
        tar -xzf "$download_dir/$ze_archive" -C "$download_dir/unpacked" ze 2>&1); then
        unpack_failed "$ze_archive"
        return 1
    fi
    rm -f "$download_dir/$ze_archive"
    log_command "$download_dir/unpacked/ze" version --extended
    if ! fetch_details=$("$download_dir/unpacked/ze" version --extended 2>"$download_dir/version.err"); then
        cat >&2 <<EOF
The downloaded Ze does not run in the lab, so no router was started.
Error: $(cat "$download_dir/version.err")
Press Start lab again. If the same error comes back, report it with this log at https://github.com/ze-software/ze/issues
EOF
        return 1
    fi
    log_command tar -xzf "$download_dir/$config_archive" -C /
    if ! fetch_error=$(tar -xzf "$download_dir/$config_archive" -C / 2>&1); then
        unpack_failed "$config_archive"
        return 1
    fi
    if ! fetch_error=$(mv -f "$download_dir/unpacked/ze" /usr/bin/ze 2>&1); then
        unpack_failed "$ze_archive"
        return 1
    fi
    startup_message 'Unpacked /usr/bin/ze, /etc/ze-lab/Ze1/ze.conf and /etc/ze-lab/Ze2/ze.conf in %s s.\n' "$(seconds_since "$fetch_start")"
    # The binary reports its own identity: the first line is the release line
    # ("ze nightly-26.51.40 <commit> (built <date>)", the commit there when the
    # build stamped one), and the "commit:" line names the commit. The log
    # names the commit once, after the version:
    # "Ze version: ze nightly-26.51.40 (built <date>), commit <commit>".
    fetch_version=
    fetch_commit=
    while IFS= read -r fetch_line; do
        if [ -z "$fetch_version" ]; then
            fetch_version=$fetch_line
            continue
        fi
        case $fetch_line in
            '  commit:   '*) fetch_commit=${fetch_line#'  commit:   '}; fetch_commit=${fetch_commit%% *} ;;
        esac
    done <<EOF
$fetch_details
EOF
    if [ -n "$fetch_commit" ]; then
        case $fetch_version in
            *" $fetch_commit ("*) fetch_version="${fetch_version%% "$fetch_commit" (*} (${fetch_version#* "$fetch_commit" (}" ;;
        esac
    fi
    fetch_identity="$fetch_version${fetch_commit:+, commit $fetch_commit}"
    startup_message 'Ze version: %s\n' "$fetch_identity"
    if ! cat "$download_dir/$ze_archive.sha256" "$download_dir/$config_archive.sha256" > "$installed.new" ||
        ! printf '%s\n' "$fetch_identity" >> "$installed.new" ||
        ! mv -f "$installed.new" "$installed"; then
        echo "Ze is installed, but the record $installed could not be written, so the next start downloads it again." >&2
    fi
    rm -rf "$download_dir"
}

# Download, verify and unpack Ze unless a finished installation is present.
# A failed attempt leaves no record, so the next start downloads again; a
# finished one keeps the files in place, edited configs included.
fetch_ze() {
    if [ -s "$installed" ] && [ -x /usr/bin/ze ] && [ -f /etc/ze-lab/Ze1/ze.conf ] && [ -f /etc/ze-lab/Ze2/ze.conf ]; then
        startup_message 'Ze is already downloaded and verified (%s). Delete %s to download it again.\n' "$(tail -n 1 "$installed")" "$installed"
        return 0
    fi
    rm -f "$installed"
    network || return 1
    if ! fetch_error=$(rm -rf "$download_dir" 2>&1 && mkdir -p "$download_dir" 2>&1); then
        echo "The download directory $download_dir could not be created: $fetch_error" >&2
        echo "No router was started. Run free -m in the Linux shell to see the free memory, then press Start lab again." >&2
        return 1
    fi
    for fetch_file in "$checksums" "$ze_archive" "$config_archive"; do
        download "$fetch_file" || return 1
    done
    verify "$ze_archive" || return 1
    verify "$config_archive" || return 1
    install_ze
}
if ! fetch_ze; then exit 1; fi

# /proc/PID/stat reports cumulative user and system time for all threads.
# Strip pid and (comm) first; a program name can contain spaces.
cpu_ticks() {
    IFS= read -r process_stat < "/proc/$1/stat" || return 1
    set -- ${process_stat##*) }
    printf '%s' "$((${12} + ${13}))"
}

await_ready() {
    # An interactive reconnect to an already running router has no startup
    # output to follow and may have a long log from the current session.
    if [ "$mode" = console ] && kill -0 "$2" 2>/dev/null && [ -f "/run/ze-lab-$1.ready" ]; then return 0; fi
    read -r uptime unused < /proc/uptime
    started=${uptime%%.*}
    last_output=$started
    next_report=$started
    prior_ticks=0
    # Keep one cursor in the regular log file. Reads at EOF return at once;
    # the next pass sees only what the daemon appended since the last one.
    exec 8<"/run/ze-lab-$1.log"
    while :; do
        read -r uptime unused < /proc/uptime
        now=${uptime%%.*}
        while IFS= read -r line <&8; do
            startup_message '%s\n' "$line"
            last_output=$now
        done
        if [ -n "$line" ]; then
            startup_message '%s' "$line"
            last_output=$now
        fi
        if ! kill -0 "$2" 2>/dev/null; then
            if [ "$2" = "$child" ]; then
                code=0
                wait "$2" || code=$?
                echo "$1 (PID $2) exited during startup with status $code. Its log follows." >&2
            else
                echo "$1 (PID $2) exited during startup. Its log follows." >&2
            fi
            break
        fi
        if [ -f "/run/ze-lab-$1.ready" ]; then
            startup_message '%s is ready.\n' "$1"
            exec 8<&-
            return 0
        fi
        silent_for=$((now - last_output))
        if [ "$now" -ge "$next_report" ]; then
            ticks=$(cpu_ticks "$2") || ticks=$prior_ticks
            startup_message 'Waiting for %s (PID %s, %ss elapsed, %ss since last output, +%s CPU ticks). Log: /run/ze-lab-%s.log\n' "$1" "$2" "$((now - started))" "$silent_for" "$((ticks - prior_ticks))" "$1"
            prior_ticks=$ticks
            next_report=$((now + 30))
        fi
        sleep 1
    done
    exec 8<&-
    tail -n 40 "/run/ze-lab-$1.log" >&2
    return 1
}

start_router() {
    router=$1
    child=
    if ! running_router "$router"; then
        dir="/etc/ze-lab/$router"
        ready="/run/ze-lab-$router.ready"
        log="/run/ze-lab-$router.log"
        rm -f "$ready"
        # Open the log before forking so await_ready can follow it immediately.
        : >"$log"
        set -- /usr/bin/ze start "$dir/ze.conf"
        (
            trace cd "$dir"
            if [ "$router" = Ze1 ]; then trace export ZE_WEB_LISTEN=127.0.0.1:8443; fi
            trace export ZE_READY_FILE="$ready"
            log_command "exec $* </dev/null >>$log 2>&1"
            exec "$@" </dev/null >>"$log" 2>&1
        ) 9>&- &
        pid=$!
        child=$pid
        echo "$pid" > "/run/ze-lab-$router.pid"
    fi
    await_ready "$router" "$pid"
}

# A finished instance survives later startup failures. Stopping the VM
# tears down both. A quiet period during schema loading is normal.
result=0
start_router Ze1 || result=1
start_router Ze2 || result=1
for router in Ze1 Ze2; do
    if [ -f "/run/ze-lab-$router.ready" ] && ! running_router "$router"; then
        echo "$router stopped after reporting ready. Its log follows." >&2
        tail -n 40 "/run/ze-lab-$router.log" >&2
        result=1
    fi
done
if [ "$result" = 0 ]; then startup_message 'Both routers are ready.\n'; fi
if [ "$mode" = console ] && running_router Ze1 && [ -f /run/ze-lab-Ze1.ready ]; then
    exec 9>&-
    connect_ze1
fi
exit "$result"
