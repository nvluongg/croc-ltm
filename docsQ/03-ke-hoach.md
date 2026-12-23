# 03. Kế hoạch cải tiến: `croc group --mode swarm`

> **Phiên làm việc mới bắt đầu từ đây.** Đọc mục 1 và 2 là đủ để biết đang ở đâu và làm gì tiếp.
> Bối cảnh: [01-tim-hieu-croc.md](01-tim-hieu-croc.md) (croc gốc), [02-so-sanh.md](02-so-sanh.md) (vì sao làm swarm), [BRIEF_CHO_AI.md](../docs/BRIEF_CHO_AI.md) (thiết kế `croc group` của nhóm).

---

## 1. Trạng thái hiện tại

| Mục | Giá trị |
|---|---|
| Cập nhật lần cuối | 2026-12-23 |
| Nhánh làm việc | `feat/swarm` (mới có trên máy, chưa push) |
| Commit nền | `88fe70a4` (croc 11.7.5 + `nvl-group`) |
| Đã xong | Phase 0 |
| Lỗi có sẵn chưa sửa | L1, L2 ([xem](#lỗi-có-sẵn-cần-sửa)) |
| **Tiếp theo** | **Phase 1, việc 1.1** ([đi tới](#phase-1-manifest-bitfield-và-lưu-chunk)) |
| Đang chờ quyết định | Các mục ở [phần 8](#8-việc-cần-bạn-và-nhóm-chốt) |

### Bảng tiến độ

Ký hiệu: ✅ xong · 🔄 đang làm · ⬜ chưa làm · ⏸️ tạm hoãn

| Phase | Nội dung | Phụ thuộc | Trạng thái | Commit |
|---|---|---|---|---|
| 0 | Chuẩn bị: nhánh, gộp code, đo nền, tài liệu | – | ✅ | `88fe70a4` |
| 1 | Manifest, bitfield, lưu chunk | 0 | ⬜ | |
| 2 | Chọn chunk và super-seeding | 1 | ⬜ | |
| 3 | Kết nối mã hoá giữa các máy | 1 | ⬜ | |
| L | Sửa lỗi có sẵn L1, L2 | 0 | ⬜ | |
| 4 | Ghép vào `croc group --mode swarm` | 1, 2, 3, L | ⬜ | |
| 5 | Xử lý lỗi, thoát sớm, tải tiếp | 4 | ⬜ | |
| 6 | Log, report, đo đạc, thử trên nhiều laptop | 5 | ⬜ | |
| 7 | Tuỳ chọn: qua Internet, relay phát lại | 6 | ⏸️ | |

Phase 2 và 3 không phụ thuộc nhau nên hai người làm song song được.

### Lỗi có sẵn cần sửa

Phát hiện ngày 2026-12-23 khi đo `croc group`; bằng chứng ở [log-trich.txt](minh-chung/log-trich.txt). Hai việc này độc lập với swarm, nên thành viên kia có thể nhận. **Cần xong trước Phase 4**, vì swarm dùng lại cả hai phần.

- [ ] **L1. Thành viên thoát hẳn khi relay ngắt kết nối tạm thời.** Trong một lần đo, 10 máy vào cùng lúc thì một máy báo `connection reset by peer` rồi thoát; origin chờ đủ 10 người nên cả nhóm không bắt đầu.
  - *Ở đâu:* `joinControl` (`src/group/control.go:270`) trả lỗi thường, `joinWithRetry` (`src/group/member.go:165`) coi mọi lỗi lạ là lỗi chết.
  - *Nguyên nhân khả dĩ (chưa xác nhận):* relay chỉ cho 32 lượt bắt tay dở dang mỗi IP và đóng thẳng kết nối khi vượt (`src/tcp/tcp.go:296`). Dễ gặp khi nhiều máy sau một NAT cùng dùng relay công cộng.
  - *Cách sửa:* thêm `errRelayTemporary` cho lỗi mạng khi nối relay; `joinWithRetry` thử lại tối đa 5 lần, chờ ngẫu nhiên 1–3 s. Vẫn dừng ngay khi sai mã hoặc sai mật khẩu relay.
  - *Test:* listener giả đóng kết nối hai lần đầu, lần ba cho qua.
- [ ] **L2. Probe báo "không nối được" dù nối được.** Mọi tiến trình ở cùng một máy mà mỗi lần chạy vẫn có tới 21 probe hỏng.
  - *Nguyên nhân:* origin nhờ máy cũ thử nối máy mới (`startProbes`, `src/group/origin_probe.go:99`) ngay sau khi gửi `group-welcome`. Máy mới chưa xử lý xong welcome thì chưa có khoá probe, nên đóng kết nối không trả lời (`answer`, `src/group/probe.go:153`).
  - *Hậu quả:* cặp máy đó bị coi là không đi thẳng được, có thể phải qua relay.
  - *Cách sửa:* chỉ gửi probe "máy cũ → máy mới" **sau khi** nhận kết quả probe đầu tiên của máy mới (trong `onProbeResult`), vì lúc đó chắc chắn nó đã có khoá.
  - *Test:* 10 member trên một máy, không có probe nào hỏng, chạy 5 lần.

### Nhật ký

Mỗi phiên thêm **một dòng ở trên cùng**.

| Ngày | Ai | Đã làm | Dừng ở đâu, lưu ý |
|---|---|---|---|
| 2026-12-23 | Claude | Chốt quy tắc **2 máy trực** (4.9), đưa tải tiếp (4.11) từ Phase 7 lên Phase 5; thử trên mô hình (`rotate`) | Chưa viết code |
| 2026-12-23 | Claude | Thêm vào thiết kế: origin thoát sớm (4.9), gửi thư mục (4.10); thử thoát sớm trên mô hình | Chưa viết code. Manifest ở Phase 1 giờ chứa **danh sách file** |
| 2026-12-23 | Claude | Tạo `feat/swarm` từ 11.7.5, gộp `nvl-group`, sửa lỗi sinh mã nhóm; đo croc gốc và `croc group`; mô hình swarm; viết `docsQ` | Chưa viết code swarm. Chưa thử bản gộp trên Windows |

---

## 2. Quy trình cho mỗi phiên

### Bắt đầu

```powershell
git switch feat/swarm
git status --short              # có gì chưa commit không?
git log --oneline -5            # khớp với bảng tiến độ không?
go build ./... ; go test ./src/group ./src/swarm ./src/codephrase
```
(`./src/swarm` có từ Phase 1.) Sau đó đọc mục 1, mở phase đang ghi ở dòng **Tiếp theo**, làm việc đầu tiên chưa đánh dấu.

**Câu lệnh mẫu để giao cho AI ở phiên mới:**
> Đọc `docsQ/03-ke-hoach.md` mục 1 và 2, rồi làm tiếp việc ghi ở dòng "Tiếp theo". Xong thì chạy test, cập nhật mục 1 và dừng lại cho tôi xem.

### Kết thúc (kể cả khi phải dừng giữa chừng)

1. Chạy `gofmt -l src/swarm src/group` (không được in gì) và test của phase.
2. Đánh dấu `[x]` các việc đã xong trong phase.
3. Cập nhật mục 1: bảng tiến độ, dòng **Tiếp theo**, thêm một dòng nhật ký. Dừng giữa chừng thì ghi rõ hàm nào đang dở và lỗi đang gặp.
4. Commit code **cùng với** file này, để tiến độ và code luôn khớp nhau.

### Quy tắc

- **Mỗi việc (1.1, 1.2…) là một commit.** Commit phải build được và qua test.
- Không sửa hành vi của `croc send`, `croc` (nhận), và các chế độ `seq`, `par`, `p2p`.
- Code mới đặt trong `src/swarm`. Trong `src/group` chỉ thêm file `swarm_*.go` và vài điểm nối nhỏ, để ít xung đột với người làm nhánh khác.
- Không in, không ghi log khoá và mã.
- Giải thích bằng chú thích tiếng Việt như code của nhóm.

---

## 3. Mục tiêu

**Một câu:** ai có chunk nào thì gửi được chunk đó ngay, không phải đợi nhận xong cả file.

| Tiêu chí | Đo bằng | Mục tiêu |
|---|---|---|
| Nhanh hơn `p2p` khi upload là nút thắt | Cùng máy, cùng `--throttleUpload`, N = 4 | Tổng thời gian ngắn hơn `p2p` ở cả 3 lần đo |
| Người gửi upload ít | Log | ≤ 1,2 lần cỡ file khi không ai rớt |
| Đúng dữ liệu | SHA-256 | 100 % người nhận khớp |
| Chống gian lận | Một máy gửi chunk sai | Bị phát hiện ngay ở chunk đó, mọi người vẫn nhận đúng |
| Chịu lỗi | Một máy thoát giữa chừng | Những người còn lại vẫn xong |
| Thoát sớm được | Origin thoát khi có 2 người đủ file; rồi tắt đột ngột 1 máy trực | Những người còn lại vẫn nhận đúng |
| Không mất phần đã tải | Tắt hết các máy trực rồi chạy lại | Chỉ tải phần còn thiếu |
| Gửi được thư mục | So SHA-256 từng file | Đủ file, đúng cấu trúc |
| Không phá cái cũ | Test sẵn có | Qua hết |

**Ngoài phạm vi** cho tới Phase 7: đi qua Internet, giao diện đồ hoạ, trình duyệt.

---

## 4. Thiết kế

### 4.1 Tái sử dụng gì, viết mới gì

| Phần | Nguồn |
|---|---|
| Mã nhóm, vào nhóm, PAKE, kênh điều khiển mã hoá | Có sẵn: `src/group/codes.go`, `control.go` |
| Biết ai nối thẳng được tới ai | Có sẵn: `probe.go`, `topology.go` |
| Vòng lặp sự kiện của origin, heartbeat, phát hiện rớt | Có sẵn: `origin.go`, `member.go` |
| Giới hạn upload mỗi máy | Có sẵn: `croc.Options.UploadLimiter` / `newLimiter` |
| Khung tin TCP, AES-GCM | Có sẵn: `src/comm`, `src/crypt` |
| Log JSONL, report | Có sẵn, thêm sự kiện |
| **Danh sách hash chunk, bitfield, file tạm** | **Mới**: `src/swarm` |
| **Thuật toán chọn chunk** | **Mới**: `src/swarm` |
| **Kết nối chunk giữa các máy** | **Mới**: `src/swarm` |

### 4.2 Bức tranh chung

```
                    ORIGIN (có đủ file)
        kênh điều khiển (đã có, qua relay, mã hoá)
          │ manifest, danh sách máy, khoá từng cặp
   ┌──────┼──────────────┐
   ▼      ▼              ▼
 MAY 1 ◄──► MAY 2 ◄──►  MAY 3        kết nối chunk (mới, TCP thẳng trong LAN)
   ▲________________________▲        mỗi kết nối dùng được CẢ HAI CHIỀU
```

Quyết định **chunk nào, lấy từ ai** do **chính người nhận** đưa ra, dựa trên tin `HAVE` của các máy nối thẳng với nó. Origin không phải duyệt từng chunk, nên không bị độ trễ của relay làm chậm.

### 4.3 Manifest

- `ChunkSize`: nhỏ nhất là 256 KiB, gấp đôi dần cho tới khi số chunk ≤ 8192.
- `Hashes`: SHA-256 của từng chunk (32 byte mỗi chunk).
- Lý do có trần 8192: kênh điều khiển từ chối tin quá 1 MiB (`maxControlMessage`, `src/group/control.go:23`). 8192 × 32 byte = 256 KiB, qua base64 và JSON khoảng 350 KiB, vẫn lọt.

| Cỡ file | ChunkSize | Số chunk |
|---|---|---|
| 20 MiB | 256 KiB | 80 |
| 1 GiB | 256 KiB | 4096 |
| 2 GiB | 256 KiB | 8192 |
| 10 GiB | 2 MiB | 5120 |

Manifest đi từ origin tới từng người qua kênh đã mã hoá, nên người chuyển tiếp không sửa được. Manifest còn chứa danh sách file (mục 4.10); thư mục nhiều file có thể làm nó vượt 1 MiB, nên origin gửi thành **nhiều phần** ≤ 512 KiB, kèm SHA-256 của cả manifest để ghép xong thì kiểm tra.

### 4.4 Khoá giữa hai máy

```
master  = 32 byte ngẫu nhiên, CHỈ origin giữ
khoá(a,b) = HMAC-SHA256(master, "croc-swarm-v1|pair|" + min(a,b) + "|" + max(a,b))
```

Origin gửi cho mỗi máy khoá của **các cặp có nó**. Không dùng một khoá chung cho cả nhóm, vì khi đó thành viên A giả làm B được, gửi chunk sai và B bị cấm oan.

### 4.5 Bắt tay khi nối

```
A → B : "croc-swarm-v1", idA, idB, nonceA (32 byte)
B → A : nonceB (32 byte)
hai bên: HKDF-SHA256(khoá(a,b), salt = nonceA‖nonceB, info = "croc-swarm-v1|idA|idB")
         → khoá chiều A→B, khoá chiều B→A
hai bên: gửi HELLO đã mã hoá. Giải mã được = bên kia đúng là máy đó.
```

Mỗi khung sau đó có dạng `[seq: 8 byte][loại: 1 byte][nội dung]`, mã hoá bằng `crypt.EncryptAEADTo` rồi gửi bằng `comm.Send`. `seq` phải tăng đúng 1 mỗi khung, để không ai phát lại được khung cũ.

| Loại | Nội dung | Nghĩa |
|---|---|---|
| `HELLO` | rỗng | Xác nhận khoá |
| `BITFIELD` | mảng bit | Tôi đang có những chunk này |
| `HAVE` | số thứ tự chunk | Tôi vừa có thêm chunk này |
| `REQUEST` | số thứ tự chunk | Cho tôi chunk này |
| `PIECE` | số thứ tự, vị trí trong chunk, ≤ 32 KiB dữ liệu | Một phần của chunk |
| `REJECT` | số thứ tự chunk | Tôi bận hoặc không có, hỏi người khác |
| `ASK_STAY`, `STAY_OK`, `STAY_NO` | rỗng | Nhờ trực thay và trả lời (mục 4.9, Phase 5) |

### 4.6 Chọn chunk

Người nhận lặp lại, giữ tối đa 8 yêu cầu đang chờ:
1. Chỉ xét chunk mình chưa có và chưa xin.
2. Chọn chunk **hiếm nhất** trong số các máy nối thẳng. Bằng nhau thì chọn ngẫu nhiên, để mọi người không cùng xin một chunk.
3. Lấy từ máy đang có ít yêu cầu nhất từ mình; ưu tiên thành viên hơn origin.
4. Còn rất ít chunk thì xin cùng lúc từ hai máy (*endgame*, Phase 5).

### 4.7 Super-seeding

Nếu origin nói thật là "tôi có đủ mọi chunk", ai cũng xin origin và origin phải upload nhiều lần. Vì vậy:
- Origin chỉ **hé lộ** (gửi `HAVE`) cho mỗi người tối đa 4 chunk mà chưa ai có.
- Người đó tải xong và báo `HAVE` thì origin hé lộ chunk tiếp theo.
- Chunk đã hé lộ mà người giữ nó rớt mạng, và không còn ai có, thì hé lộ lại cho người khác.
- Người không nối được tới thành viên nào ngoài origin thì được hé lộ tất cả.

### 4.8 Khi có lỗi

| Tình huống | Xử lý |
|---|---|
| Chunk sai SHA-256 | Người nhận bỏ chunk, tự ngắt máy đó, báo origin. Origin cấm cả nhóm khi có **từ 2 người** báo (tránh một người vu oan) |
| Máy rớt | Kênh điều khiển phát hiện sau tối đa 15 s; kết nối chunk đứt thì biết ngay, chuyển sang máy khác |
| Vào muộn | Origin gửi manifest và danh sách máy; báo cho các máy cũ |
| Không nối thẳng được với ai | Dùng lại cách `p2p`: nhận cả file qua relay từ một người đã xong |
| Xong | Kiểm tra SHA-256 từng file. Được thoát theo quy tắc ở mục 4.9 |

### 4.9 Người gửi thoát sớm

> Tên mục giữ nguyên, nhưng mục này nói về việc thoát của **cả người gửi lẫn người nhận**.

**Nguyên tắc:** không ai bị bắt ở lại theo tên. Nhóm chỉ cần **luôn còn 2 máy trực**, tức hai máy giữ đủ file và mọi máy chưa xong đều nối thẳng tới được. Cần 2 chứ không phải 1, để một máy tắt đột ngột cũng không sao. (Chốt ngày 2026-12-23.)

| Ai | Khi nào được thoát |
|---|---|
| Người nhận đã xong, **người gửi còn online** | **Ngay lập tức.** Người gửi có đủ file nên chịu trách nhiệm |
| Người gửi | Khi có 2 máy trực. Nếu mọi người nhận xong đều đã về thì người gửi ở lại, như croc gốc |
| Người nhận đã xong, người gửi đã thoát | Ngay, nếu không phải một trong 2 máy trực. Máy trực được về khi có máy khác nhận trực thay, hoặc khi cả nhóm xong |
| Bất kỳ ai, muốn thoát ngay | **Luôn được**: nhấn Ctrl+C lần thứ hai. Chương trình chỉ cảnh báo, không giữ người dùng |

**Người gửi bàn giao:**
```
origin → mọi member : group-swarm-handover {danh sách máy còn lại, ai đủ file, 2 máy trực}
member → origin     : group-swarm-handover-ok
origin              : đợi đủ trả lời (tối đa 10 s), in tổng kết tới lúc đó, thoát
```

**Đổi máy trực khi không còn người gửi** (khung mới trên kết nối giữa các máy):
```
máy trực muốn về → máy đủ file khác : ASK_STAY
máy kia                             : STAY_OK (từ giờ nó là máy trực) hoặc STAY_NO
```
- Chưa nhận được `STAY_OK` thì chưa được tính là bàn giao xong.
- Máy đang tự xin về thì trả lời `STAY_NO`. Nếu hai máy cùng xin về một lúc, máy có ID nhỏ hơn được ưu tiên về trước. Nhờ vậy không xảy ra cảnh cả hai cùng tưởng máy kia ở lại.
- Máy vừa nhận đủ file tự báo mình sẵn sàng trực thay.

**Màn hình của máy trực:** `Bạn đã có đủ file. Đang giúp 1 máy nữa, còn khoảng 13 giây. Ctrl+C để xin về.` Thời gian còn lại tính từ số chunk còn thiếu và tốc độ hiện tại.

**Khi mọi thứ vẫn hỏng** (cả hai máy trực cùng tắt): máy chưa xong đợi 60 s không có chunk mới thì dừng, **giữ lại phần đã tải** và hướng dẫn tải tiếp (mục 4.11).

**Các điểm khác:**
- Khoá từng cặp và manifest đã nằm ở các member từ đầu, nên người gửi thoát rồi họ vẫn trao đổi như cũ. Member mất kênh điều khiển thì không dừng như hiện nay.
- **Không nhận thêm người mới** sau khi người gửi thoát: người vào muộn không có cách nào biết member còn lại có tráo file hay không.
- Người gửi: cờ `--leave-when-safe` thì tự thoát khi đủ điều kiện. Không có cờ thì màn hình in `Có thể thoát an toàn: nhấn Enter`.

### 4.10 Gửi thư mục

Không nén thành zip, vì khi đó cả hai phía đều tốn gấp đôi ổ đĩa. Thay vào đó, xếp mọi file nối đuôi nhau thành **một dãy byte ảo** rồi chia chunk trên dãy đó:

```
file:    [  a.txt  ][        anh/b.jpg        ][ c.pdf ]
chunk:   [    0    ][    1    ][    2    ][    3     ]     một chunk có thể chứa phần của nhiều file
```

- Manifest có `Files []FileEntry`; gửi một file chỉ là trường hợp danh sách có một phần tử.
- Mọi phần khác (chọn chunk, kết nối, super-seeding) chỉ biết chunk, **không phải sửa gì**. Đó là lý do làm ngay ở Phase 1; thêm sau sẽ phải viết lại `store.go`.
- Liệt kê file: dùng lại `croc.GetFilesInfo`.
- Phía nhận: mọi đường dẫn từ mạng phải qua `receivefs.ValidateEntries` và chỉ ghi qua `receivefs.Root`, để không ai ghi được file ra ngoài thư mục nhận (`../`, đường dẫn tuyệt đối, tên thiết bị của Windows như `CON`).
- Giữ thư mục rỗng. Liên kết tượng trưng (symlink) thì bỏ qua và báo số lượng.
- Giới hạn 10.000 file mỗi lần gửi. Nhiều hơn thì báo người gửi nén lại trước.
- Chỉ có ở `--mode swarm`. Ba chế độ cũ vẫn chỉ nhận một file.

### 4.11 Tải tiếp phần còn thiếu

Lưới an toàn cuối cùng: dù mọi người đã về, phần đã tải không bị mất.

- Người nhận giữ thư mục `.croc-group/<mã manifest>` gồm file tạm và bitfield. *Mã manifest* = SHA-256 của danh sách đường dẫn, kích thước và hash các chunk (không tính thời gian sửa file).
- **Bất kỳ ai có đủ file** (người gửi, hoặc một người đã nhận xong) chạy lại `croc group send --mode swarm` với cùng file. Cùng nội dung thì ra cùng mã manifest.
- Người nhận chạy `croc group join` với mã nhóm mới, vào cùng thư mục nhận. Thấy mã manifest trùng thì băm lại các chunk đã có và chỉ xin phần thiếu.
- Không cần thêm tin nhắn nào vào giao thức.
- Phần tải dở quá 7 ngày thì xoá ở lần chạy sau.

---

## 5. Các phase

### Phase 0: chuẩn bị ✅

- [x] 0.1 Tạo `feat/swarm` từ croc 11.7.5
- [x] 0.2 Gộp `nvl-group`, sửa `codephrase.go`
- [x] 0.3 Đo croc gốc và `seq`/`par`/`p2p` ([minh-chung](minh-chung/README.md))
- [x] 0.4 Mô hình swarm để kiểm tra ý tưởng
- [x] 0.5 Viết `docsQ`

---

### Phase 1: manifest, bitfield và lưu chunk

**Mục tiêu:** phần lõi không đụng tới mạng, dễ test nhất.
**File mới:** `src/swarm/doc.go`, `manifest.go`, `bitfield.go`, `store.go` và file test tương ứng.

- [ ] **1.1 `manifest.go`**
  ```go
  type FileEntry struct {
      Path    string    `json:"path"` // dùng "/", tính từ thư mục nhận
      Size    int64     `json:"size"`
      Mode    uint32    `json:"mode"`
      ModTime time.Time `json:"modTime"`
      SHA256  []byte    `json:"sha256"`
  }
  type Manifest struct {
      Files     []FileEntry `json:"files"` // một file = một phần tử (mục 4.10)
      EmptyDirs []string    `json:"emptyDirs,omitempty"`
      Size      int64       `json:"size"` // tổng
      ChunkSize int64       `json:"chunkSize"`
      Hashes    [][]byte    `json:"hashes"` // mỗi phần tử 32 byte
  }
  func ChunkSizeFor(size int64) int64
  func BuildManifest(ctx context.Context, src []SourceFile, emptyDirs []string) (*Manifest, error) // đọc MỘT lần, băm cả chunk lẫn từng file
  func (m *Manifest) Validate() error                 // dữ liệu từ mạng: kiểm tra trước khi cấp bộ nhớ
  func (m *Manifest) ChunkRange(i int) (offset, length int64) // chunk cuối có thể ngắn hơn
  func (m *Manifest) Check(i int, data []byte) bool
  func (m *Manifest) Spans(i int) []Span // chunk i nằm ở những file nào: {File, Offset, Length}
  ```
- [ ] **1.2 `bitfield.go`:** `Set`, `Has`, `Count`, `Full`, `Bytes`, `ParseBitfield(data, n)` (từ chối sai độ dài và bit thừa).
- [ ] **1.3 `store.go`:** file tạm và trạng thái chunk.
  ```go
  func CreateStore(tempDir string, m *Manifest) (*Store, error) // người nhận
  func OpenComplete(src []SourceFile, m *Manifest) (*Store, error) // origin
  func (s *Store) WriteChunk(i int, data []byte) error // sai hash → ErrBadChunk, không ghi
  func (s *Store) ReadAt(i int, offset int64, buf []byte) (int, error) // chưa có chunk → ErrMissing
  func (s *Store) Have() Bitfield // bản sao
  func (s *Store) Finish(destDir string) error // băm lại từng file rồi chuyển vào thư mục nhận
  ```
- [ ] **1.4 Nhiều file:** `Spans`, ghi và đọc chunk nằm vắt qua nhiều file, thư mục rỗng, kiểm tra đường dẫn bằng `src/receivefs`.

- [ ] **1.5 Mở lại phần tải dở:** `func (m *Manifest) ID() string`; `func ResumeStore(tempDir string, m *Manifest) (*Store, error)` đọc bitfield đã lưu rồi **băm lại** từng chunk được đánh dấu, chunk sai thì bỏ dấu (mục 4.11).

**Test bắt buộc:** file rỗng, 1 byte, đúng bội số, dư 1 byte; 50 file nhỏ nằm chung một chunk; đường dẫn `../x`, `C:\x`, `CON`, hai tên chỉ khác hoa thường đều bị từ chối; `Validate` với số hash sai, `ChunkSize` = 0, số âm; ghi chunk sai hash; ghi song song với `-race`; `ReadAt` vẫn chạy được trong và sau `Finish`.

**Dễ sai:**
- Trên Windows **không đổi tên được file đang mở**. `Finish` phải khoá, đóng file, đổi tên, mở lại, rồi mới mở khoá.
- Cờ `Set` chỉ bật **sau khi** ghi xong, nếu không máy khác đọc được dữ liệu rỗng.

**Xong khi:** `go test ./src/swarm` qua. **Commit:** `feat(swarm): add manifest, bitfield and chunk store`

---

### Phase 2: chọn chunk và super-seeding

**Mục tiêu:** hai hàm thuần (không mạng, không đồng hồ) giống cách nhóm viết `schedule.go`.
**File mới:** `src/swarm/picker.go`, `seeder.go`.
**Tham khảo:** hàm `pick` và `reveal` trong [mo-hinh/main.go](minh-chung/mo-hinh/main.go).

- [ ] **2.1 `picker.go`**
  ```go
  type PeerView struct { ID int; Have Bitfield; Inflight int; IsOrigin bool }
  type PickInput struct { Mine Bitfield; Requested map[int]bool; Peers []PeerView; MaxPerPeer int; Rand *rand.Rand }
  func Pick(in PickInput) (chunk, peer int, ok bool)
  ```
- [ ] **2.2 `seeder.go`**
  ```go
  type Seeder struct { ... }
  func NewSeeder(chunks, window int) *Seeder
  func (s *Seeder) PeerJoined(id int, onlyOrigin bool) ; PeerLeft(id int)
  func (s *Seeder) PeerHas(id, chunk int)
  func (s *Seeder) Reveal(id int) []int // chunk mới được hé lộ cho máy id
  ```
- [ ] **2.3 Test mô phỏng:** N máy, vòng lặp theo "nhịp", không mạng. Kiểm tra mọi người nhận đủ và mỗi chunk rời origin đúng một lần khi không ai rớt.

**Test bắt buộc:** chọn đúng chunk hiếm nhất; không chọn chunk đang xin; máy đã đầy chỗ thì bỏ qua; người giữ chunk rớt thì chunk được hé lộ lại; máy chỉ thấy origin nhận đủ file.

**Dễ sai:** treo khi chunk đã hé lộ cho một máy rồi máy đó rớt. Test `PeerLeft` cho đúng trường hợp này.

**Xong khi:** test qua, mô phỏng N = 2, 4, 10, 30 đều kết thúc. **Commit:** `feat(swarm): add rarest-first picker and super-seeding`

---

### Phase 3: kết nối mã hoá giữa các máy

**Mục tiêu:** hai tiến trình trao đổi chunk an toàn qua TCP.
**File mới:** `src/swarm/keys.go`, `wire.go`, `peer.go`, `node.go`.

- [ ] **3.1 `keys.go`:** `NewMaster`, `PairKey(master, a, b)`, `sessionKeys(pairKey, nonceA, nonceB, idA, idB)`.
- [ ] **3.2 `wire.go`:** mã hoá/giải mã khung ở mục 4.5, kiểm tra `seq`, giới hạn cỡ khung 64 KiB, thời hạn đọc/ghi.
- [ ] **3.3 `peer.go`:** một kết nối. Một goroutine đọc, một goroutine ghi; dùng được hai chiều.
- [ ] **3.4 `node.go`:** một máy trong swarm.
  ```go
  type Config struct {
      ID int; Store *Store; Manifest *Manifest
      Limiter *rate.Limiter           // dùng chung với croc group
      Seed bool                       // origin
      OnProgress func(have int); OnBadPeer func(peer, chunk int)
  }
  func NewNode(cfg Config) (*Node, error)
  func (n *Node) Port() int
  func (n *Node) SetPeers(peers []Peer) // {ID, Addrs, Key}: thêm, bớt máy
  func (n *Node) Run(ctx context.Context) error // người nhận: trả về khi đủ file
  ```

**Test bắt buộc:** 1 origin + 3 người trên 127.0.0.1 nhận đúng file; sai khoá bị từ chối; khung bị sửa 1 bit hoặc phát lại thì ngắt; đóng `ctx` thì mọi goroutine thoát; giới hạn tốc độ đúng khi phục vụ nhiều người; chạy với `-race`.

**Dễ sai:**
- Hai máy cùng nối tới nhau tạo ra hai kết nối. Quy tắc: giữ kết nối do máy có **ID nhỏ hơn** mở.
- Probe có hướng (A tới được B, B chưa chắc tới được A). Cả hai cùng thử nối, bên nào được thì dùng, vì một kết nối dùng được cả hai chiều.
- Gọi `limiter.WaitN(n)` với `n` lớn hơn burst sẽ lỗi. Mỗi `PIECE` ≤ 32 KiB nên an toàn.
- Dùng cổng cố định **9050–9059**, cùng kiểu với probe (9040–9049), để mở firewall theo dải.

**Xong khi:** test qua với `-race`. **Commit:** `feat(swarm): add encrypted peer connections`

---

### Phase 4: ghép vào `croc group --mode swarm`

**Mục tiêu:** chạy được từ dòng lệnh, trường hợp mọi thứ suôn sẻ, trong LAN.
**File mới:** `src/group/swarm_origin.go`, `swarm_member.go`, `swarm_test.go`.
**File sửa (ít nhất có thể):**

| File | Sửa gì |
|---|---|
| `src/message/message.go` | Thêm các loại tin bên dưới |
| `src/group/protocol.go` | Struct của các tin; tăng `protocolVersion` lên 2 |
| `src/group/schedule.go` | Hằng `modeSwarm` |
| `src/group/origin.go` | `NewOrigin` nhận mode mới, và nhận thư mục khi mode là `swarm`; `maybeStart` gọi `startSwarm`; `onMemberMessage` thêm các `case`; `allFinished` tính trạng thái mới |
| `src/group/member.go` | `loop` thêm `case`; mở cổng swarm trước khi gửi hello |
| `src/cli/group.go` | Mô tả của cờ `--mode` |
| `scripts/group/firewall.ps1` | Mở thêm 9050–9059 |
| `scripts/group/thu-1-may.ps1` | Thêm `"swarm"` vào `ValidateSet` của `$Mode` (dòng 31) |

- [ ] **4.1 Tin nhắn**

  | Tin | Hướng | Nội dung |
  |---|---|---|
  | `group-hello` (thêm trường) | member → origin | `swarmPort` |
  | `group-swarm-manifest` | origin → member | một phần manifest (thứ tự, tổng số phần) |
  | `group-swarm-start` | origin → member | SHA-256 của manifest, danh sách máy kèm khoá cặp |
  | `group-swarm-peers` | origin → member | danh sách máy mới nhất |
  | `group-swarm-progress` | member → origin | số chunk đã có; mỗi giây một lần |
  | `group-swarm-bad` | member → origin | máy nào gửi sai chunk nào |
  | `group-swarm-done` | member → origin | SHA-256, số byte nhận từ từng máy |

- [ ] **4.2 Origin:** tạo manifest **trong lúc** chờ người vào; `startSwarm` gửi start cho mọi người và chạy `Node` với `Seed: true`.
- [ ] **4.3 Member:** nhận start, tạo `Store` trong `.croc-group`, chạy `Node`, xong thì `Finish` và báo done, vẫn phục vụ tới khi nhận `group-finished` (quy tắc thoát sớm làm ở Phase 5).
- [ ] **4.4 CLI, `firewall.ps1`, `thu-1-may.ps1`.**
- [ ] **4.5 Thư mục:** `croc group send --mode swarm <thư mục>`; các chế độ khác báo lỗi rõ ràng như hiện nay.
- [ ] **4.6 Test:** thêm vào kiểu `group_test.go`: 3 member chế độ `swarm`; có ít nhất một chunk lấy từ member khác; không lộ bí mật ra màn hình và log (mở rộng `TestGroupNoSecretsOnScreen`).

**Dễ sai:**
- `onDone` hiện tại gắn với `AssignmentID`; swarm không có lượt nên cần hàm riêng `onSwarmDone`.
- Mọi trạng thái của origin chỉ được sửa trong vòng lặp sự kiện. `Node` chạy goroutine riêng thì phải dùng `o.emit(...)`.
- Hạn chót: không tính theo lượt nữa. Báo hỏng khi một máy **không có thêm chunk nào trong 60 s**.

**Xong khi:** lệnh sau chạy đúng trên một máy và cả 3 file khớp SHA-256:
```powershell
.\scripts\group\thu-1-may.ps1 -Members 3 -SizeMB 20 -Throttle 4M -Mode swarm
```
**Commit:** `feat(group): add swarm mode`

---

### Phase 5: xử lý lỗi

- [ ] **5.1 Gian lận:** `--corrupt-forward` ở chế độ swarm sửa 1 bit khi phục vụ chunk. Người nhận ngắt ngay; origin cấm khi có từ 2 người báo.
- [ ] **5.2 Rớt giữa chừng:** tắt một member khi đang chạy; những người khác vẫn xong.
- [ ] **5.3 Vào muộn:** member vào sau khi đã bắt đầu vẫn nhận đủ, origin không gửi lại chunk đã có người giữ.
- [ ] **5.4 Không nối thẳng được:** member không tới được ai thì chờ một người xong rồi nhận kiểu `p2p` qua relay (dùng `planTransfers` sẵn có).
- [ ] **5.5 Endgame:** còn ≤ 8 chunk thì xin từ hai máy, chunk nào tới trước thì lấy.
- [ ] **5.6 Member không dừng khi mất origin:** ở chế độ swarm, `loop` mất kênh điều khiển thì chuyển sang tự hoàn tất (mục 4.9).
- [ ] **5.7 Origin thoát khi có 2 máy trực:** điều kiện an toàn, tin `group-swarm-handover` và `-ok`, cờ `--leave-when-safe`, dòng nhắc nhấn Enter. *Test:* một máy chậm, origin thoát khi có 2 người xong, mọi file đúng; chưa đủ 2 thì origin **không** được coi là an toàn.
- [ ] **5.8 Người nhận thoát sớm:** hàm thuần `CanLeave(self, full, unfinished, reach, originOnline) bool`; khung `ASK_STAY`, `STAY_OK`, `STAY_NO`; Ctrl+C lần 1 là xin về, lần 2 là thoát ngay. *Test:* hai máy trực cùng xin về một lúc thì vẫn còn đủ người trực; tắt đột ngột một máy trực thì máy chậm vẫn xong.
- [ ] **5.9 Tải tiếp:** `croc group join` nhận ra phần tải dở theo mã manifest. Phải bỏ `defer os.RemoveAll(...)` trong `RunMember` (`src/group/member.go`) khi file chưa đủ, vì hiện nay thư mục tạm luôn bị xoá lúc thoát. *Test:* dừng ở khoảng 50 %, chạy lại từ một người gửi **khác**, chỉ tải phần thiếu.

Mỗi việc có một test tự động. Hook `probeBlocked` có sẵn giúp giả lập hai mạng khác nhau trên một máy.

**Xong khi:** `go test -race ./src/group ./src/swarm` qua 3 lần liên tiếp. **Commit:** mỗi việc một commit `feat(group): ...` hoặc `fix(group): ...`

---

### Phase 6: log, report và đo đạc

- [ ] **6.1 Log:** `swarm_started`, `swarm_member_done` (byte nhận từ origin, từ member), `swarm_bad_chunk`, `swarm_finished` (byte origin gửi **thật**, kể cả phần bị bỏ).
- [ ] **6.2 Report:** `croc group report` hiện được cả bốn chế độ trên cùng bảng.
- [ ] **6.3 Đo một máy:** thêm `swarm` vào [bench.sh](minh-chung/bench.sh); N = 4 và 10, mỗi cấu hình 3 lần.
- [ ] **6.4 Đo nhiều laptop:** theo cách của [THU_NHOM.md](../docs/THU_NHOM.md); 3–5 máy, có và không có giới hạn tốc độ, cả wifi lẫn dây.
- [ ] **6.5 Cập nhật [02-so-sanh.md](02-so-sanh.md):** thay số của mô hình bằng số đo thật.

**Xong khi:** có bảng bốn chế độ với số đo thật. Swarm không nhanh hơn ở trường hợp nào thì ghi rõ trường hợp đó.

---

### Phase 7: tuỳ chọn

Chỉ làm khi Phase 6 đã xong. Mỗi mục độc lập với nhau.

- [x] 7.1 Tải tiếp sau khi tắt máy: đã chuyển thành việc 1.5 và 5.9.
- [ ] 7.2 **Chunk qua relay:** cặp máy không nối thẳng được mở một room riêng trên relay và chạy cùng giao thức ở mục 4.5.
- [ ] 7.3 **Chunk qua Internet:** đường Tailcat sẵn có của croc.
- [ ] 7.4 **Relay phát lại 1→N** (ý tưởng trong tài liệu đề xuất ban đầu), cho trường hợp người nhận upload yếu.
- [ ] 7.5 **Nhận người mới sau khi origin đã thoát:** cần cách để người vào muộn kiểm tra manifest, ví dụ origin ký manifest và hai bên so mã xác nhận.

---

## 6. Lệnh hay dùng

```powershell
go build -o croc-nvl.exe .
go test ./src/swarm ./src/group
go test -race ./src/swarm ./src/group     # trên Windows cần cài gcc
go test -run TestTenTest -v ./src/swarm
gofmt -l src/swarm src/group
go vet ./src/swarm ./src/group
.\croc-nvl.exe group report --md logs
```

Trước khi mở Pull Request, `AGENTS.md` của repo yêu cầu chạy `go fix ./...` rồi `go test ./...`.

---

## 7. Rủi ro

| Rủi ro | Khả năng | Cách giảm |
|---|---|---|
| Swarm không nhanh hơn trên wifi chung | **Cao** nếu không giới hạn tốc độ | Đây là giới hạn vật lý, giải thích ở [02-so-sanh.md, mục 6](02-so-sanh.md#6-khi-nào-swarm-không-giúp-ích). Đo có giới hạn upload và ghi rõ điều kiện |
| Goroutine bị treo hoặc rò rỉ | Trung bình | `-race`; test đếm goroutine sau khi đóng; mọi lần chờ đều nghe `ctx` |
| Firewall Windows chặn cổng mới | Trung bình | Cập nhật `firewall.ps1`; không nối được thì quay về `p2p` |
| Xung đột với người làm nhánh khác | Trung bình | Code mới ở file riêng; gộp gốc chung hằng tuần |
| Nhóm khó giải thích code khi thầy hỏi | Trung bình | Mỗi phase tách được để một người phụ trách và trình bày |
| Cả hai máy trực cùng tắt đột ngột | Thấp | Tải tiếp phần còn thiếu (mục 4.11) |
| Hết thời gian | – | Dừng sau Phase 4 vẫn có bản chạy được; 5.1, 5.2, 5.7 và 5.8 là phần nên có để demo |

---

## 8. Việc cần bạn và nhóm chốt

| # | Câu hỏi | Đề xuất | Cần trước |
|---|---|---|---|
| 1 | Brief của nhóm đang để "chia mảnh kiểu BitTorrent" **ngoài phạm vi** (mục 2, D6). Nhóm có đồng ý mở lại không? | Đồng ý, thêm thành chế độ mới, không bỏ `p2p` | Phase 1 |
| 2 | Hạn nộp hoặc demo tiếp theo là ngày nào? | Quyết định dừng ở phase nào | Phase 1 |
| 3 | Ai làm Phase 2, ai làm Phase 3, ai sửa L1 và L2? | Bạn làm Phase 1–3; thành viên kia sửa L1, L2 | Phase 2 |
| 4 | Có mấy laptop để đo, dùng wifi hay dây? | Ít nhất 4 máy; có switch dây càng tốt | Phase 6 |
| 5 | ~~Cần mấy người nhận đủ thì origin được thoát?~~ | **Đã chốt: 2** (2026-12-23) | – |
