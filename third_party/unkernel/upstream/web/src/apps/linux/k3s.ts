// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Kubernetes: k3s in the guest, as a single-node cluster or as a node that
// joins someone else's (Debian; the SMP kernel, so 2 or more CPUs:
// .agents/kernel/config.md has the options a node needs, and k3s does not
// start without the cpuset controller, which only that kernel has).
//
// k8s.sh is the app: a menu that asks "Run a node" or "Join a cluster".
// - Run a node: `k3s server` (with traefik, servicelb, metrics-server,
//   local-storage and the Gateway API CRDs left out: fewer images to pull,
//   less RAM), then the node and its pods, and a sample to deploy: an nginx
//   Deployment with a NodePort Service on 30080, which the page's Browser
//   reaches on the guest's loopback (kube-proxy's DNAT; nothing listens on
//   the port), opened with the page's `open` command.
// - Join a cluster: asks for the server's URL and token, checks that the
//   server answers, then runs `k3s agent`. The guest's network only goes
//   out (Wisp, or Tailscale), so the agent registers and runs pods, and
//   logs and exec work through k3s's own tunnel to the server; pod traffic
//   between nodes (flannel's VXLAN, UDP 8472) needs Tailscale (Wisp carries
//   no UDP and nothing connects in), and the script says so.
// k3s runs in the background (setsid, its log in /var/log/k3s.log), so
// closing the window leaves it running; k8s.sh again shows its menu.
// Its data directory, /var/lib/rancher/k3s, is a link to the data disk
// (/data/distros/debian/k3s, as the Docker shim does) or a tmpfs without
// one: containerd's overlayfs snapshotter cannot put its layers on the
// root's overlay.
//
// The page fetches the k3s binary (71 MiB, the version and SHA-256 below are
// this app's pin) from its mirror's copy of the GitHub release (CORS), and
// k8s.sh installs it as /usr/local/bin/k3s; when the page could not fetch
// it, k8s.sh does. `kubectl` and `crictl` are links into k3s's unpacked
// data directory: through /usr/local/bin/k3s each run would unpack 214 MiB
// again into the caller's own (~/.rancher for the user).
import type { TerminalApp } from "../types.ts";

const VER = "v1.37.2+k3s1";
const REL = `k3s-io/k3s/releases/download/${encodeURIComponent(VER)}/k3s-arm64`;
const SHA256 = "a779ccf1e5e2e33a62f5a29c2f1c0bbf99431e100579d4c10f0aa0742a6aa84b";
const SIZE = 73990306;
const PORT = 30080;

const SAMPLE = `# The Kubernetes app's sample: nginx, one pod, and a Service that every
# node serves on port ${PORT} (NodePort). kubectl apply -f sample.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: hello
  labels: { app: hello }
spec:
  replicas: 1
  selector:
    matchLabels: { app: hello }
  template:
    metadata:
      labels: { app: hello }
    spec:
      containers:
        - name: nginx
          image: nginx:alpine
          ports: [{ containerPort: 80 }]
---
apiVersion: v1
kind: Service
metadata:
  name: hello
spec:
  type: NodePort
  selector: { app: hello }
  ports: [{ port: 80, targetPort: 80, nodePort: ${PORT} }]
`;

