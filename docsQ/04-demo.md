# 04. Hướng dẫn demo `croc group --mode swarm`

> Dành cho cả nhóm, kể cả người không viết phần swarm. Làm theo từ trên xuống là chạy được.
> Ngày demo: **Chủ nhật 10/01/2027**. Tổng duyệt: thứ Bảy 09/01.

**Đã thử tới đâu:** các cảnh 1–5 đã chạy trọn vẹn ngày 2026-12-24, nhưng mọi máy đều là tiến trình trên **một laptop**. Con số "mong đợi" ở dưới lấy từ lần đó. Có số đo từ buổi 26–27/12 thì thay vào. **Chưa thử:** chạy trên nhiều laptop thật, phương án (a), và bước chạy `firewall.ps1` ở mục 2.2 (cần quyền Administrator).

## Mục lục

1. [Chọn phương án mạng](#1-chọn-phương-án-mạng)
2. [Chuẩn bị từ trước](#2-chuẩn-bị-từ-trước)
3. [Kiểm tra 15 phút trước giờ demo](#3-kiểm-tra-15-phút-trước-giờ-demo)
4. [Kịch bản](#4-kịch-bản)
5. [Khác biệt ở phương án (a)](#5-khác-biệt-ở-phương-án-a-mỗi-máy-một-mạng)
6. [Phương án (c): một laptop](#6-phương-án-c-một-laptop)
7. [Xử lý sự cố](#7-xử-lý-sự-cố)
8. [Dọn dẹp sau demo](#8-dọn-dẹp-sau-demo)

---

## 1. Chọn phương án mạng

| Phương án | Mạng | Cần Internet | Cho thấy rõ nhất |
|---|---|---|---|
| **(a)** | Mỗi laptop một hotspot riêng, dùng relay công cộng | Có | Các máy khác mạng vẫn chia chunk cho nhau |
| **(b)** | Mọi laptop chung một hotspot hoặc wifi, relay chạy trên L | **Không** | Dữ liệu đi thẳng giữa các máy, tốc độ, trang theo dõi |
| **(c)** | Chỉ một laptop, thêm video và log đã đo | Không | Dự phòng cuối cùng |

**Đề xuất: lấy (b) làm chính.** Nó không phụ thuộc Internet, chạy được đủ mọi cảnh và ít thứ có thể hỏng nhất. Nếu lần đo e ngày 26–27/12 chạy tốt thì thêm (a) làm cảnh phụ. Nhóm chốt ở buổi tập 02–03/01.

**Vai trong tài liệu này:**
- **L**: laptop nối máy chiếu. Chạy relay, chạy người gửi, mở trang theo dõi và Wireshark.
- **B1, B2, B3, B4**: laptop nhận. Có ít máy hơn thì đổi số sau `--expect`. Cảnh 3 cần **ít nhất 3** máy nhận.

---

## 2. Chuẩn bị từ trước

### 2.1 Đóng gói (một người làm, có repo)

Mọi máy phải dùng **cùng một file exe**. Trong thư mục repo:

```powershell
git switch feat/swarm
git pull
go build -o croc-nvl.exe .
New-Item -ItemType Directory -Force goi-nhom | Out-Null
Copy-Item .\croc-nvl.exe, .\scripts\group\firewall.ps1, .\scripts\group\make-testfile.ps1, .\scripts\group\thu-1-may.ps1 goi-nhom\
Compress-Archive -Path goi-nhom\* -DestinationPath croc-nvl-nhom.zip -Force
(Get-FileHash .\croc-nvl.exe).Hash
```

Gửi `croc-nvl-nhom.zip` và dòng hash cho cả nhóm. Sau buổi đo lần 2 (02–03/01) thì giữ nguyên gói đó cho tới ngày demo, không build lại.

### 2.2 Cài trên từng máy (cả L, khoảng 10 phút, làm một lần)

1. Giải nén vào `C:\demo-croc`. L cũng chạy từ thư mục này, **không chạy trong repo**.
2. Tắt VPN (kể cả Cloudflare WARP) và đặt mạng đang dùng là **Private**: Settings → Network & internet → Wi-Fi → tên mạng → Private.
3. Mở PowerShell bằng **Run as administrator**:
   ```powershell
   cd C:\demo-croc
   Get-ChildItem | Unblock-File
   (Get-FileHash .\croc-nvl.exe).Hash        # phải giống dòng hash người đóng gói gửi
   powershell -ExecutionPolicy Bypass -File .\firewall.ps1 -ExePath .\croc-nvl.exe
   ```
   Phải thấy đủ **5 rule**:

   | Rule | Để làm gì |
   |---|---|
   | Chương trình (TCP vào) | Cho phép exe nhận kết nối |
   | Chương trình (UDP vào) | Tìm nhau bằng multicast |
   | TCP 9009–9039 | Relay |
   | TCP 9040–9049 | Probe: thử xem hai máy có nối thẳng được không |
   | TCP 9050–9059 | **Trao đổi chunk của swarm** |

   Chép exe sang thư mục khác thì chạy lại `firewall.ps1`.

### 2.3 Riêng trên L

```powershell
cd C:\demo-croc
powershell -ExecutionPolicy Bypass -File .\make-testfile.ps1 -SizeMB 50 -Path .\thu-50MB.bin
powershell -ExecutionPolicy Bypass -File .\make-testfile.ps1 -SizeMB 20 -Path .\thu-20MB.bin
```

- Cài Wireshark (kèm Npcap).
- Chép vào L: thư mục `logs` của buổi đo laptop và video quay buổi tổng duyệt. Đây là bản dự phòng nếu mạng hỏng.

---

## 3. Kiểm tra 15 phút trước giờ demo

**Mọi máy** (cắm sạc, tắt thông báo, mọi máy vào cùng một mạng):

```powershell
cd C:\demo-croc
Get-Process croc-nvl -ErrorAction SilentlyContinue | Stop-Process -Force   # tắt bản đang chạy từ lần tập trước
Get-NetConnectionProfile | Format-Table Name, NetworkCategory              # phải là Private
```

**L:**
1. `ipconfig`, ghi lại IPv4 của card Wi-Fi. Dưới đây gọi là `<IP của L>`.
2. Mở cửa sổ **Relay** và để chạy suốt buổi. Không được bỏ hai cờ này, nếu không cảnh 4 có thể phải chờ tới 1 phút:
   ```powershell
   .\croc-nvl.exe relay --source-join-limit 600 --room-join-limit 60
   ```
3. Mở sẵn: cửa sổ **Gửi**, cửa sổ **Mở lại** (cho cảnh 4), trình duyệt, Wireshark. Phóng to chữ. Trong hai cửa sổ Gửi và Mở lại:
   ```powershell
   cd C:\demo-croc
   $env:CROC_RELAY = "<IP của L>:9009"
   ```

**B1–B4:**

```powershell
$env:CROC_RELAY = "<IP của L>:9009"
(Test-NetConnection <IP của L> -Port 9009).TcpTestSucceeded    # phải ra True
```

**Chạy thử một lần** với file 20 MB, làm như cảnh 2 nhưng dùng `--log-dir logs\thu` và `--out .\nhan0`. Xem hai chỗ:
- Dòng `Cụm LAN (theo probe)` có **mọi máy trong cụm A**. Máy nào ở cụm khác thì xem [mục 7](#7-xử-lý-sự-cố).
- Bảng cuối: mọi dòng `done`.

---

## 4. Kịch bản

Khoảng 12 phút. **Mỗi cảnh là một nhóm mới, nên có mã mới**: L chép dòng `$env:CROC_SECRET = "…"` trên màn hình vào nhóm chat, các máy nhận dán vào rồi chạy lệnh của cảnh đó.

| Cảnh | Nội dung | Thời gian |
|---|---|---:|
| 0 | Giới thiệu bài toán | 1 phút |
| 1 | `p2p`: ai nhận **đủ file** thì gửi tiếp | 3 phút |
| 2 | `swarm`: ai có **chunk nào** thì gửi chunk đó, có trang theo dõi | 2 phút |
| 3 | Một máy cố ý gửi chunk giả | 1,5 phút |
| 4 | Tắt người gửi giữa chừng rồi mở lại | 2 phút |
| 5 | Wireshark | 1,5 phút |
| 6 | Bảng số đo và giới hạn | 1 phút |

**Chỉ có 8 phút** thì bỏ phần chạy trực tiếp của cảnh 1 và chỉ cho xem số trong bảng ở cảnh 6.

### Cảnh 0. Giới thiệu

> **Nói:** "Bài toán là gửi một file cho cả nhóm. croc gốc chỉ gửi 1-1, nên 4 người nhận thì người gửi phải upload 4 lần. Nhóm em làm hai bước: `p2p`, ai nhận xong thì gửi tiếp; và `swarm`, ai có mảnh nào thì gửi mảnh đó ngay. Mỗi máy được giới hạn upload 2 MiB/s, để upload là nút thắt như mạng ở nhà."

### Cảnh 1. `p2p`

**L** (cửa sổ Gửi):
```powershell
.\croc-nvl.exe group send --expect 4 --mode p2p --throttleUpload 2M --log-dir logs\demo-1 .\thu-50MB.bin
```
**B1–B4**, sau khi dán mã (đổi tên theo máy):
```powershell
.\croc-nvl.exe group join --out .\nhan1 --name b1
```

**Chỉ vào:** dòng `[→] Lượt #2: #1 b1 → #2 …` chỉ xuất hiện **sau khi** b1 đã nhận xong. Trong 25 giây đầu chỉ có một máy gửi.

**Mong đợi:** khoảng **75 s** (đã đo 74,2 s), người gửi upload 2 lần file.

> **Nói, trong lúc chờ:** "Relay chỉ là điểm hẹn. Các máy vào nhóm bằng mã, tạo khoá mã hoá bằng PAKE, rồi thử nối thẳng tới nhau bằng TCP. Nối được thì dữ liệu không đi qua relay."

### Cảnh 2. `swarm` có trang theo dõi

1. Trong Wireshark: chọn card Wi-Fi, *capture filter* là `tcp portrange 9009-9059`, bấm Start. Cứ để chạy, cảnh 5 dùng tới.
2. **L** (cửa sổ Gửi):
   ```powershell
   .\croc-nvl.exe group send --expect 4 --mode swarm --ui --throttleUpload 2M --log-dir logs\demo-2 .\thu-50MB.bin
   ```
3. Mở địa chỉ ở dòng `Trang theo dõi`, thường là `http://127.0.0.1:9070/`, và chiếu lên **trước khi** các máy vào nhóm. Trang chỉ mở được trên L.
4. **B1–B4:** `.\croc-nvl.exe group join --out .\nhan2 --name b1`

**Chỉ vào trang:** mũi tên giữa **mọi** cặp máy cùng lúc; bản đồ chunk có hai màu, *từ người gửi* và *từ thành viên khác*. **Bấm vào một máy** để thấy các chunk đi ra từ máy đó.

**Mong đợi:** khoảng **25 s** (đã đo 24,5 s), người gửi upload **1,00 lần** file, mỗi máy lấy khoảng ba phần tư dữ liệu từ thành viên khác.

> **Nói:** "Cùng file, cùng giới hạn, nhưng nhanh gấp ba. File được chia thành chunk 256 KiB, và người gửi đưa cho mỗi máy những chunk khác nhau. Có một chunk là gửi tiếp được ngay, nên mọi máy cùng upload từ đầu. Người gửi chỉ cần upload một lần, bất kể có bao nhiêu người nhận."

⚠️ Chương trình thoát khi cả nhóm xong. Trang vẫn giữ hình cuối, nhưng **đừng nhấn F5**. Muốn chiếu lại: `.\croc-nvl.exe group report --replay --speed 0.5 logs\demo-2`

### Cảnh 3. Một máy gửi chunk giả

**L:**
```powershell
.\croc-nvl.exe group send --expect 4 --mode swarm --throttleUpload 2M --log-dir logs\demo-3 .\thu-20MB.bin
```
**B1** (máy gian lận):
```powershell
.\croc-nvl.exe group join --out .\nhan3 --name b1 --corrupt-forward
```
**B2–B4:** như thường, với `--out .\nhan3`.

**Chỉ vào:** ngay giây đầu, L in:
```
[!] #3 b3 báo: #1 b1 gửi chunk 2 sai SHA-256. Đã bỏ chunk và ngắt máy đó.
[!] #4 b4 báo: #1 b1 gửi chunk 2 sai SHA-256. Đã bỏ chunk và ngắt máy đó.
[⛔] Cấm #1 b1: 2 máy khác nhau báo gửi chunk sai.
```

**Mong đợi:** khoảng **10 s**. b1 là `failed (bị cấm)`, ba máy kia `done`. Muốn chứng minh file đúng thì so `(Get-FileHash .\nhan3\thu-20MB.bin).Hash` trên B2 với `(Get-FileHash .\thu-20MB.bin).Hash` trên L.

> **Nói:** "Checksum của TCP chỉ bắt lỗi đường truyền, không bắt được máy cố ý sửa dữ liệu. Người gửi phát trước danh sách SHA-256 của từng chunk, nên chunk giả bị phát hiện ngay và chỉ phải tải lại đúng chunk đó, không phải cả file. Phải có hai máy khác nhau cùng báo thì mới cấm, để một người không vu oan được người khác."

`--corrupt-forward` là cờ ẩn, chỉ dùng để demo.

### Cảnh 4. Tắt người gửi rồi mở lại

1. **L** (cửa sổ Gửi):
   ```powershell
   .\croc-nvl.exe group send --expect 4 --mode swarm --throttleUpload 2M --log-dir logs\demo-4 .\thu-50MB.bin
   ```
2. **L** (cửa sổ Mở lại): dán dòng `$env:CROC_SECRET = "…"` của nhóm này, rồi gõ sẵn lệnh sau nhưng **chưa nhấn Enter**:
   ```powershell
   .\croc-nvl.exe group send --expect 4 --mode swarm --reuse-code --throttleUpload 2M --log-dir logs\demo-4 .\thu-50MB.bin
   ```
3. **B1–B4:** `.\croc-nvl.exe group join --out .\nhan4 --name b1`
4. Khi các máy nhận được khoảng một phần ba (8–10 giây): nhấn **Ctrl+C** ở cửa sổ Gửi. Bỏ chọn chữ trong cửa sổ trước, vì đang chọn chữ thì Ctrl+C là chép.
5. Chỉ vào màn hình một máy nhận: `[!] Mất kết nối với người gửi … Tiếp tục trao đổi với các thành viên khác.`
6. Nhấn **Enter** ở cửa sổ Mở lại.

**Chỉ vào màn hình máy nhận:** `[↻] Đã nối lại với người gửi … phần đã tải được giữ nguyên`. Phần trăm chạy tiếp từ chỗ cũ, không về 0.

**Mong đợi:** các máy nối lại sau khoảng **5 s**, xong sau thêm khoảng 15 s. Lần thử đã dừng ở 40 %, và người mở lại chỉ phải upload 0,60 lần file.

> **Nói:** "Ai có đủ file cũng mở lại được nhóm bằng mã cũ, không cứ phải là người gửi đầu tiên. Máy đang tải tự so mã kiểm tra dữ liệu, nên người mở lại đưa file khác vào thì bị từ chối."

⚠️ Chỉ tắt cửa sổ **Gửi**. Tắt cửa sổ Relay thì cả nhóm mất liên lạc.

*Cách khó hơn, chỉ làm nếu đã tập:* B4 không vào nhóm ở cảnh này (đổi thành `--expect 3`), và mở lại từ máy của mình bằng file đã nhận ở cảnh 2: `.\nhan2\thu-50MB.bin`.

### Cảnh 5. Wireshark

Bấm Stop, rồi:

| Muốn cho xem | Làm gì | Thấy gì |
|---|---|---|
| Dữ liệu đi thẳng | *Display filter* `tcp.port in {9050..9059}`, rồi Statistics → Conversations → tab IPv4, tick *Limit to display filter* | L gửi cho mỗi máy hàng chục MB, từ IP tới IP, không qua máy thứ ba |
| Relay chỉ chuyển tin điều khiển | Đổi filter thành `tcp.port in {9009..9013}` | Rất nhỏ. Đã đo khi gửi 20 MB cho 4 máy: 0,14 MB qua relay, 84 MB đi thẳng |
| Nội dung đã mã hoá | Chuột phải một gói ở cổng 905x → Follow → TCP Stream | Đầu luồng đọc được chữ `croc-swarm-v1` (lời chào), sau đó là byte vô nghĩa |

> **Nói:** "Mỗi cặp máy có khoá riêng, nên relay hay người cùng wifi bắt được gói cũng không đọc được."

⚠️ Phải viết `in {…}`. Viết `tcp.port >= 9009 && tcp.port <= 9013` thì **sai**: hai vế có thể khớp với hai cổng khác nhau của cùng một gói, nên gói của swarm cũng bị tính là đi qua relay.

**Thầy hỏi "sao không thấy B1 gửi cho B2?":** Wireshark trên L chỉ thấy gói đi ra và đi vào chính L. Muốn thấy thì bắt gói trên B1, hoặc xem trang theo dõi ở cảnh 2.

Wireshark chạy từ cảnh 2 nên số byte gồm cả cảnh 3 và 4. Muốn số của riêng một cảnh thì bấm Stop ngay sau cảnh đó.

### Cảnh 6. Số đo và giới hạn

```powershell
.\croc-nvl.exe group report logs\demo-1 logs\demo-2
```

Mở thêm bảng đo nhiều laptop ở [02-so-sanh.md, mục 5](02-so-sanh.md#5-kết-quả-đầy-đủ), khi đã có.

> **Nói, và nên nói trước khi bị hỏi:** "Swarm nhanh hơn rõ khi upload của từng máy là nút thắt. Nếu mọi máy chung một wifi và không giới hạn tốc độ thì nút thắt là sóng wifi, và swarm có thể không nhanh hơn. Đây là giới hạn vật lý, nhóm em ghi rõ trong báo cáo."

---

## 5. Khác biệt ở phương án (a): mỗi máy một mạng

Chỉ dùng khi lần đo e đã chạy tốt. Lệnh giống mục 4, trừ:

1. **Không chạy relay trên L.** Trên mọi máy, bỏ relay riêng và thử relay công cộng:
   ```powershell
   Remove-Item Env:CROC_RELAY -ErrorAction SilentlyContinue
   (Test-NetConnection croc.schollz.com -Port 9009).TcpTestSucceeded    # phải ra True
   ```
2. **Dùng file 20 MB và `--throttleUpload 1M`**, để đỡ tốn dữ liệu 4G. 4G yếu hơn 1 MiB/s thì hạ xuống, vì upload bị đầy sẽ làm máy đó tải xuống cũng chậm.
3. Dòng `Cụm LAN (theo probe)` giờ có **nhiều cụm**: A, B, C… Đây là điều muốn cho xem: khác mạng vẫn chia chunk cho nhau, qua relay. Trên trang theo dõi, đường qua relay là **nét đứt**.
4. Cảnh 4 có thể chờ lâu hơn, vì relay công cộng giới hạn 30 lượt vào room mỗi phút cho mỗi IP. Nói trước điều này.
5. Cảnh 5: L chỉ thấy lưu lượng tới relay ở cổng 9009–9013, không có gì ở 9050–9059.

> **Nói:** "Các máy sau NAT của hotspot không nhận được kết nối từ ngoài vào, nên phải gặp nhau ở relay. Mỗi mạng có một máy đại diện, và mỗi chunk chỉ vào mỗi mạng một lần. Trên mạng ảo 4 mạng, thời gian giảm từ 22 xuống 6 giây."

---

## 6. Phương án (c): một laptop

Script tự chạy relay, người gửi và 4 máy nhận, rồi so SHA-256 từng file. Màn hình chỉ in kết quả ở cuối. Mỗi lần dùng một `-WorkDir` riêng, vì script **xoá thư mục đó** khi bắt đầu.

```powershell
cd C:\demo-croc
powershell -ExecutionPolicy Bypass -File .\thu-1-may.ps1 -Members 4 -SizeMB 50 -Throttle 2M -Mode p2p   -WorkDir .\c1     # khoảng 80 s
powershell -ExecutionPolicy Bypass -File .\thu-1-may.ps1 -Members 4 -SizeMB 50 -Throttle 2M -Mode swarm -WorkDir .\c2     # khoảng 30 s
powershell -ExecutionPolicy Bypass -File .\thu-1-may.ps1 -Members 4 -SizeMB 20 -Throttle 2M -Mode swarm -Corrupt -WorkDir .\c3
.\croc-nvl.exe group report --replay --speed 0.5 .\c2\logs      # chiếu trang theo dõi
```

- Cảnh 4 (mở lại nhóm): dùng video, hoặc mở vài cửa sổ PowerShell trên L và làm như mục 4 với `CROC_RELAY = "127.0.0.1:9009"`.
- Có log của buổi đo laptop thì chiếu log đó thay cho `c2`, vì đó là số đo trên máy thật.
- `--replay` chỉ chiếu được log của `swarm`, không chiếu được `p2p`.

---

## 7. Xử lý sự cố

| Thấy gì | Vì sao | Làm gì |
|---|---|---|
| `Test-NetConnection` ra `False` | Relay chưa chạy, sai IP, hoặc firewall của L chặn | Xem cửa sổ Relay, `ipconfig`, chạy lại `firewall.ps1` trên L |
| Mọi máy ở cụm riêng | Hotspot hoặc wifi không cho các máy nối với nhau | Đổi sang hotspot điện thoại khác. Vẫn chạy được qua relay, nhưng chậm hơn |
| Một máy ở cụm riêng | Mạng đang là Public, VPN còn bật, hoặc firewall | Sửa ba thứ đó trên máy ấy, rồi chạy lại cảnh |
| `… (có thể firewall chặn cổng 9050–9059). Cho đi qua relay.` | Thiếu rule swarm trên máy đó | Chạy lại `firewall.ps1`. Cảnh đang chạy vẫn xong được |
| Máy nhận đứng ở `Đang tìm nhóm` | Sai mã, hoặc thiếu `CROC_RELAY` | Dán lại cả hai biến rồi chạy lại |
| `nhóm này đang có người gửi` khi mở lại | Cửa sổ Gửi chưa tắt hẳn | Nhấn Ctrl+C lần nữa ở cửa sổ Gửi, chờ nó thoát, rồi chạy lại lệnh mở lại |
| Có máy bỏ cuộc giữa chừng | Mất mạng | Chạy lại đúng lệnh `join` cũ, **cùng `--out`**: chỉ tải phần còn thiếu |
| Thiếu một máy so với `--expect` | | Nhấn **Enter** ở cửa sổ Gửi để bắt đầu luôn |
| Đủ 100 % nhưng lâu mới báo xong | Ổ đĩa đang bận | Chờ, thường vài giây. Đóng các chương trình khác trên máy đó |
| Trang theo dõi báo lỗi khi F5 | Người gửi đã chạy xong | `.\croc-nvl.exe group report --replay logs\demo-2` |
| Quá 3 phút chưa sửa được | | Chuyển sang [(c)](#6-phương-án-c-một-laptop) |

---

## 8. Dọn dẹp sau demo

```powershell
Get-Process croc-nvl -ErrorAction SilentlyContinue | Stop-Process -Force
powershell -ExecutionPolicy Bypass -File .\firewall.ps1 -Remove      # cần Run as administrator
```

Giữ lại `C:\demo-croc\logs` trên L để đưa vào báo cáo.
