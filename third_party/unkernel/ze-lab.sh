#!/bin/sh
# Start the homepage console's router first. Both daemons share guest loopback.
set -eu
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
    echo "The lab launcher is starting Ze1. Select Startup log to follow it, then select Ze1 CLI." >&2
    exit 1
fi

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
