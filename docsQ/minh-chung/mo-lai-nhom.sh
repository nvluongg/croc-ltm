#!/bin/bash
# Giết người gửi giữa chừng rồi mở lại nhóm bằng cùng mã (Phase 12). Chạy trong Git Bash
# trên Windows, ở một thư mục trống có sẵn croc-moi.exe (go build -o croc-moi.exe .).
#   bash mo-lai-nhom.sh rong 9209 --source-join-limit 600 --room-join-limit 60
#   bash mo-lai-nhom.sh macdinh 9219
# $1 = thư mục kết quả, $2 = cổng relay đầu, $3... = cờ thêm cho relay
# Xong thì tắt các tiến trình còn lại: taskkill //F //IM croc-moi.exe
N=$1; P=$2; shift 2; mkdir -p $N; cd $N; E=../croc-moi.exe; rm -rf m* ban-sao logs *.txt; mkdir ban-sao
export CROC_RELAY=127.0.0.1:$P
head -c 40000000 /dev/urandom > phim.bin; cp phim.bin ban-sao/
$E relay --host 127.0.0.1 --ports $P,$((P+1)),$((P+2)),$((P+3)),$((P+4)) "$@" > relay.txt 2>&1 &
sleep 1
(sleep 130) | $E group send --mode swarm --expect 3 --throttleUpload 2M --log-dir logs phim.bin > gui1.txt 2>&1 &
sleep 2
export CROC_SECRET=$(sed -n 's/^Mã nhóm:  //p' gui1.txt | tr -d '\r')
for i in 1 2 3; do (sleep 130) | $E group join --out m$i --name may-$i > nhan$i.txt 2>&1 & done
for k in $(seq 60); do grep -q "Bắt đầu trao đổi" nhan1.txt && break; sleep 0.5; done
sleep 5
echo "$N: giết người gửi lúc $(date +%T)"
powershell -NoProfile -Command "Get-CimInstance Win32_Process -Filter \"Name='croc-moi.exe'\" | Where-Object { \$_.CommandLine -match 'group send' -and \$_.CommandLine -match 'throttleUpload 2M' -and \$_.ProcessId -eq (Get-NetTCPConnection -RemotePort $P -State Established -EA SilentlyContinue | Where-Object OwningProcess -eq \$_.ProcessId | Select-Object -First 1).OwningProcess } | ForEach-Object { Stop-Process -Id \$_.ProcessId -Force }"
sleep 4
echo "$N: mở lại lúc $(date +%T)"
(sleep 130) | $E group send --mode swarm --expect 3 --reuse-code --throttleUpload 4M --log-dir logs ban-sao/phim.bin > gui2.txt 2>&1 &
for k in $(seq 180); do grep -q "Hoàn tất" gui2.txt && break; sleep 0.5; done
echo "$N: xong lúc $(date +%T)"
sleep 1
sha256sum phim.bin m*/phim.bin | cut -c1-16,65-
