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
| `mang-yeu.csv` | **Windows**, code thật của `src/swarm`: máy upload yếu và máy ở mạng khác nhau, **trước Phase 8** (`hien-tai` = commit `a21caed5`; `ban-mau` = bản sửa thử, không có trong repo). Đã bỏ một loạt 18 lần đo bản mẫu, vì 6 tiến trình khởi động cùng lúc làm lần đầu của mỗi ca chậm thêm khoảng 11 s |
| `mang-yeu-sau-phase8.csv` | Như trên, **sau Phase 8**. Đo bằng `TestPerfUneven`, 5 ca chạy lệch nhau 3 s |
| `nhieu-mang.csv` | **Windows**, `croc group` thật với relay trong tiến trình test: người nhận ở nhiều mạng. `54ba0f47` = trước Phase 9, `5599651d` = sau. Hai bản đo cùng lúc, mỗi ca 3 lần |
| [`mang-ao/`](mang-ao/README.md) → `mang-ao/ket-qua.csv` | Chương trình thật trên **mạng ảo trong Docker**: NAT, tốc độ, độ trễ, mất gói, rút mạng. Đã bỏ một loạt đo vì chạy 9 container cùng lúc |
| `thoat-cham.csv` | **Windows**: 300 lần đo thời gian người gửi thoát hẳn sau khi bàn giao |
| `ket-qua-windows-phase8.csv` | **Windows**, chương trình thật sau Phase 8: `swarm` có giới hạn 4M, `swarm` và `par` không giới hạn |
| `chi-phi-ui.csv` | **Windows**: thời gian gửi khi có và không có trang theo dõi `--ui` |
| `luu-file-cham.txt` | **Windows**: từng bước lưu file ở một lần chạy bị chậm 36 s |
| `mo-lai-nhom.sh` → `mo-lai-nhom.txt` | **Windows**, chương trình thật: giết người gửi giữa chừng rồi mở lại nhóm bằng cùng mã, với relay nới giới hạn và relay mặc định |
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
.\docsQ\minh-chung\do-windows.ps1 -Csv kq.csv -WorkDir D:\thu-do -Che "swarm,p2p" -N "4,10" -Throttle 4M # khoảng 3 phút
.\docsQ\minh-chung\do-windows.ps1 -Csv kq.csv -WorkDir D:\thu-do -Che "seq,par,p2p,swarm" -SizeMB 200  # khoảng 2 phút
```

Bài đo máy yếu, PowerShell (khoảng 4 phút; thêm `$env:SWARM_CASE = "2 máy yếu"` để chỉ đo một ca):

```powershell
$env:SWARM_PERF = "1"; go test -count=1 -run 'TestPerfUneven$' -v ./src/swarm; Remove-Item Env:SWARM_PERF
```

Bài đo nhiều mạng (khoảng 1,5 phút):

```powershell
$env:SWARM_PERF = "1"; go test -count=3 -run 'TestPerfNetworks$' -v ./src/group; Remove-Item Env:SWARM_PERF
```

## Giới hạn

- Mọi máy là tiến trình trên một máy ảo 2 nhân, không có độ trễ mạng thật.
- `--throttleUpload` cho phép một lượng dữ liệu đầu đi ngay (bằng 1 giây tốc độ), nên thời gian ngắn hơn cỡ file ÷ tốc độ. Mô hình cũng làm như vậy.
- Mô hình không có mã hoá, PAKE, NAT. Độ lệch so với croc thật ở [02-so-sanh.md, mục 4](../02-so-sanh.md#4-mô-hình-có-đáng-tin-không).
