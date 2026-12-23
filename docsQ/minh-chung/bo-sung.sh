#!/bin/bash
# Bổ sung: (1) hai người dùng cùng một mã trên croc gốc; (2) p2p N=10 với người vào cách nhau 0,3 s.
O=${CROC_ORIG:-/home/claude/croc-orig}; G=${CROC_GROUP:-/home/claude/croc-merged}; R=127.0.0.1:9109; export HOME=$PWD
SHA=$(sha256sum f20.bin | cut -d' ' -f1)
$O relay --host 127.0.0.1 --ports 9109,9110,9111,9112,9113 --source-join-limit 60000 --room-join-limit 60000 >/dev/null 2>&1 & RP=$!
sleep 1
echo "## Thí nghiệm 1: hai người nhận cùng dùng một mã trên croc gốc (qua relay, DisableLocal bằng --ip relay)"
mkdir -p x1/1 x1/2; C=amber-bridge-canyon
CROC_SECRET=$C timeout 40 $O --relay $R --throttleUpload 2M send --transport relay f20.bin >x1/s.log 2>&1 </dev/null & S=$!
until grep -q $C x1/s.log; do sleep .05; done; sleep .4
(cd x1/1; CROC_SECRET=$C timeout 40 $O --relay $R --ip $R --yes >r.log 2>&1 </dev/null; echo "người nhận 1: mã thoát $?") & P=$!
sleep 2
(cd x1/2; CROC_SECRET=$C timeout 12 $O --relay $R --ip $R --yes >r.log 2>&1 </dev/null; echo "người nhận 2: mã thoát $?"; tr '\r' '\n' <r.log | sed 's/\x1b\[[0-9;]*[A-Za-z]//g' | grep -v '^ *$' | tail -2)
wait $P; wait $S; for i in 1 2; do [ -f x1/$i/f20.bin ] && echo "người nhận $i có file, khớp SHA-256: $(sha256sum x1/$i/f20.bin | grep -c $SHA)" || echo "người nhận $i: không có file"; done
echo "## p2p N=10, người vào cách nhau 0,3 s"
d=x2; mkdir -p $d; timeout 150 $G --relay $R group send --expect 10 --mode p2p --throttleUpload 4M --log-dir logs2 f20.bin >$d/s.log 2>&1 </dev/null &
for k in $(seq 100); do K=$(grep -m1 'Mã nhóm' $d/s.log 2>/dev/null | grep -oE '[a-z]+(-[a-z]+){3,7}'); [ -n "$K" ] && break; sleep .1; done; PS=""
for i in $(seq 10); do mkdir $d/$i; CROC_SECRET=$K timeout 140 $G --relay $R group join --out $d/$i --name m$i >$d/j$i.log 2>&1 & PS="$PS $!"; sleep .3; done; wait $PS; sleep .5
grep -oE '"(totalMs|originSent|memberSent)":[0-9]+' logs2/*.jsonl | tail -3; echo "đúng: $(sha256sum $d/*/f20.bin | grep -c $SHA)/10; probe hỏng: $(grep -c 'KHÔNG nối' $d/s.log)"
kill $RP
