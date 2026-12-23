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
| Đã xong | Phase 0–5, và Phase 6 trừ bước 2–4 của việc 6.4 |
| Lỗi đã sửa | L1, L2 (`c8302f7a`), L3 (`497c53fb`), L4 (`8fb84d71`) |
| **Tiếp theo** | **Việc 6.4, bước 2–4: đo trên 3–5 laptop.** Người làm trên các máy, không giao cho AI được ([cách làm](#64-việc-tiếp-theo-thử-trên-windows-và-nhiều-laptop)) |
| Đang chờ quyết định | Các mục ở [phần 8](#8-việc-cần-bạn-và-nhóm-chốt) |

### Bảng tiến độ

Ký hiệu: ✅ xong · 🔄 đang làm · ⬜ chưa làm · ⏸️ tạm hoãn

| Phase | Nội dung | Phụ thuộc | Trạng thái | Commit |
|---|---|---|---|---|
| 0 | Chuẩn bị: nhánh, gộp code, đo nền, tài liệu | – | ✅ | `88fe70a4` |
| 1 | Manifest, bitfield, lưu chunk | 0 | ✅ | `07945ae9`, `005bc1da`, `16cd5cb9` |
| 2 | Chọn chunk và super-seeding | 1 | ✅ | `cb164568` |
| 3 | Kết nối mã hoá giữa các máy | 1 | ✅ | `f629c33b`, `a530f664` |
| L | Sửa lỗi có sẵn L1, L2 | 0 | ✅ | `c8302f7a` |
| 4 | Ghép vào `croc group --mode swarm` | 1, 2, 3, L | ✅ | `7ad0aa6e`, `d2b95bf8`, `cef5ac09` |
| 5 | Xử lý lỗi, thoát sớm, tải tiếp | 4 | ✅ | `7ad0aa6e`, `d2b95bf8`, `cef5ac09` |
| 6 | Log, report, đo đạc, thử trên nhiều laptop | 5 | 🔄 6.4: xong bước 1 (Windows), còn bước 2–4 | `795619f8`, `497c53fb`, `8fb84d71` |
| 7 | Tuỳ chọn: qua Internet, relay phát lại | 6 | ⏸️ | |

**Báo thành viên kia:** `src/group` đã bị sửa (L1, L2, và các điểm nối của swarm). `protocolVersion` tăng từ 1 lên 2, nên bản build cũ và mới **không vào chung một nhóm được**.

### Lỗi có sẵn cần sửa

Đã sửa hết. L1, L2 phát hiện ngày 2026-12-23 khi đo `croc group` trên Linux ([log-trich.txt](minh-chung/log-trich.txt)); L3, L4 phát hiện cùng ngày, khi chạy lần đầu trên Windows.

- [x] **L1. Thành viên thoát hẳn khi relay ngắt kết nối tạm thời.** Trong một lần đo, 10 máy vào cùng lúc thì một máy báo `connection reset by peer` rồi thoát; origin chờ đủ 10 người nên cả nhóm không bắt đầu.
  - *Ở đâu:* `joinControl` (`src/group/control.go:270`) trả lỗi thường, `joinWithRetry` (`src/group/member.go:165`) coi mọi lỗi lạ là lỗi chết.
  - *Nguyên nhân (đã xác nhận bằng cách tái hiện: 40 máy vào cùng lúc, 7 máy bị ngắt):* relay chỉ cho 32 lượt bắt tay dở dang mỗi IP và đóng thẳng kết nối khi vượt (`src/tcp/tcp.go:296`). Dễ gặp khi nhiều máy sau một NAT cùng dùng relay công cộng.
  - *Cách sửa:* thêm `errRelayTemporary` cho lỗi mạng khi nối relay; `joinWithRetry` thử lại tối đa 5 lần, chờ ngẫu nhiên 1–3 s. Vẫn dừng ngay khi sai mã hoặc sai mật khẩu relay.
  - *Test:* `TestJoinRetriesWhenRelayInterrupts`, `TestJoinGivesUp`, `TestManyMembersJoinAtOnce`.
- [x] **L2. Probe báo "không nối được" dù nối được.** Mọi tiến trình ở cùng một máy mà mỗi lần chạy vẫn có tới 21 probe hỏng.
  - *Nguyên nhân:* origin nhờ máy cũ thử nối máy mới (`startProbes`, `src/group/origin_probe.go:99`) ngay sau khi gửi `group-welcome`. Máy mới chưa xử lý xong welcome thì chưa có khoá probe, nên đóng kết nối không trả lời (`answer`, `src/group/probe.go:153`).
  - *Hậu quả:* cặp máy đó bị coi là không đi thẳng được, có thể phải qua relay.
  - *Cách sửa:* chỉ gửi probe "máy cũ → máy mới" **sau khi** nhận kết quả probe đầu tiên của máy mới (trong `onProbeResult`), vì lúc đó chắc chắn nó đã có khoá.
  - *Test:* `TestProbeNeverFailsOnOneMachine` (code cũ: 28 probe hỏng, code mới: 0).
- [x] **L3. Sai mật khẩu relay nhưng máy nhận chỉ thấy "mất kết nối"** (chỉ trên Windows, có sẵn ở croc gốc).
  - *Nguyên nhân:* máy nhận gửi luôn gói `room` ngay sau mật khẩu. Relay trả lời `bad password` rồi đóng khi chưa đọc gói đó, nên Windows gửi RST và máy nhận mất câu trả lời.
  - *Cách sửa:* relay đọc nốt gói đó (tối đa 1 s) rồi mới đóng (`src/tcp/tcp.go`). **Đây là chỗ duy nhất sửa phần lõi của croc ở bước này.** Đăng nhập đúng thì không có gì thay đổi. Relay công cộng chưa có bản sửa này.
  - *Test:* `TestWrongPasswordAlwaysGetsAnswer` (code cũ mất 7–27 câu trả lời trên 40, code mới 0). `TestWrongPassword` của croc gốc, vốn chập chờn trên Windows, cũng hết hỏng.
- [x] **L4. Swarm đứng yên hàng chục giây khi truyền nhanh** (chỉ trên Windows).
  - *Hiện tượng:* 200 MB, 4 máy, không giới hạn tốc độ: có lần 1,1 s, có lần 33–35 s.
  - *Nguyên nhân:* chunk tới theo thứ tự ngẫu nhiên. Ghi một chunk ở gần cuối file mới buộc NTFS ghi số 0 xuống ổ cho mọi phần ở trước, và lệnh ghi đứng chờ. Ổ SSD đang chậm thì một chunk chờ tới 24,7 s.
  - *Cách sửa:* file tạm từ 16 MiB trở lên được đánh dấu *sparse* (`src/swarm/sparse_windows.go`), xong thì bỏ dấu.
  - *Tác dụng:* đo riêng phần truyền chunk, trung vị từ khoảng 2,3 s xuống 0,45 s. Sau khi sửa, 6 lần đo bằng chương trình thật mất 1,1–1,8 s.
  - *Còn lại:* ổ đĩa bị ghi quá tải thì chế độ nào cũng khựng được (`seq` có một lần 36,7 s), nên các lần 33–35 s ở trên có thể một phần do ổ đĩa.
  - *Test:* `TestPartFilesAreSparseUntilFinished`.

### Nhật ký

Mỗi phiên thêm **một dòng ở trên cùng**.

| Ngày | Ai | Đã làm | Dừng ở đâu, lưu ý |
|---|---|---|---|
| 2026-12-23 | Claude | **Xong bước 1 của việc 6.4: chạy được trên Windows 11.** Sửa L3, L4; sửa 4 test (xem 6.4); đo trên Windows, thử thư mục tiếng Việt, thoát sớm, tắt máy đột ngột, tải tiếp | Còn bước 2–4, cần người làm trên nhiều laptop. Một lần origin thoát chậm chưa rõ vì sao (xem 6.4). Chưa push |
| 2026-12-23 | Claude | **Sửa L1, L2. Xong Phase 4, 5 và 6 (trừ 6.4)**: chạy được `croc group send --mode swarm`, gửi thư mục, thoát sớm, tải tiếp, qua relay giữa hai mạng; đo năm cách gửi bằng chương trình thật | Còn việc 6.4, cần người làm vì phải có nhiều máy. **Chưa chạy trên Windows lần nào** (mới biên dịch thử). Chưa push |
| 2026-12-23 | Claude | **Xong Phase 2 và 3**: chọn chunk, super-seeding, kết nối mã hoá, `Node`. Tổng 64 test, chạy lặp 8 lần với `-race` | Chưa có lệnh để chạy tay; Phase 4 mới ghép vào `croc group`. Chưa chạy test trên Windows |
| 2026-12-23 | Claude | **Xong Phase 1**: `src/swarm` (manifest, bitfield, lưu chunk, thư mục, tải tiếp), 26 test, chạy với `-race` trên Linux | Chưa chạy test trên Windows: `go test ./src/swarm`. Khác thiết kế ban đầu ở 4 điểm, xem đầu Phase 1 |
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
Sau đó đọc mục 1, mở phase đang ghi ở dòng **Tiếp theo**, làm việc đầu tiên chưa đánh dấu.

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

Manifest đi từ origin tới từng người qua kênh đã mã hoá, nên người chuyển tiếp không sửa được. Manifest còn chứa danh sách file (mục 4.10); thư mục nhiều file có thể làm nó vượt 1 MiB, nên origin gửi thành **nhiều phần** ≤ 512 KiB, kèm SHA-256 của cả manifest để ghép xong thì kiểm tra. (Bản đã làm: mỗi phần 256 KiB.)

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
| `HAVE` | một hoặc nhiều số thứ tự chunk | Tôi vừa có thêm những chunk này |
| `REQUEST` | số thứ tự chunk | Cho tôi chunk này |
| `PIECE` | số thứ tự, vị trí trong chunk, ≤ 32 KiB dữ liệu | Một phần của chunk |
| `REJECT` | số thứ tự chunk | Tôi không đưa được chunk này, hỏi người khác |
| `NEED` | rỗng | Tôi đang kẹt, hãy hé lộ thêm (chỉ gửi cho origin) |
| `PING` | rỗng | Giữ kết nối; 30 s không nghe gì thì coi như đứt |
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
- "Chưa ai có" được tính **riêng cho từng cụm mạng**. Nếu không, khi cụm B đã đủ thì origin tưởng chunk nào cũng có người giữ và bỏ đói cụm A (test hai cụm: 14,5 s → khoảng 2 s sau khi sửa).
- Máy nào kẹt (2 s không có gì để xin) thì gửi `NEED`, và được hé lộ cả chunk đã có người khác giữ.

### 4.8 Khi có lỗi

| Tình huống | Xử lý |
|---|---|
| Chunk sai SHA-256 | Người nhận bỏ chunk, tự ngắt máy đó, báo origin. Origin cấm cả nhóm khi có **từ 2 người** báo (tránh một người vu oan) |
| Máy rớt | Kênh điều khiển phát hiện sau tối đa 15 s; kết nối chunk đứt thì biết ngay, chuyển sang máy khác |
| Vào muộn | Origin gửi manifest và danh sách máy; báo cho các máy cũ |
| Không nối thẳng được với origin | Mỗi cụm mạng khác có hai máy đại diện gặp origin trong một room riêng trên relay, chạy cùng giao thức ở 4.5; các máy còn lại lấy chunk từ hai máy đó |
| Probe đi được nhưng firewall chặn cổng swarm | Sau 8 s không nối được với ai thì cũng gặp origin qua relay |
| Không có thêm chunk nào trong 90 s | Origin coi máy đó là hỏng, để cả nhóm không chờ mãi |
| Xong | Kiểm tra SHA-256 từng file. Được thoát theo quy tắc ở mục 4.9 |

### 4.9 Người gửi thoát sớm

> Tên mục giữ nguyên, nhưng mục này nói về việc thoát của **cả người gửi lẫn người nhận**.

**Nguyên tắc:** không ai bị bắt ở lại theo tên. Nhóm chỉ cần **luôn còn 2 máy trực**, tức hai máy giữ đủ file và mọi máy chưa xong đều nối thẳng tới được. Cần 2 chứ không phải 1, để một máy tắt đột ngột cũng không sao. (Chốt ngày 2026-12-23.)

| Ai | Khi nào được thoát |
|---|---|
| Người nhận đã xong, **người gửi còn online** | **Ngay lập tức.** Người gửi có đủ file nên chịu trách nhiệm |
| Người gửi | Khi có 2 máy trực. Nếu mọi người nhận xong đều đã về thì người gửi ở lại, như croc gốc |
| Người nhận đã xong, người gửi đã thoát | Nhấn **Enter** để xin về: được về khi **hai máy đủ dữ liệu khác** nhận lời ở lại, hoặc khi mọi máy đang nối đều đủ |
| Bất kỳ ai, muốn thoát ngay | **Luôn được**: Ctrl+C, một lần. Chương trình không hỏi ai |

**Người gửi bàn giao:**
```
origin → mọi member : group-swarm-handover {các máy được nhờ giữ dữ liệu}
member → origin     : group-swarm-handover-ok
origin              : đợi đủ trả lời (tối đa 10 s), in tổng kết tới lúc đó, thoát
```

**Đổi máy trực khi không còn người gửi** (khung mới trên kết nối giữa các máy):
```
máy trực muốn về → máy đủ file khác : ASK_STAY
máy kia                             : STAY_OK (từ giờ nó là máy trực) hoặc STAY_NO
```
**Luật đã làm** (`src/group/swarm_leave.go`), đơn giản hơn thiết kế ban đầu: không có danh sách "máy trực" phải giữ đồng bộ. Máy nào muốn về cũng phải được **hai** máy đủ dữ liệu khác trả lời `STAY_OK`. Máy đã trả lời, đến lượt nó muốn về, cũng phải hỏi như vậy. Nhờ thế lúc nào cũng còn ít nhất hai máy.
- Hai máy cùng xin về một lúc: máy có ID nhỏ hơn được về trước.
- Máy vừa hứa ở lại trong lúc chính nó đang xin về thì phải hỏi lại từ đầu.
- `TestLeaveAlwaysKeepsTwo` cho 2–6 máy cùng xin về 300 lượt: lần nào cũng còn đúng hai máy.

**Khi mọi thứ vẫn hỏng** (cả hai máy trực cùng tắt): máy chưa xong đợi 60 s không có chunk mới thì dừng, **giữ lại phần đã tải** và hướng dẫn tải tiếp (mục 4.11).

**Các điểm khác:**
- Khoá từng cặp và manifest đã nằm ở các member từ đầu, nên người gửi thoát rồi họ vẫn trao đổi như cũ. Member mất kênh điều khiển thì không dừng như hiện nay.
- **Không nhận thêm người mới** sau khi người gửi thoát: người vào muộn không có cách nào biết member còn lại có tráo file hay không.
- Người gửi: cờ `--leave-when-safe` thì tự thoát khi đủ điều kiện. Không có cờ thì màn hình in `Có thể thoát an toàn, nhấn Enter`.
- Người nhận: cờ `--leave-when-done` thì tự xin về ngay khi nhận xong.

### 4.10 Gửi thư mục

Không nén thành zip, vì khi đó cả hai phía đều tốn gấp đôi ổ đĩa. Thay vào đó, xếp mọi file nối đuôi nhau thành **một dãy byte ảo** rồi chia chunk trên dãy đó:

```
file:    [  a.txt  ][        anh/b.jpg        ][ c.pdf ]
chunk:   [    0    ][    1    ][    2    ][    3     ]     một chunk có thể chứa phần của nhiều file
```

- Manifest có `Files []FileEntry`; gửi một file chỉ là trường hợp danh sách có một phần tử.
- Mọi phần khác (chọn chunk, kết nối, super-seeding) chỉ biết chunk, **không phải sửa gì**. Đó là lý do làm ngay ở Phase 1; thêm sau sẽ phải viết lại `store.go`.
- Liệt kê file: `swarmSource` (`src/group/swarm_common.go`), duyệt bằng `filepath.WalkDir`.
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

### Phase 1: manifest, bitfield và lưu chunk ✅

**Kết quả:** package `src/swarm`, chưa dùng mạng.

| Việc | File | Các hàm phase sau sẽ dùng |
|---|---|---|
| [x] 1.1, 1.4 Manifest, nhiều file | `src/swarm/manifest.go` | `BuildManifest(ctx, src, emptyDirs)`, `Validate()`, `ChunkCount()`, `ChunkRange(i)`, `ID()` |
| [x] 1.2 Bitfield | `src/swarm/bitfield.go` | `NewBitfield(n)`, `ParseBitfield(data, n)`, `Has`, `Set`, `Count`, `Full`, `Bytes`, `Clone` |
| [x] 1.3, 1.4 Lưu chunk | `src/swarm/store.go` | Người gửi: `OpenComplete(src, m)`. Người nhận: `CreateStore(root, dir, m)`. Cả hai: `WriteChunk(i, data)`, `ReadChunk(i, buffer)`, `Have()`, `Has(i)`, `Close()` |
| [x] 1.3 Hoàn tất | `src/swarm/finish.go` | `Finish(ctx, overwrite)` |
| [x] 1.5 Tải tiếp | `src/swarm/resume.go` | `ResumeStore(ctx, root, dir, m)`; trả về `ErrNoResume` thì gọi `CreateStore` |

**Khác thiết kế ban đầu:**
1. `ReadChunk` thay cho `ReadAt`: đọc cả chunk và **kiểm tra SHA-256 trước khi gửi**. Nếu người dùng sửa file trong lúc chia sẻ thì máy đó tự báo `ErrDiskChanged`, thay vì gửi chunk sai rồi bị cấm oan.
2. `Finish` có tham số `overwrite`. Khi là `false` mà thư mục nhận đã có file cùng tên thì trả về `ErrExists` và không đụng tới file nào.
3. Người nhận truyền vào `*receivefs.Root` thay cho đường dẫn, để mọi thao tác bị nhốt trong thư mục nhận.
4. File nhận được luôn có quyền đọc và ghi cho chủ file, kể cả khi file gốc chỉ đọc.

**Phase sau cần nhớ:**
- `Manifest` không được sửa sau khi tạo. Manifest từ mạng phải `Validate()` trước.
- `Root` phải mở cho tới khi `Store` đóng.
- Lỗi `ErrBadChunk` là lỗi của **máy gửi**; `ErrDiskChanged` là lỗi của **chính máy này**. Chỉ lỗi đầu mới được dùng để cấm.
- Nếu máy tắt đúng lúc `Finish` đang chuyển file thì các file đã chuyển sẽ phải tải lại ở lần sau. Chấp nhận được vì khoảng thời gian này rất ngắn.

**Tốc độ** (máy ảo 2 nhân, file 1 GiB): tạo manifest 1,4 s; đọc, kiểm tra và ghi mọi chunk 2,6 s; `Finish` 0,8 s. Manifest 8192 chunk chiếm 376 KiB khi thành JSON.

---

### Phase 2: chọn chunk và super-seeding ✅

**Kết quả:** `src/swarm/picker.go` (chọn chunk, chọn máy) và `src/swarm/seeder.go` (hé lộ chunk). Cả hai không biết gì về mạng; `sim_test.go` mô phỏng cả nhóm.

- [x] 2.1 `Picker`: `AddPeer`, `RemovePeer`, `PeerHas`, `Requested`, `Finished`, `Pick`
- [x] 2.2 `Seeder`: `PeerJoined`, `PeerLeft`, `PeerHas`, `Reveal(id, now, need)`
- [x] 2.3 Mô phỏng 1, 2, 4, 10, 30 máy: ai cũng nhận đủ, origin gửi mỗi chunk đúng một lần

**Khác thiết kế ban đầu:**
1. `Picker` giữ trạng thái thay vì là hàm thuần nhận cả danh sách mỗi lần, để không phải đếm lại độ hiếm của 8192 chunk sau mỗi tin.
2. Thêm khung `NEED` thay cho cờ `onlyOrigin`. Máy nào không có gì để xin trong 2 s thì tự báo origin. Cách này xử lý được mọi kiểu kẹt (bị cô lập, máy giữ chunk quá chậm, nối được một phần), không chỉ trường hợp chỉ nối được với origin.
3. Khi cứu máy kẹt, origin bỏ qua chunk đang có máy khác tải. Không có quy tắc này, trong test có một máy bị cô lập, origin phải upload 2,23 lần thay vì 2,00 lần.

Cửa sổ hé lộ 4 chunk được chọn sau khi mô phỏng 4, 8 và 16: cỡ lớn hơn không nhanh hơn, và làm origin gửi thừa nhiều hơn khi có máy bị cô lập.

---

### Phase 3: kết nối mã hoá giữa các máy ✅

**Kết quả:** các máy trao đổi chunk qua TCP thật, có mã hoá.

- [x] 3.1 `keys.go`: `NewMaster()`, `PairKey(master, a, b)`
- [x] 3.2 `wire.go`: bắt tay, khung mã hoá có số thứ tự
- [x] 3.3 `peer.go`: một kết nối, dùng được hai chiều
- [x] 3.4 `node.go`: một máy trong swarm

**Phase 4 dùng các hàm này:**
```go
ln, err := swarm.Listen()               // mở cổng 9050–9059 TRƯỚC, để báo số cổng trong group-hello
n, err := swarm.NewNode(swarm.Config{
    ID: id, Store: store, Listener: ln, Limiter: limiter,
    Seed:      true,                    // chỉ origin
    OnBadPeer: func(peer, chunk int) {}, // báo origin (group-swarm-bad)
    OnWarning: func(err error) {},
})
n.SetPeers([]swarm.Peer{{ID: 2, Origin: false, Addrs: []string{"192.168.1.5:9050"}, Key: key}})
err = n.Wait(ctx)                       // đủ mọi chunk; Node vẫn phục vụ tiếp
n.Stats()                               // số chunk đã có, byte nhận và gửi theo từng máy
n.Ban(id)                               // origin gọi khi có đủ người báo
n.Close()                               // rồi mới đóng Store
```

**Các tình huống đã có test ở tầng này:** máy gian lận, máy thoát giữa chừng, vào muộn, chỉ nối được một chiều, bị cô lập, máy im lặng, file nguồn bị sửa, tải tiếp, giới hạn upload, kẻ đứng giữa sửa, phát lại, bỏ hoặc đổi thứ tự khung.

**Tốc độ** ([swarm-code.csv](minh-chung/swarm-code.csv), mọi máy trong một tiến trình): 20 MB, 4 MiB/s mỗi máy: 3,9 s với 4 người, 5,1–5,2 s với 10 người, origin upload 1,00 lần. Không giới hạn, 1 người: khoảng 236 MB/s.

**Cần nhớ:**
- Hàm gọi lại (`OnBadPeer`, `OnWarning`) chạy trên goroutine của Node. Trong `src/group` phải chuyển qua `o.emit(...)`.
- `OnBadPeer` chỉ là lời báo của **một** máy. Origin chỉ `Ban` khi có từ 2 máy báo (mục 4.8).
- Chưa có endgame: cuối lần tải có thể phải chờ một máy chậm trả nốt chunk (tối đa 60 s rồi bỏ máy đó). Làm ở việc 5.5.

---

### Phase 4: ghép vào `croc group --mode swarm` ✅

**Cách dùng:**
```powershell
.\croc-nvl.exe group send --mode swarm --expect 3 .\phim.mp4        # hoặc một thư mục
.\croc-nvl.exe group join --out .\nhan                              # máy nhận, như các chế độ khác
```

| File mới | Nội dung |
|---|---|
| `src/group/swarm_origin.go` | Gửi manifest, danh sách máy và khoá cặp; theo dõi tiến độ; cấm máy gian lận; chọn cặp đi qua relay |
| `src/group/swarm_member.go` | Nhận manifest, mở lại phần tải dở, chạy `Node`, lưu file |
| `src/group/swarm_leave.go` | Ai được thoát và lúc nào (mục 4.9) |
| `src/group/swarm_common.go` | Liệt kê thư mục, hẹn gặp qua relay, ghép manifest |
| `src/group/swarm_test.go` | Test cả nhóm chạy thật trong một tiến trình (`swarmLab`) |

- [x] 4.1 Tin nhắn: `group-hello` thêm `swarmPort`; `group-swarm-manifest`, `-peers`, `-progress`, `-bad`, `-done`, `-failed`, `-handover`, `-handover-ok`. Không có `-start`: danh sách máy đầu tiên chính là lệnh bắt đầu.
- [x] 4.2 Origin. Manifest được tạo trong `NewOrigin`, trước khi in mã nhóm, giống cách tính SHA-256 của các chế độ khác.
- [x] 4.3 Member
- [x] 4.4 CLI, `firewall.ps1` (thêm cổng 9050–9059), `thu-1-may.ps1 -Mode swarm`
- [x] 4.5 Thư mục
- [x] 4.6 Test, gồm cả `TestGroupNoSecretsOnScreen` (thêm khoá gốc và khoá từng cặp)

**Cần nhớ:**
- File trùng tên trong thư mục nhận sẽ **bị ghi đè**, như các chế độ khác của `croc group`; swarm có in cảnh báo trước.
- Mọi trạng thái của origin chỉ được sửa trong vòng lặp sự kiện (`o.emit`).

---

### Phase 5: xử lý lỗi ✅

- [x] 5.1 Gian lận: `TestSwarmCheaterIsBanned`. Máy bị cấm **không** nhận tiếp được dữ liệu.
- [x] 5.2 Rớt giữa chừng: `TestSwarmMemberCrashes`
- [x] 5.3 Vào muộn: `TestSwarmLateJoin`
- [x] 5.4 Không nối thẳng được: `TestSwarmTwoClusters`, `TestSwarmPortBlockedUsesRelay`. Làm theo cách của 7.2 (chunk qua relay) thay vì quay về `p2p`, vì đơn giản hơn và chỉ tốn khoảng một lần cỡ file cho mỗi cụm.
- [x] 5.5 Endgame: chunk nào chờ quá 3 s thì xin thêm từ máy khác (`TestEndgameAvoidsSlowPeer`)
- [x] 5.6 Member không dừng khi mất origin: `TestSwarmOriginCrashes`
- [x] 5.7 Origin thoát khi an toàn: `TestSwarmOriginLeavesWhenSafe`, `TestSafeHolders`
- [x] 5.8 Người nhận thoát sớm: `TestSwarmHoldersAskToLeave`, `TestLeaveAlwaysKeepsTwo`, `TestSwarmHolderCrashesAfterHandover`
- [x] 5.9 Tải tiếp: `TestSwarmResumesFromAnotherSender`

**Lỗi tự tìm ra khi viết test (đã sửa):** cụm mạng thứ hai làm cụm thứ nhất bị bỏ đói; máy chỉ nối được với origin và vào muộn thì chờ mãi vì không gửi `NEED`; member treo khi nhấn Ctrl+C.

Các test này qua 3 lần liên tiếp với `-race`.

---

### Phase 6: log, report và đo đạc

- [x] 6.1 Log: `swarm_member_done`, `swarm_bad_chunk`, `swarm_handover`; `group_finished` có thêm `originBytes`, `memberBytes`.
- [x] 6.2 `croc group report` hiện cả bốn chế độ trên cùng bảng.
- [x] 6.3 Đo một máy: [ket-qua-do-swarm.csv](minh-chung/ket-qua-do-swarm.csv), [kich-ban-swarm.txt](minh-chung/kich-ban-swarm.txt), [khong-gioi-han.csv](minh-chung/khong-gioi-han.csv).
- [ ] **6.4 Thử trên Windows và nhiều laptop** (bên dưới)
- [x] 6.5 Cập nhật [02-so-sanh.md](02-so-sanh.md) bằng số đo một máy. Có số nhiều laptop thì thêm một bảng riêng, **không** thay bảng cũ, vì điều kiện khác nhau.

#### 6.4 Việc tiếp theo: thử trên Windows và nhiều laptop

**Bước 1, một máy Windows: ✅ xong (2026-12-23).** Windows 11, i7-12700H, Go 1.27.4. Số đo ở [02-so-sanh.md, mục 5](02-so-sanh.md#5-kết-quả-đầy-đủ).

- `go test ./src/swarm ./src/group`: qua hết, chạy lặp 3 lần.
- `go test ./...`: không có lỗi do nhánh này. Có 20 dòng lỗi **không** nằm trong `docs/test-baseline-windows.txt`, nhưng chạy trên croc gốc `v11.7.5` cũng hỏng y như vậy, vì danh sách đó tạo từ bản croc cũ hơn: `TestFindOpenPorts` (máy này có phần mềm ASUS chiếm cổng 9012–9013), `TestStartupMessage` và `TestLoadCodeWordsValidatesGenerationList` (file CRLF), `TestReceiveBrowserLinkInputs`, `TestReceiveLinkProxy`. Nên tạo lại danh sách.
- Test đã sửa, không nới điều kiện nào:

| Test | Vì sao sai |
|---|---|
| `TestSwarmSendsFolder`, `TestFinishRefusesSymlinkedFolder` | Bị bỏ qua trọn vẹn vì tạo symlink trên Windows cần quyền Administrator. Giờ dùng junction, không cần quyền |
| `TestGroupNoSecretsOnScreen` | Đòi cả máy gian lận nhận đủ file, trong khi nó có thể bị cấm trước đó. Phần kiểm tra lộ bí mật giữ nguyên |
| `TestSwarmHoldersAskToLeave` | Chờ `origin.Run` trả về rồi mới nhấn Enter. Giờ nhấn khi máy nhận đã biết người gửi thoát |

- **Chưa rõ:** 1 lần trong hơn 200 lần chạy kịch bản này, có vẻ `origin.Run` trả về chậm hơn 1,7 s sau khi đã ngắt mọi máy (suy ra từ log); một lần khác đo được 135 ms trong `originSwarm.close`. Không ảnh hưởng dữ liệu, người gửi chỉ thoát muộn hơn. Gặp lại thì chụp stack lúc đó.

**Bước 2, chuẩn bị mỗi laptop (khoảng 10 phút, một lần):**

Máy L là người gửi và chạy relay. N là số máy nhận (2–4).

1. Trên L, build rồi đóng gói. Bản cũ **không** vào chung nhóm được.
   ```powershell
   git switch feat/swarm
   go build -o croc-nvl.exe .
   New-Item -ItemType Directory -Force goi-nhom | Out-Null
   Copy-Item .\croc-nvl.exe, .\scripts\group\firewall.ps1 goi-nhom\
   Compress-Archive -Path goi-nhom\* -DestinationPath croc-nvl-nhom.zip -Force
   (Get-FileHash .\croc-nvl.exe).Hash
   ```
2. Trên mỗi máy nhận: giải nén vào một thư mục cố định, chạy `Get-ChildItem | Unblock-File`, rồi so `(Get-FileHash .\croc-nvl.exe).Hash` với L.
3. Trên **mọi** máy: tắt VPN, đặt mạng là **Private**, cắm sạc. Mở PowerShell bằng *Run as administrator*, vào thư mục đó rồi chạy (trên L thì script nằm ở `.\scripts\group\`):
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\firewall.ps1 -ExePath .\croc-nvl.exe
   ```
   Phải thấy **5** rule, trong đó có `swarm TCP 9050-9059`.
4. Trên L, mở một cửa sổ riêng và để chạy suốt buổi: `.\croc-nvl.exe relay --source-join-limit 600 --room-join-limit 60`
5. Trên L, ở cửa sổ gửi (`ipconfig` để biết IP):
   ```powershell
   $env:CROC_RELAY = "<IP của L>:9009"
   .\scripts\group\make-testfile.ps1 -SizeMB 50  -Path .\thu-50MB.bin
   .\scripts\group\make-testfile.ps1 -SizeMB 200 -Path .\thu-200MB.bin
   ```

**Bước 3, đo.** Mỗi lần: L chạy lệnh gửi; máy nhận dán khối PowerShell mà L in ra, thêm `--out .\nhan --name b1` (`b2`, `b3`…). Chạy **xen kẽ** `p2p` → `swarm` → `p2p` → `swarm`…, mỗi chế độ 3 lần, để mạng chậm đi thì hai bên cùng chịu.

| Lần | Mạng | Lệnh trên L (đổi `swarm` thành `p2p` cho lần so sánh) | Để trả lời |
|---|---|---|---|
| a | Wifi chung | `.\croc-nvl.exe group send --expect N --mode swarm --throttleUpload 2M --log-dir logs\lap-a .\thu-50MB.bin` | Upload là nút thắt thì swarm có nhanh hơn không? |
| b | Wifi chung | `… --mode swarm --log-dir logs\lap-b .\thu-200MB.bin` | Wifi dùng chung có làm mất lợi thế không? |
| c | Dây qua switch, nếu có | `… --mode swarm --log-dir logs\lap-c .\thu-200MB.bin` | Trường hợp lý thuyết có lợi nhất |
| d | Wifi chung | `--expect` bằng N − 1, `--mode swarm --throttleUpload 2M --leave-when-safe --log-dir logs\lap-d .\thu-50MB.bin`; máy cuối vào sau 15 s | Origin thoát rồi máy muộn vẫn xong (chỉ swarm, 1 lần) |
| e | Hai mạng khác nhau, nếu có | Mọi máy `Remove-Item Env:CROC_RELAY` để dùng relay công khai; `--mode swarm --throttleUpload 1M --log-dir logs\lap-e .\thu-50MB.bin` | Đi qua relay |

Ước tính cho lần a với N = 4: `swarm` khoảng 25 s, `p2p` khoảng 75 s. Đây là **ước tính** từ công thức, không phải số đo.

Kiểm tra ngay ở lần đầu:
- Dòng `Cụm LAN (theo probe)` phải có **mọi máy trong cụm A**. Máy nào ở cụm B thì xem lại firewall và mạng Private của máy đó. Mọi máy đều ở cụm riêng thì wifi chặn các máy nối với nhau: chuyển sang hotspot điện thoại.
- Bảng cuối: mọi dòng `done`. Với swarm, `Origin upload` khoảng 1,0 lần.
- Trên một máy nhận, so `(Get-FileHash .\nhan\thu-50MB.bin).Hash` với L.

Một lần hỏng thì chạy lại lần đó; `report` không tính lần hỏng vào trung bình.

**Bước 4, ghi kết quả:**
```powershell
foreach ($p in "a","b","c","d","e") { if (Test-Path "logs\lap-$p") { "## Lần $p"; .\croc-nvl.exe group report --md --detail "logs\lap-$p" } } | Out-File -Encoding utf8 ket-qua-laptop.md
```
Đưa `ket-qua-laptop.md` cho phiên AI sau, kèm: số máy, wifi 2,4 hay 5 GHz (hoặc loại switch), máy nào cách xa router. Việc của phiên đó: thêm bảng riêng "nhiều laptop" vào [02-so-sanh.md](02-so-sanh.md) mục 5 (không thay bảng cũ), lưu số liệu thô vào `docsQ/minh-chung/` sau khi bỏ địa chỉ IP, sửa mục 0 và mục 6 theo kết quả thật. Swarm không nhanh hơn ở trường hợp nào thì ghi rõ trường hợp đó. Xong thì đánh dấu việc 6.4 và hỏi trước khi bắt đầu Phase 7.

---

### Phase 7: tuỳ chọn

Chỉ làm khi việc 6.4 đã xong, vì kết quả đo mới cho biết mục nào đáng làm. Mỗi mục độc lập với nhau.

- [x] 7.1 Tải tiếp sau khi tắt máy: đã chuyển thành việc 1.5 và 5.9.
- [x] 7.2 Chunk qua relay: đã làm trong việc 5.4.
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
| Có lỗi chỉ xảy ra trên Windows | Thấp: đã chạy trên một máy, mới tìm và sửa L3, L4 | Bước 2–4 của việc 6.4 |
| Swarm không nhanh hơn trên wifi chung | **Cao** nếu không giới hạn tốc độ | Đây là giới hạn vật lý, giải thích ở [02-so-sanh.md, mục 6](02-so-sanh.md#6-khi-nào-swarm-không-giúp-ích). Đo có giới hạn upload và ghi rõ điều kiện |
| Goroutine bị treo hoặc rò rỉ | Trung bình | `-race`; test đếm goroutine sau khi đóng; mọi lần chờ đều nghe `ctx` |
| Firewall Windows chặn cổng mới | Trung bình | Đã cập nhật `firewall.ps1`; không nối được thì tự đi qua relay sau 8 s |
| Xung đột với người làm nhánh khác | Trung bình | Code mới ở file riêng; gộp gốc chung hằng tuần |
| Nhóm khó giải thích code khi thầy hỏi | Trung bình | Mỗi phase tách được để một người phụ trách và trình bày |
| Cả hai máy trực cùng tắt đột ngột | Thấp | Tải tiếp phần còn thiếu (mục 4.11) |

---

## 8. Việc cần bạn và nhóm chốt

| # | Câu hỏi | Đề xuất | Cần trước |
|---|---|---|---|
| 1 | Brief của nhóm đang để "chia mảnh kiểu BitTorrent" **ngoài phạm vi** (mục 2, D6). Nhóm có đồng ý mở lại không? | Đồng ý. Đã làm thành chế độ riêng, `p2p` vẫn là mặc định và không đổi | Trước khi gộp vào nhánh chung |
| 2 | Hạn nộp hoặc demo tiếp theo là ngày nào? | Quyết định có làm Phase 7 không | Phase 7 |
| 3 | ~~Ai sửa L1 và L2?~~ | **Đã sửa** (`c8302f7a`) | – |
| 6 | Khi nào push `feat/swarm` và gộp với nhánh của thành viên kia? | Bước 1 đã xong, **có thể quyết định ngay** | – |
| 4 | Có mấy laptop để đo, dùng wifi hay dây? | Ít nhất 4 máy; có switch dây càng tốt | 6.4 |
| 5 | ~~Cần mấy người nhận đủ thì origin được thoát?~~ | **Đã chốt: 2** (2026-12-23) | – |
