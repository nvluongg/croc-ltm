#!/bin/bash
# So sánh croc gốc 11.7.5 với croc group (seq/par/p2p/swarm) trên MỘT máy Linux, mỗi máy giới hạn upload 4 MiB/s.
# origin_gui_luot, member_gui_luot: số lượt gửi cả file; riêng swarm là số byte gửi thật chia cho cỡ file.
# Dùng: CROC_ORIG=<croc gốc> CROC_GROUP=<croc feat/swarm> ./bench.sh   (chạy trong một thư mục trống)
O=${CROC_ORIG:-/home/claude/croc-orig}; G=${CROC_GROUP:-/home/claude/croc-merged}; R=127.0.0.1:9109
export HOME=$PWD
dd if=/dev/urandom of=f20.bin bs=1000000 count=20 2>/dev/null; SHA=$(sha256sum f20.bin | cut -d' ' -f1)
$O relay --host 127.0.0.1 --ports 9109,9110,9111,9112,9113 --source-join-limit 60000 --room-join-limit 60000 >/dev/null 2>&1 & RP=$!
sleep 1
now(){ date +%s.%N; }
echo "cach,N,lan,tong_s,nhan_dung,origin_gui_luot,member_gui_luot"
orig(){ N=$1; rep=$2; t0=$(now); for i in $(seq $N); do d=o$N-$rep/$i; mkdir -p $d; C=amber-bridge-code$i$rep$N; CROC_SECRET=$C timeout 60 $O --relay $R --throttleUpload 4M send --transport relay f20.bin >$d/s.log 2>&1 </dev/null & SP=$!; until grep -q "$C" $d/s.log 2>/dev/null; do sleep .05; done; sleep .3; (cd $d; CROC_SECRET=$C timeout 60 $O --relay $R --yes >r.log 2>&1 </dev/null); wait $SP; done; t1=$(now); echo "orig,$N,$rep,$(echo "scale=1;($t1-$t0)/1"|bc),$(sha256sum o$N-$rep/*/f20.bin | grep -c $SHA),$N,0"; }
grp(){ m=$1; N=$2; rep=$3; d=g-$m-$N-$rep; mkdir -p $d; timeout 150 $G --relay $R group send --expect $N --mode $m --throttleUpload 4M --log-dir logs f20.bin >$d/s.log 2>&1 </dev/null &
 for k in $(seq 100); do C=$(grep -m1 'Mã nhóm' $d/s.log 2>/dev/null | grep -oE '[a-z]+(-[a-z]+){3,7}'); [ -n "$C" ] && break; sleep .1; done; PS=""
 for i in $(seq $N); do mkdir $d/$i; CROC_SECRET=$C timeout 140 $G --relay $R group join --out $d/$i --name m$i >$d/j$i.log 2>&1 & PS="$PS $!"; done; wait $PS; sleep .5
 L=$(ls -t logs/*.jsonl | head -1); T=$(grep group_finished $L | grep -oE '"totalMs":[0-9]+' | cut -d: -f2); OS=$(grep group_finished $L | grep -oE '"originSent":[0-9]+'|cut -d: -f2); MS=$(grep group_finished $L | grep -oE '"memberSent":[0-9]+'|cut -d: -f2)
 # swarm không có lượt: đổi số byte gửi thật ra số lần cỡ file
 lan(){ b=$(grep group_finished $L | grep -oE "\"$1\":[0-9]+"|cut -d: -f2); echo "scale=2;$b/20000000"|bc; }
 [ $m = swarm ] && { OS=$(lan originBytes); MS=$(lan memberBytes); }
 echo "$m,$N,$rep,$(echo "scale=1;$T/1000"|bc),$(sha256sum $d/*/f20.bin | grep -c $SHA),$OS,$MS"; }
for rep in 1 2 3; do for N in 4 10; do orig $N $rep; for m in ${MODES:-seq par p2p swarm}; do grp $m $N $rep; done; done; done
kill $RP
