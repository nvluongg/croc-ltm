#!/bin/bash
# Mạng ảo trong một container: mỗi máy là một network namespace có card mạng, địa chỉ
# IP và tốc độ upload riêng (tc); mỗi mạng LAN có một router NAT thật (iptables).
#
#   relay ─┐
#          ├─ "Internet" (br0, 10.0.0.0/24) ─┬─ router 1 (NAT) ─ LAN 1: 192.168.1.0/24
#          │                                 └─ router 2 (NAT) ─ LAN 2: 192.168.2.0/24 ...
#
# Cách chạy: xem README.md trong thư mục này.
#   mang-ao.sh <ca> <seq|par|p2p|swarm> [số lần]
# In ra CSV: ca,che,lan,giay,origin_gui_lan,dung
#   giay            từ lúc nhóm bắt đầu tới lúc máy CUỐI CÙNG xong
#   origin_gui_lan  số byte card mạng của người gửi đã gửi ÷ cỡ file (gồm cả mã hoá, TCP)
#   dung            số máy nhận đúng SHA-256 / số máy phải nhận đúng
set -u
CASE=${1:?thiếu tên ca} MODE=${2:?thiếu chế độ} REPS=${3:-1} SIZE_MB=${SIZE_MB:-20} LIMIT=${LIMIT:-150}

# Mỗi dòng: tên, LAN, upload (mbit), trễ một chiều (ms), mất gói (%). Dòng đầu là người gửi.
case $CASE in
deu)      TOPO="gui 1 32 0 0;m1 1 32 0 0;m2 1 32 0 0;m3 1 32 0 0;m4 1 32 0 0" ;;
yeu)      TOPO="gui 1 32 0 0;m1 1 32 0 0;m2 1 32 0 0;m3 1 32 0 0;m4 1 32 0 0;m5 1 2 0 0;m6 1 2 0 0" ;;
4mang)    TOPO="gui 1 32 10 0;m1 2 32 10 0;m2 3 32 10 0;m3 4 32 10 0;m4 5 32 10 0" ;;
tre)      TOPO="gui 1 32 50 1;m1 1 32 50 1;m2 1 32 50 1;m3 1 32 50 1;m4 1 32 50 1" ;;
rut)      TOPO="gui 1 32 0 0;m1 1 32 0 0;m2 1 32 0 0;m3 1 32 0 0;m4 1 32 0 0" ;; # m1 bị rút mạng sau 2 s
*) echo "ca: deu, yeu, 4mang, tre, rut" >&2; exit 2 ;;
esac
IFS=';' read -ra ROWS <<<"$TOPO"
UNPLUG=""; [ "$CASE" = rut ] && UNPLUG=m1

# cable <ns 1> <card 1> <ns 2> <card 2>
cable() { ip link add "$2" netns "$1" type veth peer name "$4" netns "$3"; ip -n "$1" link set "$2" up; ip -n "$3" link set "$4" up; }
# plug <ns có bridge> <bridge> <máy> <IP/mask>: cắm máy vào bridge
plug() { cable "$1" "to-$3" "$3" eth0; ip -n "$1" link set "to-$3" master "$2"; ip -n "$3" addr add "$4" dev eth0; ip -n "$3" link set lo up; }

ip netns add net; ip -n net link add br0 type bridge; ip -n net link set br0 up
ip netns add relay; plug net br0 relay 10.0.0.1/24
i=10
for row in "${ROWS[@]}"; do
	read -r name lan rate delay loss <<<"$row"
	if ! ip netns list | grep -qw "r$lan"; then
		ip netns add "r$lan"
		plug net br0 "r$lan" "10.0.0.$((100 + lan))/24"
		ip -n "r$lan" link add lan0 type bridge; ip -n "r$lan" addr add "192.168.$lan.1/24" dev lan0; ip -n "r$lan" link set lan0 up
		ip netns exec "r$lan" iptables -t nat -A POSTROUTING -o eth0 -j MASQUERADE
		ip netns exec "r$lan" iptables -A FORWARD -i eth0 -m state ! --state ESTABLISHED,RELATED -j DROP
	fi
	ip netns add "$name"; plug "r$lan" lan0 "$name" "192.168.$lan.$i/24"; i=$((i + 1))
	ip -n "$name" route add default via "192.168.$lan.1"
	# tbf giới hạn tốc độ gửi của máy; netem thêm trễ và mất gói.
	ip netns exec "$name" tc qdisc add dev eth0 root handle 1: tbf rate "${rate}mbit" burst 64kb latency 200ms
	[ "$delay$loss" = 00 ] || ip netns exec "$name" tc qdisc add dev eth0 parent 1: handle 10: netem delay "${delay}ms" loss "${loss}%" limit 10000
