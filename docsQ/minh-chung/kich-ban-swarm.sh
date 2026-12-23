#!/bin/bash
# Chạy các tình huống khó của `croc group --mode swarm` bằng chương trình thật, trên MỘT máy Linux.
# Dùng: CROC_GROUP=<croc feat/swarm> bash kich-ban-swarm.sh   (chạy trong một thư mục trống, khoảng 2 phút)
G=${CROC_GROUP:-/home/claude/croc-swarm}; R=127.0.0.1:9119
export HOME=$PWD
$G relay --host 127.0.0.1 --ports 9119,9120,9121,9122,9123 --source-join-limit 60000 --room-join-limit 60000 >/dev/null 2>&1 & RP=$!
sleep 1
dd if=/dev/urandom of=f20.bin bs=1000000 count=20 2>/dev/null; SHA=$(sha256sum f20.bin | cut -d' ' -f1)
declare -A PID
# send <tên kịch bản> <tham số thêm...>: chạy origin, đặt C = mã nhóm
send(){ D=$1; shift; mkdir -p "$D"; timeout 100 "$G" --relay $R group send --mode swarm --log-dir "$D/logs" "$@" >"$D/origin.log" 2>&1 </dev/null & PID[origin]=$!
 C=""; until [ -n "$C" ]; do sleep .1; C=$(grep -m1 'Mã nhóm' "$D/origin.log" | grep -oE '[a-z]+(-[a-z]+){3,7}'); done; sleep .3; }
# join <số> <tham số thêm...>
join(){ i=$1; shift; mkdir -p "$D/$i"; CROC_SECRET=$C timeout 100 "$G" --relay $R group join --out "$D/$i" --name "m$i" "$@" >"$D/m$i.log" 2>&1 </dev/null & PID[$i]=$!; }
dung(){ sha256sum "$D"/*/f20.bin 2>/dev/null | grep -c $SHA; }
ghi(){ grep -hE "$1" "$D"/*.log | cut -c1-200 | sed 's/^/    /'; }
muc(){ echo; echo "== $1"; }

muc "1. Origin thoát sớm: 4 máy, máy 5 vào muộn 3 s, --leave-when-safe"
send thoat-som --expect 4 --throttleUpload 4M --leave-when-safe f20.bin; for i in 1 2 3 4; do join $i; done; sleep 3; join 5
wait ${PID[origin]}; echo "  origin thoát, mã $?; lúc đó $(dung) máy có file đúng"; for i in 1 2 3 4 5; do wait ${PID[$i]} || echo "  m$i lỗi"; done
echo "  cuối cùng: $(dung)/5 máy đúng"; ghi "Có thể thoát|nhờ máy này|Origin upload"

muc "2. Như trên, rồi tắt đột ngột (kill -9) một máy đang giữ dữ liệu ngay sau khi origin thoát"
send tat-may-truc --expect 4 --throttleUpload 2M --leave-when-safe f20.bin; for i in 1 2 3 4; do join $i; done; sleep 7; join 5
wait ${PID[origin]}; V=$(grep -l "nhờ máy này" $D/m*.log | head -1 | grep -oE '[0-9]+\.log' | cut -d. -f1); pkill -KILL -P ${PID[$V]}; echo "  origin thoát, tắt m$V"
wait ${PID[5]}; echo "  máy 5 kết thúc với mã $?; $(dung)/5 máy đúng"; for i in 1 2 3 4; do wait ${PID[$i]} 2>/dev/null; done

muc "3. Tải tiếp: tắt máy nhận giữa chừng, người khác gửi lại cùng nội dung bằng mã mới"
send tai-tiep --expect 1 --throttleUpload 4M f20.bin; join 1; sleep 3; pkill -KILL -P ${PID[1]}; pkill -KILL -P ${PID[origin]}; wait 2>/dev/null & sleep .5
mkdir khac; cp f20.bin khac/; send tai-tiep --expect 1 khac/f20.bin; join 1; wait ${PID[1]}; echo "  $(dung)/1 máy đúng"; ghi "tải dở|Đã nhận đủ"

muc "4. Máy gian lận gửi chunk sai"
send gian-lan --expect 5 --throttleUpload 4M f20.bin; join 1 --corrupt-forward; sleep .5; for i in 2 3 4 5; do join $i; done; wait ${PID[origin]}; for i in 1 2 3 4 5; do wait ${PID[$i]}; done
echo "  $(dung)/5 máy có file đúng"; grep -hE "Cấm|Hoàn tất|Origin upload" $D/origin.log | sed 's/^/    /'

muc "5. Gửi thư mục"
mkdir -p "Bài tập/ảnh/sâu" "Bài tập/rỗng"; cp f20.bin "Bài tập/ảnh/phim.bin"; for i in $(seq 200); do echo "ghi chú $i" >"Bài tập/ảnh/sâu/$i.txt"; done
send thu-muc --expect 3 --throttleUpload 4M "Bài tập"; for i in 1 2 3; do join $i; done; wait ${PID[origin]}; for i in 1 2 3; do wait ${PID[$i]}; diff -r "Bài tập" "$D/$i/Bài tập" && echo "  m$i: giống hệt bản gốc"; done
ghi "Thư mục:|Hoàn tất"
kill $RP
