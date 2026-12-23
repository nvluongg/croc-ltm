#!/bin/bash
# Chạy lại các số liệu mô hình trong mohinh.csv và mohinh-tinh-huong.csv.
go build -o mohinh . || exit 1
echo "che_do,tinh_huong,N,upload_nguoi_nhan_MBs,xong_het_s,xong_tru_may1_s,may1_s,nhan_dung,origin_upload_lan,thanh_vien_upload_lan,relay_phat_lan,chunk_sai"
for r in 1 2 3; do for n in 4 10; do for m in par p2p relay swarm; do ./mohinh -mode $m -n $n; done; done; done
for s in slow late evil churn leave rotate; do ./mohinh -mode swarm -scen $s; done
for m in swarm p2p relay; do ./mohinh -mode $m -ur 1.048576; done
./mohinh -mode relay -relay 8.388608
./mohinh -mode swarm -lat 200ms
./mohinh -mode swarm -n 30
