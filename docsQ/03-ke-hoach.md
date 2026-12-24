# 03. Kế hoạch cải tiến: `croc group --mode swarm`

> **Phiên làm việc mới bắt đầu từ đây.** Đọc mục 1 và 2 là đủ để biết đang ở đâu và làm gì tiếp.
> Bối cảnh: [01-tim-hieu-croc.md](01-tim-hieu-croc.md) (croc gốc), [02-so-sanh.md](02-so-sanh.md) (vì sao làm swarm), [BRIEF_CHO_AI.md](../docs/BRIEF_CHO_AI.md) (thiết kế `croc group` của nhóm).

---

## 1. Trạng thái hiện tại

| Mục | Giá trị |
|---|---|
| Cập nhật lần cuối | 2026-12-24 |
| Nhánh làm việc | `feat/swarm` (đã push tới `651278c3` ngày 2026-12-24) |
| **Ngày demo** | **Chủ nhật 10/01/2027.** Ngừng thêm tính năng từ tối 03/01 |
| Commit nền | `88fe70a4` (croc 11.7.5 + `nvl-group`) |
| Đã xong | Phase 0–5, 8, 9, 11, 12 (trừ 12.4); phần của Claude trong Phase 10; Phase 6 trừ bước 2–4 của việc 6.4 |
| Lỗi đã sửa | L1, L2 (`c8302f7a`), L3 (`497c53fb`), L4 (`8fb84d71`), L5 (`e4cfa031`) |
| **Tiếp theo** | **Nhóm đo laptop lần 1 ngày 26–27/12** ([6.4](#64-việc-tiếp-theo-thử-trên-windows-và-nhiều-laptop), 10.4, 10.5). **Build lại exe từ commit mới nhất trước khi đo**: bản cũ còn lỗi L5, máy nào rớt mạng giữa buổi là không vào lại được. Ngày 28/12 chốt 10.6. Claude làm tiếp được ngay: 13.3, 13.4. Lịch cả đợt ở [đầu phần 5B](#5b-kế-hoạch-tới-ngày-demo-phase-813) |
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
| 7 | Tuỳ chọn cũ: nối thẳng qua Internet, relay phát lại | 6 | ⏸️ không làm, lý do ở Phase 7 | |
| 8 | Máy mạng yếu không kéo chậm cả nhóm | 6 | ✅ | `d42f1396`, `5b526c40` |
| 9 | Các mạng khác nhau chia chunk cho nhau | 8 | ✅ | `94da13cd`, `5599651d` |
| 10 | Kiểm chứng: `-race`, mạng ảo Docker, laptop (gồm việc 6.4) | 8, 9 | 🔄 xong 10.1–10.3 và công cụ cho 10.5; còn đo laptop | xem `git log` |
| 11 | Trang theo dõi trực tiếp | 9 | ✅ | xem `git log` |
| 12 | Mở lại nhóm khi người gửi hỏng hoặc đã thoát | 9 | ✅ trừ 12.4 (tuỳ chọn) | `e4cfa031`, `f8851ad8` |
| 13 | Tài liệu, tập demo, vấn đáp | 10, 11 | 🔄 xong 13.1, 13.2 | xem `git log` |

**Báo thành viên kia:** `src/group` đã bị sửa (L1, L2, L5, và các điểm nối của swarm). `protocolVersion` tăng từ 1 lên 2, nên bản build cũ và mới **không vào chung một nhóm được**.

### Lỗi có sẵn cần sửa

Đã sửa hết. L1, L2 phát hiện ngày 2026-12-23 khi đo `croc group` trên Linux ([log-trich.txt](minh-chung/log-trich.txt)); L3, L4 phát hiện cùng ngày, khi chạy lần đầu trên Windows; L5 phát hiện ngày 2026-12-24, khi đọc code để làm Phase 12.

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
- [x] **L5. Một máy rời nhóm thì không ai vào thêm được nữa**, kể cả chính máy đó khi chạy lại. Gặp ở cả bốn chế độ.
  - *Nguyên nhân:* máy đi rồi thì room của nó trên relay trống. Máy tới sau dò từ room 1 và dừng ở room trống đầu tiên, còn origin chỉ chờ ở các room phía sau.
  - *Cách sửa:* origin chờ lại ở đúng room vừa trống (`freeRoom`, `src/group/origin.go`).
  - *Test:* `TestJoinAfterSomeoneLeft` (code cũ: chờ 30 s vẫn không vào được).

### Nhật ký

Mỗi phiên thêm **một dòng ở trên cùng**.

| Ngày | Ai | Đã làm | Dừng ở đâu, lưu ý |
|---|---|---|---|
| 2026-12-24 | Claude | **Xong 13.1, 13.2**: viết [04-demo.md](04-demo.md), diễn tập các cảnh trên một laptop bằng chương trình thật. Đã push `feat/swarm` | Chưa thử trên nhiều laptop, chưa thử phương án (a). Đề xuất lấy (b) làm chính. Tiếp theo: 13.3, 13.4 |
| 2026-12-24 | Claude | **Xong Phase 12 trừ 12.4**: mở lại nhóm bằng cùng mã (`--reuse-code`), thành viên tự nối lại, mã kiểm tra dữ liệu. Tìm ra và sửa L5. Đổi 13.1, 13.2 sang viết ở `docsQ/04-demo.md` | Chưa push. `croc-nvl.exe` trong repo vẫn là bản `ca27f843`: build lại trước khi đóng gói. 12.4 chờ bạn quyết định |
| 2026-12-24 | Claude | **Xong Phase 11**: trang theo dõi `--ui`, phát lại `report --replay`, thanh tiến độ ở máy nhận. Nhờ log mới mà tìm ra vì sao có lần chậm hơn 30 s: tải xong rồi, nhưng **lưu file phải chờ ổ đĩa** (11.7). Đã push các commit của Phase 10 | Chưa push Phase 11. Buổi đo laptop dùng exe build sau commit này; `--ui` không bắt buộc, log nào cũng phát lại được |
| 2026-12-24 | Claude | **Xong 10.1–10.3**: `-race` sạch (sửa một chỗ tranh `os.Stderr` ở `par`, `p2p`); tìm ra vì sao người gửi thoát chậm; mạng ảo có NAT trong Docker. Thêm lệnh đo multicast | Mạng ảo xác nhận Phase 9, nhưng cho thấy Phase 8 **chỉ có lợi rõ khi máy yếu tự đặt `--throttleUpload`** |
| 2026-12-23 | Claude | **Xong Phase 9**: đại diện các mạng gặp nhau qua relay, mỗi chunk chỉ ra Internet một lần. 4 mạng: 19 s → 4,1 s. Sửa `thu-1-may.ps1` cho đường dẫn có dấu cách | Chưa push. Tiếp theo là Phase 10. Phải build lại exe trước buổi đo laptop |
| 2026-12-23 | Claude | **Xong Phase 8**: xin chunk theo tốc độ từng máy, origin ưu tiên máy biết chia, `join --throttleUpload` | Làm tiếp Phase 9 |
| 2026-12-23 | Claude | **Đọc lại toàn bộ swarm, tìm ra hai hạn chế nặng và đo được**: máy upload yếu kéo chậm cả nhóm (H1), các mạng khác nhau không chia chunk cho nhau (H2). Viết kế hoạch Phase 8–13 | Chưa sửa code. Bản mẫu cho Phase 8 đã thử ngoài repo, còn làm hỏng 2 test |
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
1. Chỉ xét chunk mình chưa có và chưa xin. Mỗi máy chỉ được xin số chunk nó gửi được trong khoảng 1 s, đo từ các chunk trước (Phase 8).
2. Chọn chunk **hiếm nhất** trong số các máy nối thẳng. Bằng nhau thì chọn ngẫu nhiên, để mọi người không cùng xin một chunk.
3. Lấy từ máy có thời gian chờ ngắn nhất; ưu tiên thành viên hơn origin.
   Chunk lấy được trong LAN luôn đi trước chunk phải lấy qua relay, và không lấy qua relay chunk mà trong LAN đã có máy giữ (Phase 9).
4. Còn rất ít chunk thì xin cùng lúc từ hai máy (*endgame*, Phase 5).

### 4.7 Super-seeding

Nếu origin nói thật là "tôi có đủ mọi chunk", ai cũng xin origin và origin phải upload nhiều lần. Vì vậy:
- Origin chỉ **hé lộ** (gửi `HAVE`) cho mỗi người tối đa 4 chunk mà chưa ai có.
- Người đó tải xong và báo `HAVE` thì origin hé lộ chunk tiếp theo, trừ khi nó đang ôm nhiều chunk chưa chia cho ai (Phase 8).
- Chunk đã hé lộ mà người giữ nó rớt mạng, và không còn ai có, thì hé lộ lại cho người khác.
- "Chưa ai có" được tính **riêng cho từng nhóm cụm**: cụm của origin là một nhóm; các cụm khác đã nối nhau qua relay gộp thành một nhóm (Phase 9). Nếu không, khi cụm B đã đủ thì origin tưởng chunk nào cũng có người giữ và bỏ đói cụm A (test hai cụm: 14,5 s → khoảng 2 s sau khi sửa).
- Máy nào kẹt (2 s không có gì để xin) thì gửi `NEED`, và được hé lộ cả chunk đã có người khác giữ.

### 4.8 Khi có lỗi

| Tình huống | Xử lý |
|---|---|
| Chunk sai SHA-256 | Người nhận bỏ chunk, tự ngắt máy đó, báo origin. Origin cấm cả nhóm khi có **từ 2 người** báo (tránh một người vu oan) |
| Máy rớt | Kênh điều khiển phát hiện sau tối đa 15 s; kết nối chunk đứt thì biết ngay, chuyển sang máy khác |
| Người gửi mất điện hoặc rút mạng | Người gửi báo "còn sống" mỗi 5 s; 20 s không nghe gì thì thành viên coi như đã mất, tự trao đổi tiếp và tìm người mở lại nhóm (Phase 12) |
| Một thành viên bị đứt rồi có mạng lại | Tự vào lại nhóm với ID mới và tải tiếp (Phase 12) |
| Vào muộn | Origin gửi manifest và danh sách máy; báo cho các máy cũ |
| Không nối thẳng được với origin | Mỗi cụm mạng khác có hai máy đại diện gặp origin trong một room riêng trên relay, chạy cùng giao thức ở 4.5; đại diện chính của các cụm cũng gặp nhau (Phase 9); các máy còn lại lấy chunk từ đại diện |
| Hai cụm không gặp được nhau qua relay | Sau 8 s origin tách chúng ra và gửi riêng cho từng cụm |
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

**Khi mọi thứ vẫn hỏng** (cả hai máy trực cùng tắt): máy chưa xong đợi tối đa 5 phút để có người mở lại nhóm (Phase 12), rồi mới dừng, **giữ lại phần đã tải** và hướng dẫn tải tiếp (mục 4.11).

**Các điểm khác:**
- Khoá từng cặp và manifest đã nằm ở các member từ đầu, nên người gửi thoát rồi họ vẫn trao đổi như cũ. Member mất kênh điều khiển thì không dừng như hiện nay.
- **Không nhận thêm người mới** sau khi người gửi thoát, cho tới khi có người mở lại nhóm (Phase 12). Người vào muộn so *mã kiểm tra dữ liệu* với một máy khác để biết file không bị tráo.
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
- Muốn giữ mã nhóm cũ thì thêm `--reuse-code` (Phase 12): máy nào còn đang chạy sẽ tự nối lại, không phải gõ gì.
- Người nhận đã thoát thì chạy lại `croc group join` với mã nhóm (mới hoặc cũ), vào cùng thư mục nhận. Thấy mã manifest trùng thì băm lại các chunk đã có và chỉ xin phần thiếu.
- Không cần thêm tin nhắn nào vào giao thức.
- Phần tải dở quá 7 ngày thì xoá ở lần chạy sau.

---

## 5. Các phase

> Phase 0–7 là phần đã làm. Phần sắp làm nằm ở [5B](#5b-kế-hoạch-tới-ngày-demo-phase-813).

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

- **Người gửi có lần thoát chậm khoảng 1,7 s:** đã tìm ra, là chờ ghi file log xuống ổ đĩa đang khựng. Xem việc 10.2.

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
| f | Wifi chung | Như lần a. **Một máy nhận** thêm `--throttleUpload 256k` vào lệnh `join` của nó | Một máy mạng yếu có kéo chậm cả nhóm không? |
| g | Wifi chung | Như lần a, `--log-dir logs\lap-g`. Được khoảng một phần ba thì đóng cửa sổ gửi, rồi trên một máy khác có file `thu-50MB.bin` chạy lại với `--reuse-code` ([cách dùng](#phase-12-mở-lại-nhóm-khi-người-gửi-hỏng-hoặc-đã-thoát-)) | Mở lại nhóm trên nhiều máy thật (chỉ swarm, 1 lần, làm sau cùng) |

**Đo multicast (việc 10.5, khoảng 5 phút, wifi chung).** Mọi máy nhận chạy lệnh đầu trước, rồi L chạy lệnh sau:
```powershell
.\croc-nvl.exe group multicast listen     # máy nhận; tự dừng 15 s sau khi hết gói
.\croc-nvl.exe group multicast send       # L: phát 1, 4, 10, 20 MiB/s, mỗi mức 5 s
```
Chụp màn hình L và mọi máy nhận. Máy nào chọn nhầm card mạng thì thêm `--ip <IP wifi của máy đó>` ngay sau chữ `multicast`.

**Máy dùng 4G hoặc wifi yếu:** nên thêm `--throttleUpload` khoảng 80 % tốc độ upload thật vào lệnh `join`, nếu không chính máy đó sẽ tải xuống rất chậm ([M18](02-so-sanh.md#mạng-ảo-có-router-nat-đo-ngày-2026-12-24-m18)).

**Trang theo dõi:** muốn xem trực tiếp thì thêm `--ui` vào lệnh gửi swarm. Không thêm cũng được: log nào cũng xem lại được bằng `.\croc-nvl.exe group report --replay logs\lap-a`. Giữ lại thư mục `logs` của buổi đo, vì đó là bản dự phòng cho hôm demo.

Ước tính cho lần a với N = 4: `swarm` khoảng 25 s, `p2p` khoảng 75 s. Đây là **ước tính** từ công thức, không phải số đo.

Kiểm tra ngay ở lần đầu:
- Dòng `Cụm LAN (theo probe)` phải có **mọi máy trong cụm A**. Máy nào ở cụm B thì xem lại firewall và mạng Private của máy đó. Mọi máy đều ở cụm riêng thì wifi chặn các máy nối với nhau: chuyển sang hotspot điện thoại.
- Bảng cuối: mọi dòng `done`. Với swarm, `Origin upload` khoảng 1,0 lần.
- Trên một máy nhận, so `(Get-FileHash .\nhan\thu-50MB.bin).Hash` với L.

Một lần hỏng thì chạy lại lần đó; `report` không tính lần hỏng vào trung bình.

**Bước 4, ghi kết quả:**
```powershell
foreach ($p in "a","b","c","d","e","f","g") { if (Test-Path "logs\lap-$p") { "## Lần $p"; .\croc-nvl.exe group report --md --detail "logs\lap-$p" } } | Out-File -Encoding utf8 ket-qua-laptop.md
```
Đưa `ket-qua-laptop.md` cho phiên AI sau, kèm: số máy, wifi 2,4 hay 5 GHz (hoặc loại switch), máy nào cách xa router. Việc của phiên đó: thêm bảng riêng "nhiều laptop" vào [02-so-sanh.md](02-so-sanh.md) mục 5 (không thay bảng cũ), lưu số liệu thô vào `docsQ/minh-chung/` sau khi bỏ địa chỉ IP, sửa mục 0 và mục 6 theo kết quả thật. Swarm không nhanh hơn ở trường hợp nào thì ghi rõ trường hợp đó. Xong thì đánh dấu việc 6.4 và hỏi trước khi bắt đầu Phase 7.

---

### Phase 7: tuỳ chọn

**Quyết định 2026-12-23: không làm 7.3 và 7.4 trước ngày demo.** Mục 7.5 được thay bằng Phase 12.

- [x] 7.1 Tải tiếp sau khi tắt máy: đã chuyển thành việc 1.5 và 5.9.
- [x] 7.2 Chunk qua relay: đã làm trong việc 5.4.
- [ ] 7.3 **Chunk qua Internet:** đường Tailcat sẵn có của croc. *Không làm:* phụ thuộc máy chủ của Tailscale, khó kiểm soát lúc demo. Phase 9 giải quyết phần chính (người gửi chỉ upload một lần) bằng relay sẵn có.
- [ ] 7.4 **Relay phát lại 1→N**, cho trường hợp người nhận upload yếu. *Không làm:* phải sửa relay, mà relay công cộng thì không sửa được. Phase 8 làm trường hợp này đỡ nặng.
- [x] 7.5 Nhận người mới sau khi origin đã thoát: chuyển thành Phase 12, cách làm đơn giản hơn (không cần ký manifest).

---

## 5B. Kế hoạch tới ngày demo (Phase 8–13)

### Hạn chế nào, giải quyết ở đâu

Số đo H1, H2 ở [02-so-sanh.md, mục 5](02-so-sanh.md#hai-hạn-chế-nặng-đo-ngày-2026-12-23-m15).

| # | Hạn chế | Mức | Giải quyết | Kết quả mong đợi |
|---|---|---|---|---|
| H1 | Vài máy upload yếu kéo chậm cả nhóm: 5 s → 42–54 s | **Nặng** | Phase 8 | Khoảng 2 lần thời gian lý tưởng; **chỉ đạt khi máy yếu tự đặt `--throttleUpload`** (10.3) |
| H2 | Các máy ở mạng khác nhau không chia chunk cho nhau; người gửi upload lại cho **từng mạng** | **Nặng**: kịch bản demo (a) dùng 4 mạng | Phase 9 | Người gửi upload khoảng 1 lần |
| H3 | Chưa có số đo trên nhiều máy thật | **Nặng** | Phase 10 | Bảng số đo từ 3–5 laptop |
| H4 | Wifi chung, không giới hạn tốc độ: có thể không nhanh hơn `par` | Vừa, giới hạn vật lý | Đo ở 10.5, rồi quyết định 10.6 | Có số thật; làm UDP multicast nếu đáng |
| H5 | Không nhìn thấy swarm đang chạy thế nào | Vừa | Phase 11 ✅ | Trang web trực tiếp |
| H6 | Người gửi tắt đột ngột hoặc đã thoát thì nhóm không nhận thêm ai, thiếu chunk thì dừng | Vừa | Phase 12 ✅ | Mở lại nhóm với **cùng mã**, ai đủ dữ liệu cũng làm được |
| H7 | Chưa chạy lại `-race` sau Phase 4–6 | Vừa | 10.1 ✅ | Không có cảnh báo nào từ code của nhóm |
| H8 | Tài liệu demo và build chưa có swarm | Nhẹ | Phase 13 | |
| H9 | Origin có lần thoát chậm | Nhẹ | 10.2 ✅ | Do ổ đĩa, không phải lỗi logic |
| H11 | Ổ đĩa bận thì lưu file sau khi tải xong có thể mất hơn 30 s | Vừa trên một máy, nhẹ trên nhiều laptop | 11.7 | Chờ quyết định |
| H10 | Hai người cùng bịa có thể làm một người bị cấm oan | Nhẹ | **Chấp nhận**, ghi vào phần vấn đáp | Người có mã nhóm là người được mời; dữ liệu của người khác vẫn đúng |

### Lịch

Phần viết code không phải chỗ chậm. Chỗ chậm là hẹn đủ người để đo, và để cả nhóm hiểu code trước khi vấn đáp.

| Ngày | Claude làm | Nhóm làm |
|---|---|---|
| T4–T5, 23–24/12 | Phase 8 | Hẹn lịch đo cuối tuần; mượn switch và dây mạng nếu được |
| T6, 25/12 | Phase 9; bản build để đo | Cài sẵn exe và firewall trên từng máy (6.4, bước 2) |
| **T7–CN, 26–27/12** | 10.1–10.3 | **Đo laptop lần 1** (10.4, 10.5) |
| T2, 28/12 | Điền số; đề xuất làm multicast hay không (10.6) | Chốt 10.6 |
| T3–T4, 29–30/12 | ~~Phase 11~~ (xong 24/12) | Đọc code phần mình được chia (13.4) |
| T5–T6, 31/12–01/01 | ~~Phase 12~~ (xong 24/12); 10.6, 12.4 nếu đã chốt làm | |
| **T7–CN, 02–03/01** | Sửa lỗi tìm được | **Đo lần 2 bằng bản cuối, tập demo lần 1**. Tối 03/01: ngừng thêm tính năng |
| 04–08/01 | Phase 13; chỉ sửa lỗi | Học phần vấn đáp, hỏi thử nhau |
| T7, 09/01 | | Tổng duyệt đúng phòng hoặc đúng loại mạng sẽ dùng; quay video dự phòng |
| **CN, 10/01** | | **Demo** |

**Trễ thì bỏ theo thứ tự:** 10.6 multicast → 12.4 tự động kế nhiệm → 11.6 phát lại → cả Phase 12. **Không bỏ** Phase 8, 9, 10.4 và 13.

**Quy tắc chung của đợt này:** mỗi việc một commit, có test. Phase 8 và 9 phải qua hết trước buổi đo lần 1, vì đổi cách chọn chunk thì số đo cũ không dùng được nữa. `protocolVersion` giữ nguyên 2 ở Phase 9; có cần tăng không thì xét ở Phase 11.

---

### Phase 8: máy mạng yếu không kéo chậm cả nhóm ✅

**Nguyên nhân** (đã đọc code và đo):
1. `betterPeer` (`src/swarm/picker.go`) chọn máy theo số yêu cầu đang chờ, không theo tốc độ. Máy nhận xin tối đa 8 chunk cùng lúc, mỗi nguồn tối đa 4, nên hai máy yếu giữ được hết 8 chỗ.
2. `Reveal` (`src/swarm/seeder.go`) giao chunk mới ngay khi máy đó **tải xong** chunk cũ. Máy tải nhanh nhưng upload yếu ôm nhiều chunk hiếm mà không chia kịp.
3. `endgame` chỉ chạy khi còn chỗ xin trống. Tám chỗ bị giữ hết thì nó không cứu được.

- [x] 8.1 **Test trước, sửa sau.** Cho mô phỏng ở `sim_test.go` có tốc độ upload riêng từng máy, thêm các ca: 2/6 máy yếu, 3/6 máy yếu, một máy nhận yêu cầu mà không gửi gì. Đếm theo nhịp chứ không theo giây, để test không chập chờn. Test phải hỏng với code hiện tại.
- [x] 8.2 **Xin vừa sức từng máy** (`picker.go`): đo giây/chunk của từng nguồn (trung bình trượt), xin mỗi nguồn số chunk nó gửi được trong khoảng 1 s (từ 1 đến 4), chọn nguồn có thời gian chờ ngắn nhất.
- [x] 8.3 **Chỉ giao tiếp khi đã chia sẻ** (`seeder.go`): chunk vẫn chiếm chỗ của một máy cho tới khi có **máy khác** trong cụm cũng có nó. BitTorrent làm super-seeding theo cách này. Máy ở một mình trong cụm, hoặc đang gửi `NEED`, thì không áp dụng.
- [x] 8.4 **Không chờ máy im lặng:** chunk chờ quá lâu so với tốc độ của nguồn thì xin nguồn khác, kể cả khi chưa tới cuối. Máy bị ngắt vì im lặng thì khi nối lại chỉ được xin 1 chunk.
- [x] 8.5 **`croc group join --throttleUpload 256k`**: mỗi thành viên tự giới hạn upload của máy mình. Người dùng 4G cần nó, và nhờ nó mới đo được "một máy yếu" trên laptop thật. Lấy giá trị nhỏ hơn giữa giới hạn này và giới hạn của origin.
- [x] 8.6 Đưa hai bài đo tạm vào `perf_test.go` (`TestPerfUneven`), đo lại 3 lần mỗi ca, thêm vào `02-so-sanh.md`.

**Khác kế hoạch ban đầu:**
- **8.3 không đo thời gian chia sẻ.** Bản đầu tiên giao chunk theo tốc độ chia đo được, và rơi vào vòng luẩn quẩn: chia chậm → được giao ít → origin ngồi không → cả nhóm chậm (nhóm toàn máy nhanh có lần mất 15 s thay vì 5 s). Bản dùng thật chỉ **so sánh** các máy với nhau: máy nào ôm nhiều chunk chưa chia hơn máy khác từ 2 trở lên thì phải nhường (`mustWait` trong `seeder.go`).
- **Chỉ còn chờ máy chậm cũng tính là kẹt** (`OnlySlow`), nên máy đó gửi `NEED` cho origin. Trước đây các máy nhanh ngồi chờ khoảng 12 chunk cuối ở máy yếu trong khi origin rảnh.
- Một chunk được đổi nguồn tối đa hai lần, vì lần đổi đầu có thể gặp đúng một máy chậm khác.
- Giới hạn riêng (8.5) chỉ áp ở chế độ swarm. Ở `p2p`, origin tính hạn chờ mỗi lượt theo giới hạn chung nên sẽ huỷ lượt của máy tự giới hạn.
- Không test cũ nào phải sửa điều kiện. Luật mới có test riêng: `TestSimWeakUploadersDoNotSlowEveryone`, `TestSlowPeersDoNotHoldEverySlot`, `TestPickFollowsSpeed`, `TestSeederPrefersPeersThatShare`, `TestSwarmMemberLimitsItself`.

**Kết quả** (trung bình 3 lần): đều nhanh 5,3 s; 2/6 máy yếu 11,1 s (trước: 46,4 s); 3/6 máy yếu 12,2 s; origin upload cao nhất 1,59 lần ở hai ca này, và 1,9 lần khi cả 6 máy cùng yếu. Test của `src/swarm`, `src/group` qua, lặp 3 lần.

**Bổ sung 24/12:** các số trên đo khi máy yếu bị giới hạn trong chương trình. Trên mạng ảo, nơi đường truyền nghẽn thật, Phase 8 chỉ giảm từ 19,2 xuống 17,8 s; máy yếu tự đặt `--throttleUpload` thì còn 11,4 s. Lý do và số đo ở việc 10.3.

---

### Phase 9: các mạng khác nhau chia chunk cho nhau ✅

**Nguyên nhân:** `swarmRelayPairs` (lúc đó ở `src/group/swarm_origin.go`) chỉ ghép **origin** với đại diện của từng cụm. Đại diện hai cụm khác nhau không gặp nhau, và origin hé lộ mỗi chunk một lần **cho mỗi cụm**. Bốn mạng thì người gửi upload bốn lần, giống `par`. Khi mỗi người ở một mạng, người gửi cũng không thoát sớm được, vì máy chưa xong không nối tới hai thành viên đủ dữ liệu nào.

**Thiết kế:** mỗi cụm có một đại diện chính và một dự phòng (cụm của origin thì origin là đại diện chính). Đại diện các cụm gặp nhau từng cặp qua room trên relay, dùng lại `relayMeeting`. Chunk mới từ một cụm đi sang cụm khác qua đại diện, rồi lan trong LAN. Tổng dữ liệu qua relay **không tăng**: mỗi cụm vẫn nhận một bản, chỉ khác người upload.

- [x] 9.1 Tách phần chọn cặp thành hàm thuần `relayPlan(clusters)`, có test bảng: 1, 2, 4, 10 cụm; cụm một máy; đại diện rớt.
- [x] 9.2 Giới hạn số room: tới 5 cụm thì mọi đại diện chính gặp nhau; nhiều hơn thì mỗi cụm chỉ nối vài cụm khác (vòng tròn thêm đường tắt), sao cho mỗi máy có tối đa 6 kết nối qua relay. Lý do: relay công cộng cho 30 lượt vào room mỗi phút mỗi IP và tối đa 128 room.
- [x] 9.3 Origin coi các cụm đã nối qua relay là **một nhóm** khi hé lộ chunk. Cụm nào chưa nối được với cụm khác thì vẫn tính riêng như hiện nay.
- [x] 9.4 Picker biết nguồn nào ở LAN, nguồn nào qua relay: ưu tiên LAN → thành viên qua relay → origin. Đại diện dự phòng chỉ xin qua relay khi trong LAN không còn gì để xin, để một chunk không đi qua relay hai lần vào cùng một cụm.
- [x] 9.5 Test bằng relay thật chạy trong test: 4 mạng, mỗi mạng một máy; 2 mạng có 3 máy, tắt đại diện chính giữa chừng; relay từ chối vì quá lượt; người gửi thoát sớm khi các máy khác mạng. `TestSwarmTwoClusters` và `TestSwarmPortBlockedUsesRelay` giữ nguyên điều kiện.
- [x] 9.6 *(làm ở Phase 11, không cần tăng `protocolVersion`)* Thêm vào tin tiến độ danh sách `chunk nào, nhận từ ai` kể từ tin trước (cho Phase 11).

**Khác kế hoạch ban đầu:**
- **9.3: cụm của origin luôn là nhóm riêng**, chỉ gộp các cụm bên ngoài với nhau. Gửi trong LAN không tốn Internet, nên không cần tiết kiệm. Các cụm ngoài được gộp ngay từ đầu; quá 8 s (`swarmNoLinkLimit`) mà không nối được, hoặc mất nối chừng ấy lâu, thì tách ra để origin gửi riêng.
- **9.2:** thực tế mỗi máy chỉ có tối đa 4 kết nối với các đại diện khác, cộng 1 với origin. Hai người nhận chờ 0,3 s rồi mới gặp nhau, để cặp có origin vào relay trước.
- **Đại diện dự phòng chỉ gặp origin**, không gặp các cụm khác. Đại diện chính rớt thì origin tính lại và máy dự phòng lên thay.
- **Không tăng `protocolVersion`:** Phase 9 không đổi định dạng tin nào. Dù vậy, khi đo thì mọi máy vẫn nên dùng cùng một bản build.
- **`TestSwarmTwoClusters` đổi cách đo, giữ nguyên mức (1–1,5 lần):** trước đếm byte cụm B nhận *từ origin*, nay đếm byte thật *đi qua relay*, vì cụm B có thể nhận từ đại diện của cụm A. Cách đo mới bắt được một lỗi: máy cùng LAN với origin kéo chunk ngược về qua relay (1,6–1,85 lần). Đã sửa trong `source` (`picker.go`).

**Test:** `src/group/swarm_relay_test.go` (4 mạng; đại diện tắt đột ngột; relay từ chối các máy nhận; người gửi thoát sớm khi mỗi máy một mạng; `TestRelayPlan` với 2–30 mạng) và `TestPickLANBeforeRelay`.

**Kết quả** (20 MiB, 4 MiB/s, 3 lần; [bảng đầy đủ](02-so-sanh.md#hai-hạn-chế-nặng-đo-ngày-2026-12-23-m15)): 4 mạng 4,1 s, origin upload 1,00 lần (mục tiêu: ≤ 8 s, ≤ 1,3 lần). 10 mạng 49,1 → 4,8 s. **Không nhanh hơn** khi người gửi có người nhận cùng LAN và chỉ một mạng ngoài. Phase 8 không chậm đi (`TestPerfUneven`). `go test ./...`: 34 test hỏng, trùng hoàn toàn với croc gốc 11.7.5.

---

### Phase 10: kiểm chứng

- [x] 10.1 **`-race`** trong Docker, lặp 3 lần: `src/swarm` không có cảnh báo nào. `src/group` có 4 loại, **không loại nào ở phần swarm**:
  - *Tranh `os.Stderr`* ở `par` và `p2p`: tuỳ chọn `Quiet` của croc thay `os.Stderr` mỗi lần tạo phiên, mà nhóm chạy nhiều phiên cùng lúc. **Đã sửa** trong `src/group/crocrun.go` (`silenceCroc`), không đụng lõi croc.
  - *Ba loại có sẵn ở croc gốc và thư viện* (`saferith`, `peerdiscovery`, `redactError`): bỏ qua, lý do từng cái ở [race-bo-qua.txt](../scripts/group/race-bo-qua.txt).
  - Chạy lại: `powershell -ExecutionPolicy Bypass -File .\scripts\group\race.ps1` (cần Docker, khoảng 3 phút).
- [x] 10.2 **H9:** chạy 300 lần ([thoat-cham.csv](minh-chung/thoat-cham.csv)): trung bình 15 ms, lâu nhất 578 ms, không lần nào quá 1 s. Chụp stack 14 lần quá 60 ms: 13 lần đang chờ **ghi hoặc đóng file log** (`eventlog.go`), lần còn lại đã xong khi chụp. Lần 1,7 s trước đây nhiều khả năng cũng vậy, vì ổ SSD này có lúc khựng nhiều giây (L4), nhưng không tái hiện được đúng mức đó. **Không sửa:** trước khi thoát vẫn phải chờ log ghi xong.
- [x] 10.3 **Mạng ảo bằng Docker** ([script](minh-chung/mang-ao/README.md), [kết quả M18](02-so-sanh.md#mạng-ảo-có-router-nat-đo-ngày-2026-12-24-m18)). Khác kế hoạch: mọi máy ở chung một container, mỗi máy một network namespace, nhờ vậy có được router NAT thật. Kết quả:
  - Swarm nhanh nhất ở cả 5 ca. Phase 9 được xác nhận: 4 mạng từ 22,1 xuống 6,0 s.
  - **Phase 8 gần như không nhanh hơn khi đường truyền nghẽn thật.** Upload đầy làm ACK của TCP bị kẹt, nên máy yếu tải xuống chậm. Máy yếu tự đặt `--throttleUpload` khoảng 80 % thì từ 17,8 còn 11,4 s.
  - *Còn có thể làm (chưa làm, cần nhóm đồng ý):* tự đo upload của máy và tự giới hạn, để người dùng khỏi phải đặt tay.
- [ ] 10.4 **Laptop lần 1** (người làm): theo [6.4](#64-việc-tiếp-theo-thử-trên-windows-và-nhiều-laptop), lần a, b, d, e; có switch thì thêm c. Thêm **lần f**: như lần a, nhưng một máy nhận chạy `--throttleUpload 256k`. Lần e giờ là ca quan trọng, vì nó kiểm tra Phase 9.
- [ ] 10.5 **Đo thử UDP multicast** trong cùng buổi. Công cụ đã có: lệnh ẩn `croc group multicast listen` và `send` (`src/group/multicast.go`), cách chạy ở bước 3 của 6.4. Thử sơ bộ trên một laptop, qua wifi ở nhà: yêu cầu 10 và 20 MiB/s nhưng card wifi chỉ phát được khoảng 3,5–3,7 MiB/s.
- [ ] 10.6 **Quyết định về H4 (28/12).** Trên wifi, mỗi bản sao giữa hai máy phải đi qua router, nên càng nhiều người nhận càng tốn sóng, bất kể ai gửi. Muốn vượt giới hạn này thì phải phát **một lần cho mọi người cùng nghe**, tức UDP multicast.
  - *Chỉ làm khi* 10.5 cho thấy multicast nhanh hơn swarm ở lần b ít nhất 2 lần, và mất gói dưới 5 %. Nhiều router phát multicast ở tốc độ rất thấp, nên khả năng không đạt là đáng kể.
  - *Nếu làm:* origin phát mỗi chunk một lần bằng multicast, mã hoá bằng khoá nhóm. Chunk nào thiếu gói thì xin lại qua swarm như bình thường; SHA-256 từng chunk đã có sẵn để kiểm tra. Tắt mặc định, bật bằng cờ.
  - *Nếu không làm:* đưa số đo vào báo cáo để giải thích giới hạn. Đây vẫn là một kết quả tốt để trình bày.

**Xong khi:** `02-so-sanh.md` có bảng riêng cho nhiều laptop, ghi rõ cả ca swarm không nhanh hơn.

---

### Phase 11: trang theo dõi trực tiếp ✅

`croc group send --mode swarm --ui` in ra một địa chỉ `http://127.0.0.1:9070/`. Mở địa chỉ đó trên máy người gửi và chiếu lên màn hình lúc demo.

**Cách làm** (`src/group/ui.go`, `src/group/ui/`): trang chỉ đọc đúng một thứ, là các dòng log JSONL mà origin vẫn ghi. Chạy thật thì mỗi dòng vừa ghi được đẩy luôn xuống trình duyệt; phát lại thì đọc từ file. Nhờ vậy hai cách xem luôn giống nhau, và thứ gì bị cấm trong log (mã nhóm, khoá) thì cũng không ra tới trang.

- [x] 11.0 (việc 9.6) `Node.Arrivals` ghi lại mỗi chunk nhận từ máy nào; member kể cho origin trong tin tiến độ (`got`, `relayed`). **Không tăng `protocolVersion`**: bản cũ bỏ qua hai trường này, nên vẫn vào chung nhóm được, chỉ là trang không biết nguồn chunk của máy đó. Origin kiểm tra lại: mỗi chunk chỉ tính một lần, máy lạ hoặc chunk lạ thì bỏ.
- [x] 11.1 Máy chủ HTTP (`net/http`) chỉ nghe `127.0.0.1`, cổng 9070–9079. Dữ liệu đẩy bằng **Server-Sent Events**, mỗi giây một lần. Mỗi trình duyệt tự đọc theo tốc độ của nó, nên trình duyệt chậm hay bị đóng không làm origin phải chờ. Mở trang giữa chừng vẫn thấy từ đầu.
- [x] 11.2 Trang có: bốn số tóm tắt; sơ đồ các máy theo mạng, mũi tên dày theo tốc độ, nét liền là LAN, nét đứt là relay; bản đồ chunk từng máy; bảng "từ máy nào sang máy nào"; các sự kiện. **Bấm vào một máy** thì các chunk đi ra từ máy đó sáng lên trên bản đồ của mọi máy. Khác kế hoạch: màu chỉ phân biệt *từ người gửi*, *từ thành viên khác* và *có sẵn từ trước*, vì mỗi máy một màu thì từ 4 máy trở lên khó phân biệt; tên máy cụ thể hiện khi đưa chuột vào ô.
- [x] 11.3 Ba file (HTML, CSS, JS) nhúng vào exe bằng `go:embed`, không dùng thư viện ngoài, không tải gì từ Internet. Khác kế hoạch (một file) để chính sách bảo mật của trang (CSP) cấm được mọi mã viết thẳng trong HTML.
- [x] 11.4 An toàn: chỉ nhận `GET`, từ chối `Host` lạ (chống DNS rebinding), không cho trang khác nhúng, tên máy và tên file chỉ hiện dưới dạng chữ. `TestGroupNoSecretsOnScreen` quét cả dữ liệu của trang.
- [x] 11.5 Máy nhận có thanh tiến độ một dòng, cập nhật mỗi giây (`src/group/statusline.go`). Đầu ra bị chuyển vào file thì vẫn in một dòng mỗi 5 s như cũ.
- [x] 11.6 **Phát lại:** `croc group report --replay <log>`, thêm `--speed 0.25` để chiếu chậm bốn lần. **Mọi** lần chạy swarm đều phát lại được, kể cả khi không bật `--ui`, vì log luôn có sự kiện `swarm_progress` mỗi giây.

**Cách dùng khi demo:**
```powershell
.\croc-nvl.exe group send --expect 4 --mode swarm --ui --throttleUpload 2M .\thu-50MB.bin   # mở địa chỉ in ra
.\croc-nvl.exe group report --replay --speed 0.5 .\logs                                    # chiếu lại lần mới nhất
```
Khi cả nhóm xong thì chương trình thoát: trang đang mở vẫn giữ hình cuối, nhưng **tải lại trang sẽ báo lỗi**, lúc đó dùng `--replay`. Nên gửi file đủ lớn để lần truyền kéo dài ít nhất 15 s, vì trang chỉ cập nhật mỗi giây.

**Test:** `ui_test.go` (trang nhận đúng từng dòng của log, mỗi máy đủ chunk và mỗi chunk một lần, đóng trình duyệt giữa chừng, chỉ đọc, phát lại), `statusline_test.go`, `TestArrivalsNameTheSender`.

**Trang có làm chậm việc gửi không** ([số thô](minh-chung/chi-phi-ui.csv), [M19](02-so-sanh.md#trang-theo-dõi-có-làm-chậm-không-và-vì-sao-có-lần-chậm-30-s-m19)):
- Có giới hạn tốc độ, giống lúc demo: 4,4 s cả hai bên, kể cả khi Chrome đang mở trang. Đạt mức 5 %.
- Không giới hạn: trung vị 1,2 s cả hai bên. Cả hai đều có vài lần vọt lên do ổ đĩa, nên không kết luận được chính xác tới 5 %.
- **Mở trình duyệt trước khi bắt đầu gửi.** Chrome lúc khởi động ghi ổ đĩa nhiều, và làm bước lưu file chậm lại (việc 11.7).

- [ ] 11.7 *(tìm ra khi đo, chưa sửa, cần bạn đồng ý)* **Tải xong nhưng lưu file chậm (H11).** Khi ổ đĩa bận, `Store.Finish` có thể mất hơn 30 s dù mọi chunk đã tới từ giây thứ 2 ([số đo từng bước](minh-chung/luu-file-cham.txt)). Windows bắt chờ dữ liệu xuống hết ổ ở hai bước: bỏ dấu sparse (`clearSparse`, thêm vào khi sửa L4) và đặt lại thời gian sửa file (`Chtimes`).
  - *Đề xuất:* đưa file ra đúng tên và báo xong trước, rồi mới bỏ dấu sparse, kèm dòng "đang ghi nốt xuống ổ đĩa". Phải đo lại, vì có thể thời gian chờ chỉ dồn sang `Chtimes`.
  - *Ảnh hưởng:* chủ yếu khi nhiều máy giả lập ghi chung một ổ. Trên laptop thật, mỗi máy chỉ ghi một bản nên nhẹ hơn, nhưng lần đo b (200 MB) vẫn nên để ý: phát lại log là thấy ngay lúc nào đủ chunk và lúc nào báo xong.

---

### Phase 12: mở lại nhóm khi người gửi hỏng hoặc đã thoát ✅

**Ý chính:** ai giữ **đủ dữ liệu** đều mở lại được nhóm với **cùng mã**. Một cơ chế giải quyết cả ba việc: người gửi tắt đột ngột rồi bật lại, người vào muộn sau khi người gửi đã thoát, và hai máy trực cùng tắt.

**Cách dùng** (đứng ở máy bất kỳ có đủ dữ liệu, kể cả một máy vừa nhận xong):
```powershell
$env:CROC_SECRET = "<mã nhóm cũ>"
.\croc-nvl.exe group send --mode swarm --reuse-code .\thu-50MB.bin   # nhấn Enter khi thấy đủ người, hoặc thêm --expect
```

**Cách làm** (`src/group/reopen.go`):
- Người gửi luôn giữ một room riêng trên relay. Người mở lại vào room đó hỏi trước; 3 s không ai trả lời thì mới được làm. Hai người mở lại cùng lúc thì ai có số ngẫu nhiên lớn hơn được.
- Mỗi lần thành viên nối với một người gửi là một *phiên* (`swarmSession`) có ID, khoá và cổng riêng. Dữ liệu đã tải dùng chung cho mọi phiên. Phiên cũ vẫn chia chunk cho tới khi phiên mới bắt đầu.
- **Không tăng `protocolVersion`.** Bản cũ vẫn vào chung nhóm được, nhưng in một dòng `[?] origin gửi tin group-heartbeat, bỏ qua` mỗi 5 s và không tự nối lại.

- [x] 12.1 `croc group send --reuse-code`: lấy mã nhóm từ `CROC_SECRET` thay vì sinh mã mới. Từ chối nếu nhóm đó đang có người gửi.
- [x] 12.2 Thành viên mất người gửi thì **vừa** trao đổi tiếp **vừa** thử vào lại nhóm bằng mã cũ, giãn dần để không vượt giới hạn của relay. Vào được thì so mã manifest: khớp thì giữ phần đã tải và nhận khoá mới; khác thì từ chối và báo rõ.
- [x] 12.3 In **mã kiểm tra** ngắn (tính từ manifest) ở mọi máy, để người vào muộn so bằng mắt hoặc hỏi nhau. Lý do: ai có mã nhóm cũng mở lại nhóm được, nên cần một cách biết đúng là dữ liệu cũ. Máy đang tải dở thì đã tự kiểm tra ở 12.2.
- [ ] 12.4 *(tuỳ chọn, cần bạn quyết định)* **Tự động kế nhiệm:** mất người gửi thì máy đủ dữ liệu có ID nhỏ nhất tự mở lại nhóm; nó cũng hỏng thì tới máy kế tiếp. *Đề xuất: không làm trước demo.* Khi đã có máy đủ dữ liệu thì các máy còn lại vẫn tự lấy tiếp từ nó, nên lợi ích chỉ còn là nhận người vào muộn mà không ai phải gõ lệnh.
- [x] 12.5 Test: tắt người gửi khi chưa ai đủ dữ liệu, bật lại, mọi máy xong và không tải lại chunk đã có; người vào muộn nhận từ người mở lại; người mở lại dùng file khác thì bị từ chối; hai máy cùng mở lại một lúc.

**Test:** `swarm_reopen_test.go`, 8 test: ngoài các ca ở 12.5 còn có người gửi mất trước khi bắt đầu, người gửi im lặng (mất điện), và một thành viên tự đứt rồi quay lại. Qua cả với `-race`.

**Thử bằng chương trình thật** ([M20](02-so-sanh.md#mở-lại-nhóm-khi-người-gửi-hỏng-m20)): giết tiến trình người gửi giữa chừng, mở lại từ một bản sao của file; cả 3 máy xong, mỗi máy chỉ tải phần còn thiếu, SHA-256 khớp.

**Cần nhớ:**
- **Relay phải chạy bằng lệnh ở 6.4** (`--source-join-limit 600`). Với relay mặc định hoặc relay công cộng, cả nhóm chung một IP chỉ được 30 lượt vào room mỗi phút, nên có máy chờ tới khoảng 1 phút mới nối lại được. Khi đó nhấn Enter để bắt đầu với những máy đã vào; máy còn lại vào sau vẫn nhận bình thường.
- Relay phải còn chạy. Nếu relay nằm trên chính laptop người gửi thì chỉ tắt *chương trình gửi*, đừng tắt cả máy.
- Ai có mã nhóm cũng mở lại nhóm được. Máy đang tải dở tự từ chối dữ liệu khác; người mới vào thì phải tự so mã kiểm tra.
- **Chưa thử:** nhiều laptop thật, và mất điện thật (mới giả lập bằng cách cho người gửi im lặng).

**Xong khi:** demo được cảnh *tắt máy người gửi giữa chừng, bật lại, cả nhóm tự nối lại và xong*. Đạt trên một laptop; còn thử lại trên nhiều máy ở buổi đo.

---

### Phase 13: tài liệu, tập demo, vấn đáp

- [x] 13.1 Viết [`docsQ/04-demo.md`](04-demo.md): kịch bản demo cho swarm, với ba phương án mạng (a), (b), (c). Các cảnh: so `p2p` với `swarm` có trang theo dõi; một máy gửi chunk giả; tắt người gửi rồi mở lại; Wireshark ở cổng 9050–9059.
- [x] 13.2 Phần đầu của `docsQ/04-demo.md`: build, đóng gói, cài lên từng máy, 5 rule firewall, kiểm tra trước giờ demo (lấy từ 6.4, bước 2). Tài liệu trong `docs/` giữ nguyên, không cập nhật (chốt 2026-12-24); muốn biết cách chạy swarm thì chỉ đọc `docsQ`.
- [ ] 13.3 Báo cáo: bài toán → croc gốc làm gì → ba bước cải tiến (`p2p`, swarm, thích ứng) → số đo → giới hạn. Phần H1 và H2 nên kể đủ: đo ra vấn đề, tìm nguyên nhân, sửa, đo lại.
- [ ] 13.4 Chia phần để ai cũng giải thích được code: (1) relay, room, PAKE, kênh điều khiển; (2) manifest, bitfield, lưu và tải tiếp; (3) chọn chunk, super-seeding, thích ứng tốc độ; (4) kết nối mã hoá, cụm mạng, relay giữa các mạng, trang theo dõi. Mỗi phần có khoảng 10 câu hỏi kèm trả lời ngắn và chỗ trong code.
- [ ] 13.5 Tập đủ hai lần, bấm giờ. Có một lần **cố ý rút mạng** để tập xử lý sự cố.
- [ ] 13.6 Gộp nhánh, khi nhóm đồng ý. `nvl-group` hiện nằm trọn trong `feat/swarm`, nên nếu nhánh đó không có commit mới thì gộp không xung đột.

**Xong khi:** một người không làm phần swarm chạy được demo chỉ bằng `docsQ/04-demo.md`.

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
| Nhóm khó giải thích code khi thầy hỏi | Trung bình | Mỗi phase tách được để một người phụ trách và trình bày; việc 13.4 |
| Không hẹn đủ người để đo cuối tuần 26–27/12 | Trung bình | Đo với 3 máy cũng được; lùi tới 02–03/01 là muộn nhất |
| Thêm tính năng sát ngày làm hỏng phần đang chạy | Trung bình | Ngừng thêm từ tối 03/01; giữ bản exe đã đo lần 2 làm bản demo |
| Mạng phòng demo chặn các máy nối với nhau | Trung bình | Hotspot riêng, relay trên laptop; phát lại log (11.6) |
| Cả hai máy trực cùng tắt đột ngột | Thấp | Tải tiếp phần còn thiếu (mục 4.11) |

---

## 8. Việc cần bạn và nhóm chốt

| # | Câu hỏi | Đề xuất | Cần trước |
|---|---|---|---|
| 1 | Brief của nhóm đang để "chia mảnh kiểu BitTorrent" **ngoài phạm vi** (mục 2, D6). Nhóm có đồng ý mở lại không? | Đồng ý. Đã làm thành chế độ riêng, `p2p` vẫn là mặc định và không đổi | Trước khi gộp vào nhánh chung |
| 2 | ~~Hạn nộp hoặc demo tiếp theo là ngày nào?~~ | **10/01/2027** (chốt 2026-12-23) | – |
| 3 | ~~Ai sửa L1 và L2?~~ | **Đã sửa** (`c8302f7a`) | – |
| 6 | Khi nào gộp `feat/swarm` với nhánh của thành viên kia? | Đã push ngày 2026-12-23. Gộp sau buổi đo lần 2 (việc 13.6) | 13.6 |
| 7 | Có làm UDP multicast không? | Chờ số đo ở 10.5 | 28/12 |
| 8 | Ai phụ trách phần nào khi vấn đáp? | Bốn phần ở 13.4 | 29/12 |
| 9 | Có làm tự động kế nhiệm (12.4) không? | Không, trước demo. Lý do ở 12.4 | 03/01 |
| 10 | Phương án mạng nào làm chính hôm demo? | (b): chung một hotspot, relay trên laptop. (a) là cảnh phụ nếu lần đo e chạy tốt. Lý do ở [04-demo.md, mục 1](04-demo.md#1-chọn-phương-án-mạng) | 03/01 |
| 4 | Có mấy laptop để đo, dùng wifi hay dây? | Ít nhất 4 máy; có switch dây càng tốt | 6.4 |
| 5 | ~~Cần mấy người nhận đủ thì origin được thoát?~~ | **Đã chốt: 2** (2026-12-23) | – |
