#!/bin/bash
# File 200 MB, KHÔNG giới hạn tốc độ, 4 người nhận, mọi máy trên một máy Linux. Lúc này nút thắt là CPU chứ không phải mạng.
# Dùng: CROC_GROUP=<croc feat/swarm> bash khong-gioi-han.sh   (chạy trong một thư mục trống)
G=${CROC_GROUP:-/home/claude/croc-swarm}; R=127.0.0.1:9139; N=4
export HOME=$PWD
dd if=/dev/urandom of=f200.bin bs=1000000 count=200 2>/dev/null; SHA=$(sha256sum f200.bin | cut -d' ' -f1)
$G relay --host 127.0.0.1 --ports 9139,9140,9141,9142,9143 --source-join-limit 60000 --room-join-limit 60000 >/dev/null 2>&1 & RP=$!
sleep 1; echo "cach,N,lan,tong_s,nhan_dung"
for rep in 1 2 3; do for m in seq par p2p swarm; do d=$m-$rep; mkdir -p $d
 timeout 150 $G --relay $R group send --expect $N --mode $m --log-dir $d/logs f200.bin >$d/s.log 2>&1 </dev/null &
 C=""; until [ -n "$C" ]; do sleep .1; C=$(grep -m1 'Mã nhóm' $d/s.log | grep -oE '[a-z]+(-[a-z]+){3,7}'); done; PS=""
 for i in $(seq $N); do CROC_SECRET=$C timeout 140 $G --relay $R group join --out $d/$i --name m$i >$d/j$i.log 2>&1 </dev/null & PS="$PS $!"; done; wait $PS
 T=$(cat $d/logs/*.jsonl | grep group_finished | grep -oE '"totalMs":[0-9]+' | cut -d: -f2)
 echo "$m,$N,$rep,$(echo "scale=1;$T/1000"|bc),$(sha256sum $d/*/f200.bin | grep -c $SHA)"; rm -f $d/*/f200.bin; done; done
kill $RP
