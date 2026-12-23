# Minh chứng cho docsQ

| File | Nội dung |
|---|---|
| `bench.sh` → `ket-qua-do.csv` | croc gốc 11.7.5 so với `croc group` (`seq`, `par`, `p2p`); N = 4 và 10; 3 lần, **trước khi có swarm**. Dòng `p2p,10,1` trống vì lần đó một máy không vào được nhóm (lỗi L1) |
| `bench.sh` → `ket-qua-do-swarm.csv` | Đo lại từ đầu, có thêm `swarm`, sau khi sửa L1 và L2. Dùng bảng này để trình bày |
| `kich-ban-swarm.sh` → `kich-ban-swarm.txt` | Thoát sớm, tắt máy đột ngột, tải tiếp, gian lận, gửi thư mục |
| `khong-gioi-han.sh` → `khong-gioi-han.csv` | File 200 MB, không giới hạn tốc độ |
| `bo-sung.sh` → `ket-qua-bo-sung.txt` | Hai người dùng cùng một mã trên croc gốc; đo lại `p2p` N = 10 |
| `do-windows.ps1` → `ket-qua-windows.csv` | **Windows**, một máy: có và không giới hạn tốc độ, sau khi sửa L4. `ket-qua-windows-truoc-L4.csv`: không giới hạn, trước khi sửa |
| `kich-ban-windows.ps1` → `kich-ban-windows.txt` | **Windows**: thư mục tên tiếng Việt, thoát sớm và tắt máy đột ngột, tải tiếp |
| `mang-yeu-1.go.txt`, `mang-yeu-2.go.txt` → `mang-yeu.csv` | **Windows**, code thật của `src/swarm`: máy upload yếu và máy ở mạng khác nhau. `hien-tai` là code ở commit `a21caed5`; `ban-mau` là bản sửa thử, chưa nằm trong repo. Đã bỏ một loạt 18 lần đo bản mẫu, vì 6 tiến trình khởi động cùng lúc làm lần đầu của mỗi ca chậm thêm khoảng 11 s |
| `log-trich.txt` | Trích log thật, đã che mã nhóm |
| `mo-hinh/` → `mohinh.csv`, `mohinh-tinh-huong.csv` | **Mô hình** swarm và các cách khác. Không phải code croc |
| `swarm-code.csv` | Code thật của `src/swarm` (có mã hoá), mọi máy trong một tiến trình. Chạy lại: đặt `SWARM_PERF=1` rồi `go test -run TestPerf -v ./src/swarm` |

## Chạy lại

Cần Linux hoặc WSL (script là bash) và hai bản croc: một build từ tag `v11.7.5`, một build từ `feat/swarm`.

```bash
mkdir ~/do && cd ~/do
CROC_ORIG=~/croc-goc CROC_GROUP=~/croc-swarm bash <repo>/docsQ/minh-chung/bench.sh     # khoảng 14 phút
CROC_ORIG=~/croc-goc CROC_GROUP=~/croc-swarm bash <repo>/docsQ/minh-chung/bo-sung.sh   # chạy sau, cùng thư mục

mkdir ~/kb ~/kgh   # mỗi script dưới đây cần một thư mục trống
(cd ~/kb  && CROC_GROUP=~/croc-swarm bash <repo>/docsQ/minh-chung/kich-ban-swarm.sh)   # khoảng 2 phút
(cd ~/kgh && CROC_GROUP=~/croc-swarm bash <repo>/docsQ/minh-chung/khong-gioi-han.sh)   # khoảng 1 phút

cd <repo>/docsQ/minh-chung/mo-hinh && bash chay-tat-ca.sh                              # khoảng 7 phút
```

Trên Windows (PowerShell, trong thư mục repo, sau `go build -o croc-nvl.exe .`):

```powershell
.\docsQ\minh-chung\kich-ban-windows.ps1 -WorkDir D:\thu-swarm                                        # khoảng 1 phút
.\docsQ\minh-chung\do-windows.ps1 -Csv kq.csv -WorkDir D:\thu-do -Che swarm,p2p -N 4,10 -Throttle 4M # khoảng 3 phút
.\docsQ\minh-chung\do-windows.ps1 -Csv kq.csv -WorkDir D:\thu-do -Che seq,par,p2p,swarm -SizeMB 200  # khoảng 2 phút
```

Bài đo máy yếu (`mang-yeu.csv`), PowerShell:

```powershell
Copy-Item docsQ\minh-chung\mang-yeu-1.go.txt src\swarm\mangyeu1_test.go
Copy-Item docsQ\minh-chung\mang-yeu-2.go.txt src\swarm\mangyeu2_test.go
go test -run 'TestHanChe$' -timeout 10m -v ./src/swarm                                   # máy yếu, 3-5 phút
foreach ($k in "nay","noi","treo") { $env:HANCHE_CASE = $k; go test -count=1 -run 'TestKhacMang$' -v ./src/swarm }
Remove-Item Env:HANCHE_CASE; Remove-Item src\swarm\mangyeu1_test.go, src\swarm\mangyeu2_test.go
```

## Giới hạn

- Mọi máy là tiến trình trên một máy ảo 2 nhân, không có độ trễ mạng thật.
- `--throttleUpload` cho phép một lượng dữ liệu đầu đi ngay (bằng 1 giây tốc độ), nên thời gian ngắn hơn cỡ file ÷ tốc độ. Mô hình cũng làm như vậy.
- Mô hình không có mã hoá, PAKE, NAT. Độ lệch so với croc thật ở [02-so-sanh.md, mục 4](../02-so-sanh.md#4-mô-hình-có-đáng-tin-không).