const K8S_SH = String.raw`#!/bin/sh
# Kubernetes (k3s ${VER}) in this guest. Written by the unkernel launcher's
# Kubernetes app.
#   ./k8s.sh               the menu: run a node, or join a cluster
#   ./k8s.sh server        start a single-node cluster (k3s server)
#   ./k8s.sh join URL TOKEN [k3s agent options]  join a cluster as an agent
#   ./k8s.sh sample        deploy sample.yaml and open it in the Browser
#   ./k8s.sh status        the nodes, pods and services
#   ./k8s.sh stop          stop k3s and its containers
# k3s runs in the background; its log is /var/log/k3s.log.
cd "$(dirname "$0")"
if [ "$(id -u)" != 0 ] && command -v sudo >/dev/null 2>&1; then SUDO=sudo; else SUDO=; fi
B='\033[1m' D='\033[90m' G='\033[32m' Y='\033[33m' R='\033[31m' N='\033[0m'
say() { printf "$B%s$N\n" "$*"; }
note() { printf "$D%s$N\n" "$*"; }
warn() { printf "$Y%s$N\n" "$*"; }
die() { printf "$R%s$N\n" "$*" >&2; exit 1; }
LOG=/var/log/k3s.log
DATA=/var/lib/rancher/k3s
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
PORT=${PORT}

# k3s needs the cpuset controller, which only the SMP kernel has.
grep -qw cpuset /sys/fs/cgroup/cgroup.controllers 2>/dev/null ||
	die "k3s needs 2 or more CPUs (the SMP kernel, with the cpuset cgroup controller). Set CPUs in Settings, Machine, then Reboot."

install_k3s() {
	[ -x /usr/local/bin/k3s ] && return
	if ! echo "${SHA256}  k3s" | sha256sum -c --quiet 2>/dev/null; then
		say "Fetching k3s ${VER} (arm64, 71 MiB)"
		rm -f k3s
		# The page's mirror first (plain HTTP, answered by the page), then GitHub.
		curl -fsL -o k3s "http://mirror.unkernel.dev/github/${REL}" 2>/dev/null || curl -fL# -o k3s "https://github.com/${REL}"
		echo "${SHA256}  k3s" | sha256sum -c --quiet || { rm -f k3s; die "k3s: wrong SHA-256, deleted"; }
	fi
	$SUDO install -m 755 k3s /usr/local/bin/k3s && rm -f k3s
}

# The data directory on a file system overlayfs can stack on: the data disk,
# else a tmpfs (gone at the next boot, with the cluster).
data_dir() {
	[ -e $DATA ] && return
	$SUDO mkdir -p /var/lib/rancher
	if grep -qx 'upper=data' /run/kw-base 2>/dev/null && mountpoint -q /data; then
		d=/data/distros/$(cat /usr/lib/kw-distro 2>/dev/null || echo debian)/k3s
		$SUDO mkdir -p "$d" && $SUDO ln -sfn "$d" $DATA
	else
		warn "No data disk: the cluster lives in memory until the next boot."
		$SUDO mkdir -p $DATA && $SUDO mount -t tmpfs -o mode=755 kw-k3s $DATA
	fi
}

# kubectl and crictl from k3s's unpacked data directory (see the app's notes).
links() {
	for c in kubectl crictl; do
		[ -e /usr/local/bin/$c ] || $SUDO ln -s $DATA/data/current/bin/$c /usr/local/bin/$c
	done
}

# What k3s runs as here: server, agent, or nothing (k3s names its process
# k3s-server or k3s-agent once it has unpacked itself).
mode() {
	if pgrep -x k3s-server >/dev/null || pgrep -f '^/usr/local/bin/k3s server' >/dev/null; then echo server
	elif pgrep -x k3s-agent >/dev/null || pgrep -f '^/usr/local/bin/k3s agent' >/dev/null; then echo agent; fi
}

# k3s in a session of its own, so it outlives this window.
start() {
	install_k3s
	data_dir
	note "$ sudo k3s $(echo "$*" | sed 's/--token [^ ]*/--token .../') >> $LOG"
	LOG0=$(stat -c %s $LOG 2>/dev/null || echo 0)
	$SUDO setsid -f sh -c 'exec "$0" "$@" >>'$LOG' 2>&1 </dev/null' /usr/local/bin/k3s "$@"
	T0=$(date +%s)
	sleep 1
}

# Waits for this node to be Ready, showing the time and what k3s does.
wait_ready() {
	name=$1
	say "Waiting for the node to be Ready (the guest's CPU is emulated: a minute or more; the first start also unpacks k3s)"
	while :; do
		t=$(( $(date +%s) - T0 ))
		if [ -e $KUBECONFIG ] && [ -x $DATA/data/current/bin/kubectl ] &&
			$DATA/data/current/bin/kubectl get node "$name" -o 'jsonpath={.status.conditions[?(@.type=="Ready")].status}' 2>/dev/null | grep -qx True; then
			printf "\r\033[K"; printf "$G%s$N\n" "Node $name is Ready after $t s."
			return 0
		fi
		[ -n "$(mode)" ] || { printf "\n"; tail -n 15 $LOG; die "k3s stopped after $t s; its log is $LOG"; }
		last=$(tail -n 1 $LOG 2>/dev/null | sed 's/^time="[^"]*" //; s/^[IWE][0-9]* [0-9:.]* *[0-9]* //' | cut -c1-$(( $(tput cols 2>/dev/null || echo 80) - 12 )))
		printf "\r\033[K$D%4ss %s$N" "$t" "$last"
		sleep 2
	done
}

show() {
	say "Nodes"; kubectl get nodes
	say "Pods"; kubectl get pods -A
	if kubectl get svc hello >/dev/null 2>&1; then say "Sample"; kubectl get deploy,svc hello; fi
}

server() {
	if [ "$(mode)" = agent ]; then die "k3s runs as an agent here; ./k8s.sh stop first."; fi
	if [ -z "$(mode)" ]; then
		say "Starting a single-node cluster"
		start server --write-kubeconfig-mode 644 --node-name unkernel \
			--disable traefik,servicelb,metrics-server,local-storage,gateway-api-crd
		wait_ready unkernel || return 1
		links
		mkdir -p ~/.kube && cp $KUBECONFIG ~/.kube/config
		say "Waiting for CoreDNS (its image is pulled first)"
		# k3s applies its manifests a few seconds after the node is Ready.
		i=0; until kubectl -n kube-system get deploy/coredns >/dev/null 2>&1 || [ $i -ge 60 ]; do sleep 2; i=$((i + 1)); done
		kubectl -n kube-system rollout status deploy/coredns --timeout=600s || warn "CoreDNS is not ready yet; kubectl get pods -A shows why."
		note "Up in $(( $(date +%s) - T0 )) s."
	fi
	links
	show
}

sample() {
	[ "$(mode)" = server ] || die "No cluster here: run a node first (./k8s.sh server)."
	say "Deploying the sample: nginx and a Service on port $PORT"
	kubectl apply -f sample.yaml
	kubectl rollout status deploy/hello --timeout=600s || die "The sample did not start; kubectl describe pod -l app=hello shows why."
	kubectl get pods -l app=hello
	curl -fsS -m 10 -o /dev/null "http://127.0.0.1:$PORT/" && printf "$G%s$N\n" "nginx answers on http://localhost:$PORT/ (through the Service)."
	browse
}

browse() {
	# The page's open command shows a guest URL in its Browser window (after you confirm).
	if [ -x /run/kw/bin/open ]; then /run/kw/bin/open "http://localhost:$PORT/" || true
	else note "Open http://localhost:$PORT/ in the page's Browser window."; fi
}

join() {
	url=$1 token=$2
	shift 2
	extra="$*"
	if [ -n "$(mode)" ]; then die "k3s already runs here ($(mode)); ./k8s.sh stop first."; fi
	case $url in https://*) ;; *) url=https://$url ;; esac
	case $url in https://*:*) ;; *) url=$url:6443 ;; esac
	say "Checking that $url answers"
	pong=$(curl -ksS -m 15 "$url/ping" 2>&1) || true
	[ "$pong" = pong ] || die "$url/ping did not answer pong ($pong). Is port 6443 reachable from here? See the notes above."
	[ -s .node-name ] || echo "unkernel-$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')" > .node-name
	name=$(cat .node-name)
	set -- --server "$url" --token "$token" --node-name "$name" $extra
	ts=$(ip -4 -o addr show tailscale0 2>/dev/null | awk '{ sub(/\/.*/, "", $4); print $4; exit }')
	if [ -n "$ts" ]; then
		note "Tailscale: the node's address is $ts, and flannel uses tailscale0."
		set -- "$@" --node-ip "$ts" --flannel-iface tailscale0
	fi
	say "Joining as $name"
	echo "$url" > .server
	start agent "$@"
	# An agent has no kubeconfig: watch for the kubelet's registration instead.
	while :; do
		t=$(( $(date +%s) - T0 ))
		if tail -c +$((LOG0 + 1)) $LOG | grep -q 'Successfully registered node'; then
			printf "\r\033[K"; printf "$G%s$N\n" "Registered as $name after $t s. On the server: kubectl get nodes"
			note "Pods scheduled here run here; kubectl logs and exec reach them through k3s's tunnel."
			return 0
		fi
		[ -n "$(mode)" ] || { printf "\n"; tail -n 15 $LOG; die "k3s stopped after $t s; its log is $LOG"; }
		last=$(tail -n 1 $LOG | sed 's/^time="[^"]*" //; s/^[IWE][0-9]* [0-9:.]* *[0-9]* //' | cut -c1-$(( $(tput cols 2>/dev/null || echo 80) - 12 )))
		printf "\r\033[K$D%4ss %s$N" "$t" "$last"
		sleep 2
	done
}

stop() {
	say "Stopping k3s and its containers"
	$SUDO pkill -x k3s-server; $SUDO pkill -x k3s-agent
	i=0; while [ -n "$(mode)" ] && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
	$SUDO pkill -9 -x k3s-server; $SUDO pkill -9 -x k3s-agent
	# What k3s leaves running (as its k3s-killall.sh stops it): each pod's
	# processes (a shim's children; their PID namespaces end with them), the
	# shims and containerd.
	for p in $(pgrep -f containerd-shim-runc); do $SUDO pkill -9 -P "$p"; $SUDO kill -9 "$p"; done 2>/dev/null
	$SUDO pkill -9 -x containerd
	note "Stopped. The cluster's data stays in $DATA; ./k8s.sh starts it again."
}

follow() {
	note "k3s's log; Ctrl-C goes back to the menu."
	trap : INT; tail -n 20 -f $LOG; trap - INT
}

join_notes() {
	cat <<EOF
This guest joins a k3s cluster as an agent (a worker node). What works
depends on the page's network (Settings, Network):
  - The guest only connects out: through Wisp (the default) or Tailscale.
    The server's port 6443 must be reachable from here: a public address,
    or a 100.x address on your tailnet with Tailscale on.
  - Nothing can connect in to this guest, except tailnet peers over
    Tailscale. k3s does not need that: the agent registers and runs pods,
    and kubectl logs and exec reach them through k3s's own tunnel, which
    goes to the address the server advertises (behind NAT, start the
    server with --node-external-ip or --advertise-address).
  - Pod traffic between nodes is flannel's VXLAN (UDP 8472, both ways).
    Wisp carries no UDP, so only with Tailscale (the server on the same
    tailnet, flannel on tailscale0) can pods here reach pods and services
    on other nodes, CoreDNS included.
On the server, the token is in /var/lib/rancher/k3s/server/node-token.
Extra k3s agent options: ./k8s.sh join URL TOKEN [options].
EOF
}

join_menu() {
	join_notes
	printf "\nServer URL (https://HOST:6443): "; read -r url || exit 0
	[ -n "$url" ] || return 0
	printf "Token: "; read -r token || exit 0
	[ -n "$token" ] || return 0
	join "$url" "$token"
}

server_notes() {
	ts=$(ip -4 -o addr show tailscale0 2>/dev/null | awk '{ sub(/\/.*/, "", $4); print $4; exit }')
	[ -n "$ts" ] || return 0
	note "Other machines on your tailnet can join this node:"
	note "  k3s agent --server https://$ts:6443 --token $($SUDO cat $DATA/server/node-token)"
}

# Each choice runs in a subshell, so a failure (die) comes back to the menu.
menu() {
	while :; do
		m=$(mode)
		echo
		case $m in
		server)
			say "Kubernetes: a single-node cluster runs here"
			echo "  1) Deploy the sample (nginx with a Service on port $PORT)"
			echo "  2) Open the sample in the Browser"
			echo "  3) Show nodes and pods"
			echo "  4) Follow k3s's log"
			echo "  5) Stop k3s"
			echo "  q) Leave the menu (k3s keeps running; kubectl works in this shell)"
			printf "> "; read -r c || exit 0
			case $c in
			1) (sample) ;; 2) browse ;; 3) (show; server_notes) ;; 4) follow ;; 5) (stop) ;; q|Q) break ;;
			esac ;;
		agent)
			say "Kubernetes: this guest is a node of $(cat .server 2>/dev/null || echo "a cluster")"
			echo "  1) Follow k3s's log"
			echo "  2) Leave the cluster (stop k3s)"
			echo "  q) Leave the menu (k3s keeps running)"
			printf "> "; read -r c || exit 0
			case $c in
			1) follow ;; 2) (stop) ;; q|Q) break ;;
			esac ;;
		*)
			say "Kubernetes (k3s ${VER})"
			echo "  1) Run a node: a single-node cluster in this guest"
			echo "  2) Join a cluster: this guest as a node of another k3s server"
			echo "  q) Quit"
			printf "> "; read -r c || exit 0
			case $c in
			1) (server) ;; 2) (join_menu) ;; q|Q) break ;;
			esac ;;
		esac
	done
}

case $1 in
"") menu ;;
server) server ;;
join) [ $# -ge 3 ] || die "usage: ./k8s.sh join URL TOKEN [k3s agent options]"; shift; join "$@" ;;
sample) sample ;;
status) show ;;
stop) stop ;;
*) die "usage: ./k8s.sh [server | join URL TOKEN [options] | sample | status | stop]" ;;
esac
`;

