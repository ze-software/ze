#!/bin/sh
# Run the passive quickstart router before the active router on guest loopback.
set -eu
case "${1:-}" in
    '') mode=console ;;
    start) mode=start ;;
    *) echo "Usage: ze-lab [start]" >&2; exit 2 ;;
esac
if [ "$#" -gt 1 ]; then echo "Usage: ze-lab [start]" >&2; exit 2; fi

exec 9>/run/ze-lab.lock
if ! flock -n 9; then
    echo "Another ze-lab owns the launcher. Use the open console or run ze-lab start again when startup finishes." >&2
    exit 1
fi

# These limits apply to the emulated guest. A slow stage can progress while
# the daemon starts. The ready file appears after startup and signal setup.
export ZE_PLUGIN_STAGE_TIMEOUT=60s
startup_limit=180
owned=
stop_owned() {
    for child in $owned; do kill "$child" 2>/dev/null || :; done
    for child in $owned; do wait "$child" 2>/dev/null || :; done
}
trap stop_owned EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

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

await_ready() {
    read -r uptime unused < /proc/uptime
    deadline=$((${uptime%%.*} + startup_limit))
    while :; do
        if ! kill -0 "$2" 2>/dev/null; then
            echo "$1 exited during startup. Its log follows." >&2
            break
        fi
        [ ! -f "/run/ze-lab-$1.ready" ] || return 0
        read -r uptime unused < /proc/uptime
        if [ "${uptime%%.*}" -ge "$deadline" ]; then
            echo "$1 did not become ready within $startup_limit seconds. Its log follows." >&2
            break
        fi
        sleep 1
    done
    tail -n 40 "/run/ze-lab-$1.log" >&2
    return 1
}

start_router() {
    if ! running_router "$1"; then
        rm -f "/run/ze-lab-$1.ready"
        echo "Starting $1 ..."
        (
            cd "/etc/ze-lab/$1"
            export ZE_READY_FILE="/run/ze-lab-$1.ready"
            exec /usr/bin/ze start "/etc/ze-lab/$1/ze.conf"
        ) 9>&- </dev/null >"/run/ze-lab-$1.log" 2>&1 &
        pid=$!
        owned="$pid $owned"
        echo "$pid" > "/run/ze-lab-$1.pid"
    fi
    await_ready "$1" "$pid"
}

start_router r2
if [ "$mode" = start ]; then
    start_router r1
    if ! running_router r2; then
        echo "r2 stopped while r1 was starting. Its log follows." >&2
        tail -n 40 /run/ze-lab-r2.log >&2
        exit 1
    fi
    owned=
    echo "Both routers are ready."
elif running_router r1; then
    await_ready r1 "$pid"
    ZE_SSH_PASSWORD=lab /usr/bin/ze cli --remote 127.0.0.1:2221 --user lab
else
    printf '%s\n' 'Starting r1. At the Ze prompt, type:' \
        '  show bgp peer list' '  show bgp rib | received' \
        'r1 receives 198.51.100.0/24 from r2. The r2 log is /run/ze-lab-r2.log.'
    cd /etc/ze-lab/r1
    /usr/bin/ze start --cli ze.conf
fi