done

on() { local ns=$1; shift; ip netns exec "$ns" "$@"; }
tx() { on gui cat /sys/class/net/eth0/statistics/tx_bytes 2>/dev/null || ip -n gui -s -j link show eth0 | grep -o '"tx":{"bytes":[0-9]*' | grep -o '[0-9]*$'; }

W=$(mktemp -d); cd "$W" || exit 1
head -c $((SIZE_MB * 1048576)) /dev/urandom >phim.bin
WANT=$(sha256sum <phim.bin)
on relay /croc relay --source-join-limit 600 --room-join-limit 60 >relay.log 2>&1 &
sleep 1
export CROC_RELAY=10.0.0.1:9009

for rep in $(seq "$REPS"); do
	rm -rf run; mkdir run
	[ -n "$UNPLUG" ] && ip -n "$UNPLUG" link set eth0 up && ip -n "$UNPLUG" route replace default via 192.168.1.1
	before=$(tx)
	on gui /croc group send --expect $((${#ROWS[@]} - 1)) --mode "$MODE" --log-dir run/logs phim.bin >run/gui.log 2>&1 </dev/null &
	pids=($!)
	for _ in $(seq 100); do
		code=$(grep -om1 'CROC_SECRET="[^"]*"' run/gui.log | cut -d'"' -f2); [ -n "$code" ] && break; sleep 0.1
	done
	for row in "${ROWS[@]:1}"; do
		name=${row%% *}
		(
			CROC_SECRET=$code on "$name" /croc group join --name "$name" --out "run/$name" >"run/$name.log" 2>&1 </dev/null &
			wait $!
		) &
		pids+=($!)
	done
	# Bấm giờ từ lúc nhóm bắt đầu; mỗi máy xong khi file cuối cùng xuất hiện và đúng.
	for _ in $(seq 600); do grep -qs '"group_started"' run/logs/*.jsonl && break; sleep 0.05; done
	start=$(date +%s.%N)
	[ -n "$UNPLUG" ] && (sleep 2; ip -n "$UNPLUG" link set eth0 down) &
	last=$start; good=0; need=0; pending=""
	for row in "${ROWS[@]:1}"; do n=${row%% *}; [ "$n" = "$UNPLUG" ] || { pending+=" $n"; need=$((need + 1)); }; done
	while [ -n "${pending// /}" ] && (($(date +%s) - ${start%.*} < LIMIT)); do
		rest=""
		for n in $pending; do
			if grep -qsE 'SHA-256 khớp|Đã nhận đủ' "run/$n.log"; then last=$(date +%s.%N); else rest+=" $n"; fi
		done
		pending=$rest; sleep 0.05
	done
	sent=$(tx)
	for row in "${ROWS[@]:1}"; do
		n=${row%% *}; [ "$n" = "$UNPLUG" ] && continue
		[ -f "run/$n/phim.bin" ] && [ "$(sha256sum <"run/$n/phim.bin")" = "$WANT" ] && good=$((good + 1))
	done
	awk -v a="$start" -v b="$last" -v s=$((sent - before)) -v z=$((SIZE_MB * 1048576)) -v h="$CASE,$MODE,$rep" -v d="$good/$need" \
		'BEGIN { printf "%s,%.1f,%.2f,%s\n", h, b - a, s / z, d }'
	if [ "$good" != "$need" ] || [ -n "${DEBUG:-}" ]; then sed 's/^/# /' run/gui.log >&2; tail -n 5 run/m*.log | sed 's/^/# /' >&2; fi
	kill "${pids[@]}" 2>/dev/null
	for ns in $(ip netns list | cut -d' ' -f1); do [ "$ns" = relay ] || ip netns pids "$ns" | xargs -r kill 2>/dev/null; done
	sleep 1
done