export default {
	id: "k3s",
	title: "Kubernetes",
	desc: "k3s in the guest: run a single-node cluster with a sample nginx Service, or join a cluster as a node (Debian, 2 or more CPUs)",
	// The Kubernetes logo, from Simple Icons (CC0 1.0), slug kubernetes.
	icon: { svg: '<path d="M10.204 14.35l.007.01-.999 2.413a5.171 5.171 0 0 1-2.075-2.597l2.578-.437.004.005a.44.44 0 0 1 .484.606zm-.833-2.129a.44.44 0 0 0 .173-.756l.002-.011L7.585 9.7a5.143 5.143 0 0 0-.73 3.255l2.514-.725.002-.009zm1.145-1.98a.44.44 0 0 0 .699-.337l.01-.005.15-2.62a5.144 5.144 0 0 0-3.01 1.442l2.147 1.523.004-.002zm.76 2.75l.723.349.722-.347.18-.78-.5-.623h-.804l-.5.623.179.779zm1.5-3.095a.44.44 0 0 0 .7.336l.008.003 2.134-1.513a5.188 5.188 0 0 0-2.992-1.442l.148 2.615.002.001zm10.876 5.97l-5.773 7.181a1.6 1.6 0 0 1-1.248.594l-9.261.003a1.6 1.6 0 0 1-1.247-.596l-5.776-7.18a1.583 1.583 0 0 1-.307-1.34L2.1 5.573c.108-.47.425-.864.863-1.073L11.305.513a1.606 1.606 0 0 1 1.385 0l8.345 3.985c.438.209.755.604.863 1.073l2.062 8.955c.108.47-.005.963-.308 1.34zm-3.289-2.057c-.042-.01-.103-.026-.145-.034-.174-.033-.315-.025-.479-.038-.35-.037-.638-.067-.895-.148-.105-.04-.18-.165-.216-.216l-.201-.059a6.45 6.45 0 0 0-.105-2.332 6.465 6.465 0 0 0-.936-2.163c.052-.047.15-.133.177-.159.008-.09.001-.183.094-.282.197-.185.444-.338.743-.522.142-.084.273-.137.415-.242.032-.024.076-.062.11-.089.24-.191.295-.52.123-.736-.172-.216-.506-.236-.745-.045-.034.027-.08.062-.111.088-.134.116-.217.23-.33.35-.246.25-.45.458-.673.609-.097.056-.239.037-.303.033l-.19.135a6.545 6.545 0 0 0-4.146-2.003l-.012-.223c-.065-.062-.143-.115-.163-.25-.022-.268.015-.557.057-.905.023-.163.061-.298.068-.475.001-.04-.001-.099-.001-.142 0-.306-.224-.555-.5-.555-.275 0-.499.249-.499.555l.001.014c0 .041-.002.092 0 .128.006.177.044.312.067.475.042.348.078.637.056.906a.545.545 0 0 1-.162.258l-.012.211a6.424 6.424 0 0 0-4.166 2.003 8.373 8.373 0 0 1-.18-.128c-.09.012-.18.04-.297-.029-.223-.15-.427-.358-.673-.608-.113-.12-.195-.234-.329-.349-.03-.026-.077-.062-.111-.088a.594.594 0 0 0-.348-.132.481.481 0 0 0-.398.176c-.172.216-.117.546.123.737l.007.005.104.083c.142.105.272.159.414.242.299.185.546.338.743.522.076.082.09.226.1.288l.16.143a6.462 6.462 0 0 0-1.02 4.506l-.208.06c-.055.072-.133.184-.215.217-.257.081-.546.11-.895.147-.164.014-.305.006-.48.039-.037.007-.09.02-.133.03l-.004.002-.007.002c-.295.071-.484.342-.423.608.061.267.349.429.645.365l.007-.001.01-.003.129-.029c.17-.046.294-.113.448-.172.33-.118.604-.217.87-.256.112-.009.23.069.288.101l.217-.037a6.5 6.5 0 0 0 2.88 3.596l-.09.218c.033.084.069.199.044.282-.097.252-.263.517-.452.813-.091.136-.185.242-.268.399-.02.037-.045.095-.064.134-.128.275-.034.591.213.71.248.12.556-.007.69-.282v-.002c.02-.039.046-.09.062-.127.07-.162.094-.301.144-.458.132-.332.205-.68.387-.897.05-.06.13-.082.215-.105l.113-.205a6.453 6.453 0 0 0 4.609.012l.106.192c.086.028.18.042.256.155.136.232.229.507.342.84.05.156.074.295.145.457.016.037.043.09.062.129.133.276.442.402.69.282.247-.118.341-.435.213-.71-.02-.039-.045-.096-.065-.134-.083-.156-.177-.261-.268-.398-.19-.296-.346-.541-.443-.793-.04-.13.007-.21.038-.294-.018-.022-.059-.144-.083-.202a6.499 6.499 0 0 0 2.88-3.622c.064.01.176.03.213.038.075-.05.144-.114.28-.104.266.039.54.138.87.256.154.06.277.128.448.173.036.01.088.019.13.028l.009.003.007.001c.297.064.584-.098.645-.365.06-.266-.128-.537-.423-.608zM16.4 9.701l-1.95 1.746v.005a.44.44 0 0 0 .173.757l.003.01 2.526.728a5.199 5.199 0 0 0-.108-1.674A5.208 5.208 0 0 0 16.4 9.7zm-4.013 5.325a.437.437 0 0 0-.404-.232.44.44 0 0 0-.372.233h-.002l-1.268 2.292a5.164 5.164 0 0 0 3.326.003l-1.27-2.296h-.01zm1.888-1.293a.44.44 0 0 0-.27.036.44.44 0 0 0-.214.572l-.003.004 1.01 2.438a5.15 5.15 0 0 0 2.081-2.615l-2.6-.44-.004.005z"/>' },
	colors: ["#326ce5", "#1a3a7a"],
	needs: { net: true, cpus: 2 },
	terminal: "window",
	packages: { debian: [] },
	files: { "k8s.sh": { content: K8S_SH, mode: 0o755 }, "sample.yaml": SAMPLE },
	downloads: [{ url: `https://mirror.unkernel.dev/github/${REL}`, cors: true, sha256: SHA256, size: SIZE, path: "k3s", unless: "test -x /usr/local/bin/k3s" }],
	commands: ["./k8s.sh"],
} satisfies TerminalApp;
