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
startup_message() {
    if [ "$mode" = start ]; then printf "$@"; fi
}
trace() {
    startup_message '+ %s\n' "$*"
    "$@"
}
trace export ZE_PLUGIN_STAGE_TIMEOUT=60s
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
    started=${uptime%%.*}
    deadline=$((started + startup_limit))
    next_report=$started
    while :; do
        if ! kill -0 "$2" 2>/dev/null; then
            echo "$1 exited during startup. Its log follows." >&2
            break
        fi
        if [ -f "/run/ze-lab-$1.ready" ]; then
            startup_message '%s is ready.\n' "$1"
            return 0
        fi
        read -r uptime unused < /proc/uptime
        now=${uptime%%.*}
        if [ "$now" -ge "$deadline" ]; then
            echo "$1 did not become ready within $startup_limit seconds. Its log follows." >&2
            break
        fi
        if [ "$now" -ge "$next_report" ]; then
            startup_message 'Waiting for %s to finish startup (%ss). Log: /run/ze-lab-%s.log\n' "$1" "$((now - started))" "$1"
            next_report=$((now + 30))
        fi
        sleep 1
    done
    tail -n 40 "/run/ze-lab-$1.log" >&2
    return 1
}

start_router() {
    router=$1
    if ! running_router "$router"; then
        dir="/etc/ze-lab/$router"
        ready="/run/ze-lab-$router.ready"
        log="/run/ze-lab-$router.log"
        rm -f "$ready"
        set -- /usr/bin/ze start "$dir/ze.conf"
        startup_message '+ cd %s\n+ export ZE_READY_FILE=%s\n+ exec %s </dev/null >%s 2>&1\n' "$dir" "$ready" "$*" "$log"
        (
            cd "$dir"
            export ZE_READY_FILE="$ready"
            exec "$@"
        ) 9>&- </dev/null >"$log" 2>&1 &
        pid=$!
        owned="$pid $owned"
        echo "$pid" > "/run/ze-lab-$router.pid"
    fi
    await_ready "$router" "$pid"
}

start_router Ze2
# The browser lab exposes Ze1's authenticated web UI on guest loopback.
trace export ZE_WEB_LISTEN=127.0.0.1:8443
if [ "$mode" = start ]; then
    start_router Ze1
    if ! running_router Ze2; then
        echo "Ze2 stopped while Ze1 was starting. Its log follows." >&2
        tail -n 40 /run/ze-lab-Ze2.log >&2
        exit 1
    fi
    owned=
    echo "Both routers are ready."
elif running_router Ze1; then
    await_ready Ze1 "$pid"
    ZE_SSH_PASSWORD=lab /usr/bin/ze cli --remote 127.0.0.1:2200 --user lab
else
    printf '%s\n' 'Starting Ze1. At the Ze prompt, type:' \
        '  show bgp peer list' '  show bgp rib | received' \
        'Ze1 receives 198.51.100.0/24 from Ze2. The Ze2 log is /run/ze-lab-Ze2.log.'
    trace cd /etc/ze-lab/Ze1
    trace /usr/bin/ze start --cli ze.conf
fi
