# 02. So sánh croc gốc và bản cải tiến

> Đọc [01-tim-hieu-croc.md](01-tim-hieu-croc.md) trước nếu chưa quen với room, relay, PAKE.
> Mã minh chứng dạng **[M1]**, **[M2]**… tra ở [mục 7](#7-danh-mục-minh-chứng). Số liệu thô nằm trong [minh-chung/](minh-chung/README.md).

## 0. Kết luận nhanh

Bài toán: gửi **một file cho N người**. Có ba bản cần phân biệt:

| Bản | Là gì | Trạng thái |
|---|---|---|
| **A. croc gốc** 11.7.5 | Gửi 1-1, N người thì gửi N lần | Có sẵn |
| **B. `croc group`** | Nhóm đã làm: ai nhận **đủ file** thì gửi tiếp | **Đã có code**, đo được |
| **C. `croc group --mode swarm`** | Cải tiến: ai có **chunk nào** thì gửi chunk đó ngay | **Đã có code**, đo được trên một máy (Linux và Windows); chưa thử trên nhiều laptop |

File 20 MB, mỗi máy upload tối đa 4 MiB/s:

| | 4 người | 10 người | Người gửi upload (10 người) |
|---|---:|---:|---:|
| A. croc gốc, gửi lần lượt | 17,5 s | 43,8 s | 10 lần file |
| B. `croc group --mode p2p` | 13,5 s | 18,3 s | 3 lần file |
| C. `croc group --mode swarm` | **4,1 s** | **5,1 s** | **1 lần file** |

Cả ba dòng đều đo bằng chương trình thật, trung bình 3 lần **[M10]**. Với 10 người, swarm nhanh hơn croc gốc khoảng 8,6 lần và nhanh hơn `p2p` khoảng 3,6 lần.

Ba điều cần nhớ khi trình bày:
1. Thời gian của B và C tính từ lúc nhóm bắt đầu, **không** tính lúc mọi người vào nhóm. Thời gian của A tính cả bắt tay từng người.
2. Lợi ích chỉ rõ khi **upload của người gửi là nút thắt**. Không giới hạn tốc độ trên cùng một máy thì `par` còn nhanh hơn swarm (2,2 s so với 2,7 s, **[M12]**); các máy chung một wifi cũng có thể không nhanh hơn ([mục 6](#6-khi-nào-swarm-không-giúp-ích)).
3. Mọi phép đo ở đây chạy trên **một máy**, chưa phải nhiều laptop. Bảng trên là của Linux; đo lại trên Windows cho kết quả gần như nhau ([mục 5](#đo-trên-windows-m13)).

---

## 1. Ba cách gửi khác nhau thế nào

```
A. croc gốc                 B. croc group p2p             C. swarm
S ──file──► R1              S ──file──► R1                S ─c1─► R1 ◄─c2─► R2
S ──file──► R2              xong rồi mới:                 S ─c2─► R2 ◄─c3─► R3
S ──file──► R3              S ──► R2,  R1 ──► R3          S ─c3─► R3 ◄─c1─► R1
S ──file──► R4              xong rồi mới: ...             tất cả diễn ra CÙNG LÚC
```

Đặt F = cỡ file, N = số người nhận, u = tốc độ upload mỗi máy (giả sử bằng nhau, download dư sức).

| Cách | Thời gian lý tưởng | N = 4 | N = 10 | Người gửi upload |
|---|---|---:|---:|---:|
| A | N × F/u | 4 F/u | 10 F/u | N lần |
| B | ⌈log₂(N+1)⌉ × F/u | 3 F/u | 4 F/u | Tối đa ⌈log₂(N+1)⌉ lần |
| C | max( F/u , N×F / (tổng upload cả nhóm) ) | 1 F/u | 1 F/u | 1 lần |

- **B:** sau mỗi vòng số máy có file tăng gấp đôi: 1 → 2 → 4 → 8 → 16. Trong vòng đầu, chỉ một máy upload; các máy khác ngồi chờ.
- **C:** mọi máy upload gần như từ đầu. Đây là công thức phân phối P2P kinh điển trong giáo trình mạng máy tính (Kurose & Ross).

---

## 2. Bảng so sánh chi tiết

Ký hiệu: ✅ có trong code.

| Tiêu chí | A. croc gốc | B. `croc group` | C. swarm |
|---|---|---|---|
| Người nhận mỗi mã | 1 | ✅ Nhiều | ✅ Nhiều (dùng lại B) |
| Người thứ hai nhập cùng mã | Bị từ chối **[M1][M2]** | ✅ Vào nhóm | ✅ Vào nhóm |
| Ai upload | Chỉ người gửi | ✅ Người gửi + ai đã xong | ✅ Mọi người, ngay khi có chunk đầu |
| Đơn vị chuyển tiếp | – | Cả file | ✅ Chunk 256 KiB trở lên |
| Bắt đầu gửi tiếp khi nào | – | Nhận xong 100 % | ✅ Nhận xong chunk đầu tiên |
| Phát hiện dữ liệu sai | Hash cả file (xxhash) | ✅ SHA-256 cả file | ✅ SHA-256 từng chunk + cả file |
| Phải tải lại khi có dữ liệu sai | Cả file | Cả file | ✅ Một chunk |
| Mã hoá đầu-cuối | Có | ✅ Có, mỗi lượt một khoá | ✅ Có, mỗi cặp máy một khoá |
| Relay đọc được nội dung | Không | Không | Không |
| Relay lưu file | Không | Không | Không |
| Dữ liệu đi qua relay | Khi không đi thẳng được | ✅ Như A | ✅ Chỉ khi không đi thẳng được |
| Người chậm làm chậm cả nhóm | Có (gửi lần lượt) | Một phần: chiếm chỗ của nguồn | ✅ Rất ít **[M6]** (mới có số của mô hình) |
| Người vào muộn | Gửi lại từ đầu | ✅ Nhận từ người đã xong | ✅ Nhận từ nhiều người cùng lúc |
| Một người thoát giữa chừng | Lượt đó hỏng | ✅ Giao lại cả file | ✅ Chỉ mất chunk đang tải |
| Người gửi phải ở lại tới khi | Từng lượt xong | Cả nhóm xong | ✅ **Có 2 người nhận đủ** mà mọi máy chưa xong đang nối tới **[M11]** |
| Người gửi hỏng giữa chừng | Chạy lại từ đầu, với mã mới | Cả nhóm dừng | ✅ Ai đủ dữ liệu cũng mở lại được bằng **cùng mã**; các máy tự nối lại, chỉ tải phần thiếu **[M20]** |
| Người nhận phải ở lại sau khi xong | Không | Có, tới khi cả nhóm xong | ✅ Không, khi người gửi còn online. Người gửi đã thoát thì cần 2 máy khác ở lại (Ctrl+C luôn thoát được ngay) |
| Gửi thư mục | ✅ Có | Không, chỉ 1 file | ✅ Có, giữ nguyên cấu trúc **[M11]** |
| Resume sau khi tắt chương trình | ✅ Có | Không | ✅ Có, tải tiếp được cả từ người gửi khác **[M11]** |
| Trình duyệt | ✅ Có | Không | Không |
| Độ phức tạp | Đã ổn định | Trung bình | **Cao nhất** |

croc gốc vẫn hơn ở hai dòng cuối (trình duyệt, độ ổn định), và là bản duy nhất trong ba bản đã được dùng rộng rãi. Vì vậy cải tiến là **lệnh riêng** `croc group`, không thay `croc send`.

---

## 3. Từng thay đổi và minh chứng

### 3.1 Thay đổi đã có (A → B)

Ngoài test, thay đổi trên phần lõi của croc gốc rất nhỏ: 95 dòng thêm hoặc sửa ở 5 file, còn lại là package mới. Xem bằng `git diff --stat v11.7.5 88fe70a4 -- src`.

| # | Thay đổi | Trước (croc gốc) | Sau | Minh chứng |
|---|---|---|---|---|
| 1 | Một mã cho cả nhóm | Room chỉ có `first`, `second` (`src/tcp/tcp.go:56`); người thứ ba nhận `room full` (`:640`) | Origin giữ sẵn nhiều room, mỗi người một room: `acceptMembers` (`src/group/origin.go`) | **[M2]**: người thứ hai bị `relay admission rejected`. **[M4]**: 4 người cùng một mã |
| 2 | Gửi tiếp | Nhận xong là thoát | `planTransfers` (`src/group/schedule.go`) giao người đã xong gửi tiếp | **[M4]**: dòng `Lượt #2: #1 m1 → #2 m4` |
| 3 | Người gửi upload ít hơn | N lượt | 3 lượt cho 10 người | **[M3]**: cột `origin_gui_luot` |
| 4 | Biết ai nối thẳng được với ai | Bên nhận tự dò | Probe từng cặp, kiểm tra danh tính bằng HMAC (`src/group/probe.go`) | **[M4]**: dòng `Cụm LAN (theo probe)` |
| 5 | Chống người chuyển tiếp gian lận | Không cần, vì chỉ có một nguồn | So với SHA-256 do origin gửi (`src/group/member.go`), cấm nguồn sai (`banSource`, `src/group/origin_assign.go`) | Test `TestGroupCorruptSourceIsBanned` |
| 6 | Giới hạn upload theo **máy** | Theo từng phiên | `Options.UploadLimiter` (`src/croc/croc.go:170`) dùng chung cho nhiều phiên | Test `TestSharedUploadLimiterThrottlesCombinedUpload` |
| 7 | Báo khi bên gửi đã sẵn sàng | Không có | `Options.OnRelayReady` (`src/croc/croc.go:164`) | `src/croc/relay_ready_test.go` |

### 3.2 Thay đổi mới (B → C)

| # | Vấn đề còn lại ở B | Bằng chứng có vấn đề | Cách làm ở C | Bằng chứng có tác dụng |
|---|---|---|---|---|
| 8 | Phải nhận xong mới được gửi tiếp, nên phần lớn máy ngồi chờ | `schedule` chỉ coi máy `statusDone` là nguồn (`src/group/origin_assign.go`). **[M4]**: trong 4,3 s đầu chỉ có 1 lượt chạy | Chuyển tiếp theo chunk | **[M10]**: 18,3 s → 5,1 s với 10 người |
| 9 | Người gửi vẫn upload nhiều lần | **[M3]**: 3 lượt cho 10 người | Super-seeding: mỗi chunk rời người gửi khoảng một lần (`src/swarm/seeder.go`) | **[M10]**: 1,00 lần ở cả 6 lần đo |
| 10 | Sai 1 byte phải tải lại cả file | `verifyFile` chỉ chạy khi đã nhận xong (`src/group/member.go`) | SHA-256 từng chunk | **[M11]** mục 4: máy gian lận bị cấm, 4/4 máy còn lại nhận đúng, người gửi upload 1,05 lần. Test `TestSwarmCheaterIsBanned` |
| 11 | Mỗi người chỉ tải từ một nguồn, nguồn chậm thì chịu | `mem.receiving` chỉ giữ một lượt (`src/group/member.go`) | Tải từ nhiều máy cùng lúc | **[M6]** `slow`: một máy chỉ tải được 1 MB/s, 9 máy kia vẫn xong sau 5,8 s |
| 12 | Nguồn rớt thì lượt đó làm lại từ đầu | `onMemberGone` → `failAssignment` (`src/group/origin.go`) | Chỉ xin lại chunk đang dở | Test `TestSwarmMemberCrashes`. **[M6]** `churn`: 3 máy thoát giữa chừng, 7/7 máy còn lại nhận đúng |
| 13 | Người gửi phải ở lại tới khi cả nhóm xong; thoát sớm thì mọi người hỏng theo | Member mất kênh với origin là dừng ngay: `mất kết nối với origin` (`src/group/member.go`) | Quy tắc **2 máy trực**: origin thoát khi có 2 người đủ file, người nhận khác xong thì về ngay ([thiết kế](03-ke-hoach.md#49-người-gửi-thoát-sớm)) | **[M11]** mục 1 và 2: origin thoát khi 2/5 máy đủ, tắt đột ngột một máy giữ dữ liệu, cuối cùng 5/5 máy đúng. Test `TestLeaveAlwaysKeepsTwo`, `TestSwarmHoldersAskToLeave` |
| 14 | Không gửi được thư mục | `NewOrigin` từ chối nếu không phải file thường (`src/group/origin.go`) | Coi cả thư mục là một dãy byte liền nhau rồi chia chunk ([thiết kế](03-ke-hoach.md#410-gửi-thư-mục)) | **[M11]** mục 5: thư mục 201 file, có thư mục rỗng và tên tiếng Việt; `diff -r` không thấy khác biệt ở cả 3 máy. Test `TestSwarmSendsFolder` |
| 15 | Hai mạng LAN khác nhau: mỗi lượt qua relay là cả file | `planTransfers` giao từng lượt | Chỉ hai máy đại diện của mạng kia lấy chunk qua relay, rồi chia cho nhau | Test `TestSwarmTwoClusters`: cả 3 máy ở mạng kia chỉ lấy tổng cộng 1,0–1,5 lần cỡ file qua relay |
| 16 | Tắt máy giữa chừng thì tải lại từ đầu | `RunMember` xoá thư mục tạm khi thoát | Giữ phần đã tải, mở lại theo mã nội dung | **[M11]** mục 3: đã có 58/77 chunk, chỉ tải 4,6 MiB còn thiếu, từ một người gửi khác |

### 3.3 Vì sao không chọn cách khác

| Cách | Vì sao không chọn làm hướng chính |
|---|---|
| **Relay giữ đệm và phát lại 1→N** ([tài liệu đề xuất ban đầu](https://claude.ai/artifact/Sfu3NnjPTqDrbaFqZebdNP)) | Trong mô hình, relay nhanh thì **ngang swarm** (3,8 s) và tốt hơn khi người nhận upload yếu. Nhưng relay phải phát đủ N lần và giữ dữ liệu; relay chỉ phát được 8 MiB/s thì mất 22,8 s **[M6]**. Cần sửa `pipe`, phần nhạy cảm nhất của relay. Giữ làm Phase 7.4 |
| **Mở rộng `croc store`** | Cần chạy `croc-web`, file nằm trên máy chủ, mất tính trực tiếp của croc. Hiện chỉ một người tải mỗi lúc (`src/store/service.go:1122`) |
| **Tăng `--slots` của B** | Chia nhỏ băng thông của nguồn, vẫn phải nhận xong mới gửi tiếp |

---

## 4. Mô hình có đáng tin không

Cùng điều kiện (20 MB, 4 MiB/s mỗi máy), so mô hình với croc thật ở những chế độ đã có code:

| Chế độ | N | Mô hình [M5] | Croc thật [M3] | Mô hình nhanh hơn |
|---|---:|---:|---:|---:|
| Gửi song song (`par`) | 4 | 18,0 s | 18,8 s | 4 % |
| | 10 | 46,5 s | 47,7 s | 3 % |
| `p2p` | 4 | 11,3 s | 13,5 s | 16 % |
| | 10 | 16,0 s | 18,3 s | 13 % |

Mô hình luôn **lạc quan hơn** vì bỏ qua bắt tay và mã hoá. Ở `p2p`, mỗi vòng croc thật tốn thêm khoảng 0,6–0,7 s.

**So với bản thật:** với swarm, mô hình đoán 3,9 s (N = 4) và 4,3 s (N = 10); chương trình thật mất 4,1 s và 5,1 s **[M10]**. Chênh lệch 5–19 %, cùng mức với `p2p`. Riêng phần truyền chunk, chưa qua `croc group`, mất 3,9 s và 5,1–5,2 s **[M9]**.

---

## 5. Kết quả đầy đủ

### Chương trình thật [M10]

Trung bình 3 lần đo, cùng một bản build; cả 30 lần đều đúng SHA-256 ở tất cả người nhận.

| Cách | N = 4 | N = 10 | Người gửi upload (N = 4 / 10) |
|---|---:|---:|---:|
| croc gốc, lần lượt | 17,5 s | 43,8 s | 4 / 10 lần |
| `group --mode seq` | 18,6 s | 47,3 s | 4 / 10 lần |
| `group --mode par` | 18,8 s | 47,7 s | 4 / 10 lần |
| `group --mode p2p` | 13,5 s | 18,3 s | 2 / 3 lần |
| `group --mode swarm` | **4,1 s** | **5,1 s** (4,9–5,3) | **1,00 / 1,00 lần** |

- `croc group` ở `seq` chậm hơn croc gốc một chút, vì mỗi lượt có thêm bước giao việc. Croc gốc ở đây lại được **lợi**: script gõ mã ngay lập tức, còn người thật phải gửi 10 mã cho 10 người.
- Lần đo đầu tiên **[M3]** có một nhóm 10 người không bắt đầu được vì lỗi L1. Sau khi sửa (`c8302f7a`), không lần nào trong 24 lần đo `croc group` gặp lại.

### Không giới hạn tốc độ [M12]

File 200 MB, 4 người, mọi máy trên một máy Linux 2 nhân, trung bình 3 lần:

| `seq` | `par` | `p2p` | `swarm` |
|---:|---:|---:|---:|
| 4,2 s | **2,2 s** | 3,4 s | 2,7 s |

Ở đây nút thắt là CPU, không phải mạng: mọi máy dùng chung 2 nhân, nên chia việc upload cho người nhận không có lợi. **`par` nhanh nhất**, swarm đứng thứ hai. Kết quả này không nói lên điều gì về nhiều laptop thật.

### Đo trên Windows [M13]

Bảng riêng, **không** so trực tiếp với bảng Linux vì khác máy. Relay và mọi máy là các tiến trình trên cùng một laptop.

**File 20 MiB, `--throttleUpload 4M`**, trung bình 3 lần, 84/84 file nhận được đều khớp SHA-256:

| Cách | N = 4 | N = 10 | Người gửi upload (N = 4 / 10) |
|---|---:|---:|---:|
| `group --mode p2p` | 14,2 s | 19,2 s | 2 / 3 lần |
| `group --mode swarm` | **4,4 s** | **5,2 s** (5,1–5,4) | **1,00 / 1,00 lần** |

**File 200 MiB, không giới hạn tốc độ, N = 4.** Ghi cả 3 lần đo vì có lần lệch rất xa:

| Cách | Lần 1 | Lần 2 | Lần 3 |
|---|---:|---:|---:|
| `seq` | 4,2 s | 3,8 s | **36,7 s** |
| `par` | 1,5 s | 2,5 s | 1,5 s |
| `p2p` | 3,0 s | 2,9 s | 2,9 s |
| `swarm` | 1,6 s | 1,8 s | 1,2 s |

- Không giới hạn tốc độ thì **swarm không nhanh hơn `par`**: hai cách ngang nhau. Swarm có lợi hơn ở chỗ người gửi chỉ phải upload 1 lần, thay vì 4 lần như `par`.
- Lần 36,7 s của `seq` là do ổ đĩa: 4 máy cùng ghi vào một SSD loại QLC gần đầy, tốc độ ghi có lúc tụt từ khoảng 1.000 xuống 30 MB/s. Trên nhiều laptop, mỗi máy chỉ ghi một bản nên ít gặp hơn.
- **Trước khi sửa lỗi L4**, swarm đo được 34,9 / 1,1 / 32,8 s ([số thô](minh-chung/ket-qua-windows-truoc-L4.csv)). Không quy hết cho L4 được, vì riêng ổ đĩa cũng gây khựng cỡ đó. Bằng chứng rõ hơn là đo riêng phần truyền chunk (4 máy, 200 MiB): trung vị từ khoảng 2,3 s (8 lần) xuống 0,45 s (28 lần).

**Tình huống khó trên Windows [M14]:** gửi thư mục tên tiếng Việt (205 mục, có thư mục rỗng) thì cả 3 máy giống hệt bản gốc; người gửi thoát sớm rồi tắt đột ngột một máy đang giữ dữ liệu thì vẫn 5/5 máy đúng; tắt máy nhận khi đã có 54/80 chunk thì lần sau chỉ tải 6,5 MiB còn thiếu.

Điều kiện: ngày 2026-12-23, Windows 11, i7-12700H (14 nhân), RAM 16 GB, SSD Intel QLC 512 GB, Defender bật, commit `8fb84d71`. Ba loạt đo có giới hạn tốc độ (swarm; p2p N = 4; p2p N = 10) chạy cùng lúc; loạt không giới hạn chạy riêng.

### Hai hạn chế nặng, đo ngày 2026-12-23 [M15]

File 20 MiB. Origin và máy thường upload 4 MiB/s. Đo bằng code thật của `src/swarm`, có mã hoá, mọi máy trong một tiến trình trên Windows; **không** có relay, PAKE và `croc group`.

| Trường hợp | Thời gian | Origin upload | Lý tưởng |
|---|---:|---:|---:|
| 6 máy nhận, đều 4 MiB/s | 5,2–5,3 s | 1,00 lần | 5,0 s |
| **H1.** Như trên, 2 máy chỉ upload 0,25 MiB/s | **41,9–53,6 s** | 1,3–1,5 lần | 5,9 s |
| **H1.** Như trên, 3 máy chỉ upload 0,25 MiB/s | 52,5 s; một lần quá 60 s | 1,05 lần | 7,2 s |
| 4 máy nhận, nối được với nhau | 4,9–5,0 s | 1,00 lần | 5,0 s |
| **H2.** 4 máy nhận ở 4 mạng khác nhau, chỉ nối được origin | **19,9–20,0 s** | **4,00 lần** | 5,0 s |

- **H1:** chỉ cần 2 trong 6 máy có upload yếu thì swarm **chậm hơn cả gửi lần lượt** (khoảng 30 s, tính theo công thức 6 × 20 ÷ 4).
- **H2:** khi mỗi người ở một mạng thì swarm **không hơn `par`**.
- "Lý tưởng" là số lớn hơn giữa *cỡ file ÷ upload của origin* và *tổng dữ liệu cần gửi ÷ tổng upload cả nhóm*.

**Sau khi sửa H1 (Phase 8) [M16]**, cùng máy, cùng cách đo, 3 lần mỗi ca:

| Trường hợp | Trước | Sau | Origin upload sau khi sửa |
|---|---:|---:|---:|
| 6 máy nhận, đều 4 MiB/s | 5,2–5,3 s | 5,3 s | 1,00 lần |
| 2 máy upload 0,25 MiB/s | 41,9–53,6 s | **10,5–12,2 s** | 1,2–1,3 lần |
| 3 máy upload 0,25 MiB/s | 52,5 s; một lần quá 60 s | **10,2–14,1 s** | 1,3–1,6 lần |
| Cả 6 máy upload 1 MiB/s | 18,9–19,3 s | **14,2–14,7 s** | **1,7–1,9 lần** |
| 4 máy nhận, 1 máy upload 64 KiB/s | 13,7–16,1 s | **7,6–9,7 s** | 1,1 lần |

- **Cái giá:** khi người nhận upload yếu, người gửi phải upload nhiều hơn 1 lần. Lúc đó origin đang rảnh, nên gửi lại vài chunk nhanh hơn là chờ máy yếu.
- Vẫn còn cách lý tưởng khoảng 2 lần khi có 2 máy yếu.
- **Kết quả này chỉ đúng khi máy yếu tự giới hạn upload trong chương trình.** Đường truyền nghẽn thật thì lợi ích nhỏ hơn nhiều, xem [M18](#mạng-ảo-có-router-nat-đo-ngày-2026-12-24-m18).
- **Không giới hạn tốc độ** thì không thấy khác: file 60 MiB, 40 lần mỗi bản, trung bình 0,33 s (cũ) và 0,29 s (mới). File 200 MiB hay khựng vì ổ đĩa: quá 0,9 s ở 4/22 lần với bản cũ và 11/22 lần với bản mới. Lúc khựng, mọi máy vẫn xin đủ 8 chunk và tổng tốc độ ghi đứng ở khoảng 120 MB/s, nên có vẻ là do ổ đĩa. Chưa chắc chắn hoàn toàn; đo trên nhiều laptop sẽ rõ hơn.

**Sau khi sửa H2 (Phase 9) [M17].** File 20 MiB, mỗi máy upload 4 MiB/s, 3 lần mỗi ca. Lần này đo cả `croc group` (mã nhóm, probe, relay thật), mọi máy và relay trong một tiến trình trên Windows. "Khác mạng" là giả lập: chặn không cho hai máy nối thẳng.

| Trường hợp | Trước | Sau | Origin upload, trước → sau |
|---|---:|---:|---:|
| 4 mạng, mỗi mạng 1 máy | 19,0–19,1 s | **4,1 s** | 4,00 → **1,00 lần** |
| 10 mạng, mỗi mạng 1 máy | 49,1 s | **4,7–5,0 s** | 10,00 → **1,00 lần** |
| 2 mạng, mỗi mạng 3 máy | 9,1–9,2 s | 7,5–7,7 s | 2,00 → **1,00 lần** |
| 2 máy cùng LAN với người gửi, 3 máy ở mạng khác | 9,1–9,2 s | 9,1 s | 2,00 → 2,00 lần |

- **Lượng dữ liệu qua relay không đổi:** mỗi mạng ngoài vẫn nhận một bản (4,01 lần với 4 mạng, 10,04 lần với 10 mạng). Chỉ khác ai là người upload.
- **Ca cuối không nhanh hơn.** Người gửi vẫn upload hai bản: một trong LAN, một ra ngoài. Ngoài thực tế bản trong LAN không tốn đường Internet, nhưng `--throttleUpload` tính chung cả hai.
- **2 mạng × 3 máy** nhanh hơn ít, vì hai mạng chỉ nối nhau qua một cặp đại diện.
- Relay chạy trên cùng máy nên không có độ trễ và giới hạn băng thông của relay công cộng. Bốn laptop dùng bốn hotspot vẫn phải đo thật (10.4, lần e).

### Mạng ảo có router NAT, đo ngày 2026-12-24 [M18]

Chương trình thật trên mạng giả lập trong Docker: mỗi máy có địa chỉ IP riêng, mỗi LAN có router NAT riêng, tốc độ upload đặt ở **card mạng** chứ không dùng `--throttleUpload`. File 20 MiB, upload 32 Mbit/s (4 MB/s). Mọi lần đều đúng SHA-256. Mô tả mạng và cách chạy: [mang-ao/README.md](minh-chung/mang-ao/README.md).

| Ca | `par` | `p2p` | `swarm` | Người gửi upload (`swarm`) |
|---|---:|---:|---:|---:|
| 4 người nhận, cùng LAN | 22,7 s | 18,1 s | **6,2 s** | 1,03 lần |
| 4 người nhận, mỗi người một mạng | 22,4 s | 17,3 s | **6,0 s** (15 lần; hai lần lệch: 8,8 và 14,7 s) | 1,03 lần |
| 6 người nhận, 2 máy chỉ upload 2 Mbit/s | 33,8 s | 99,2 s | **17,8 s** (24 lần, 14,4–27,2) | 1,40 lần |
| Trễ 100 ms khứ hồi, mất 1 % gói | 32,7 s | 78,7 s | **25,7 s** | 1,16 lần |
| Rút mạng một máy sau 2 s, tính 3 máy còn lại | 17,9 s | 14,1 s | **10,5 s** | 1,08 lần |

Mỗi ô 3 lần nếu không ghi khác; số là trung bình, riêng ca 4 mạng của `swarm` là trung vị.

**So với bản trước Phase 8–9** (`a21caed5`), cùng mạng ảo:
- **Phase 9 được xác nhận:** 4 mạng từ 22,1 s xuống 6,0 s, người gửi upload từ 4,10 xuống 1,03 lần.
- **Phase 8 thì gần như không nhanh hơn ở đây:** 19,2 s (9 lần) xuống 17,8 s (24 lần), khác hẳn mức 42–54 s xuống 10–12 s ở M16.

**Vì sao khác M16:** ở M16 máy yếu bị giới hạn *trong chương trình*, còn ở đây bị nghẽn *ở đường truyền*. Khi đường upload bị làm đầy, các gói xác nhận (ACK) của TCP cũng kẹt trong đó, nên tốc độ **tải xuống** của máy yếu tụt theo. Kiểm tra bằng `iperf3`, không dính tới croc: máy có upload 2 Mbit/s tải xuống được 30,5 Mbit/s khi upload rảnh, và chỉ **2,9 Mbit/s** khi upload đầy.

**Cách khắc phục đã đo:** máy mạng yếu chạy `croc group join --throttleUpload` khoảng 80 % tốc độ upload thật.

| Máy yếu (upload thật khoảng 240 KB/s) đặt | Cả nhóm xong sau (7 lần) |
|---|---:|
| không đặt | 17,8 s |
| `200k` | **11,4 s** (10,7–12,6) |
| `120k` | 13,0 s |
| `50k` | 13,0 s |

- Giảm bộ đệm gửi của hệ điều hành cũng đã thử, không giúp gì, nên không đưa vào code.
- `p2p` rất chậm ở ca máy yếu, vì có lượt giao cả file cho một máy yếu gửi tiếp.
- Mạng ảo giống **nối dây qua switch**, không nói lên điều gì về wifi.

### Trang theo dõi có làm chậm không, và vì sao có lần chậm 30 s [M19]

Cùng laptop Windows như M13, N = 4, mọi máy ghi chung một SSD. Ngày 2026-12-24. Mọi file nhận được đều khớp SHA-256.

| Điều kiện | Không có trang | Có trang (`--ui`) |
|---|---:|---:|
| 20 MiB, `--throttleUpload 4M` (3 lần mỗi bên) | 4,4 s | 4,4 s, Chrome đang mở trang |
| 100 MiB, không giới hạn, trung vị | 1,2 s (14 lần, lâu nhất 3,4 s) | 1,2 s (9 lần, lâu nhất 4,5 s), đọc trang bằng `curl` |

- Dòng thứ hai: cả hai bên đều có vài lần vọt lên, nên chỉ nói được là **không thấy** trang làm chậm, không nói được chính xác tới từng phần trăm.
- **Chrome khởi động đúng lúc đang gửi thì có lần mất 33–37 s** (3/7 lần). Mở Chrome mà không bật trang cũng có một lần 5,4 s (đo 2 lần). Lúc demo nên mở trình duyệt trước khi bắt đầu gửi.
- **Nguyên nhân:** ở lần 37,5 s, log cho thấy mọi máy đã có đủ chunk sau **2 giây**. Đo từng bước ở một lần khác (36,1 s) thì gần hết thời gian là chờ Windows ghi dữ liệu xuống ổ khi lưu file ([chi tiết](minh-chung/luu-file-cham.txt)). Truyền chunk không chậm. Chưa sửa, xem việc 11.7 trong [kế hoạch](03-ke-hoach.md#phase-11-trang-theo-dõi-trực-tiếp-).

### Mở lại nhóm khi người gửi hỏng [M20]

Laptop Windows như M13, chương trình thật, ngày 2026-12-24. File 38,1 MiB, 3 máy nhận, `--throttleUpload 2M`. Giết tiến trình người gửi giữa chừng, rồi mở lại bằng `--reuse-code` từ một bản sao của file. **Mỗi ca chạy một lần**, nên đây là bằng chứng rằng nó chạy đúng, không phải số đo tốc độ.

| Relay | Từ lúc mở lại tới khi đủ 3 máy | Từng máy tải thêm | SHA-256 |
|---|---:|---:|---|
| Nới giới hạn (`--source-join-limit 600`, như lúc demo) | 14 s | 20,6–20,7 MiB | 3/3 khớp |
| Mặc định (30 lượt vào room mỗi phút cho mỗi IP) | 50 s | 21,4 MiB | 3/3 khớp |

- Người mở lại chỉ upload 0,54–0,56 lần cỡ file, vì các máy đã chia nhau phần có sẵn.
- Ca thứ hai: hai máy nối lại sau 3 s, máy thứ ba bị relay giới hạn. Đây là trường hợp cả nhóm chung một IP và dùng relay công cộng.

### Tình huống khó, chỉ trên mô hình [M6]

10 người, 20 MB, 4 MiB/s:

| Tình huống | Kết quả |
|---|---|
| Một máy tải chậm (1 MB/s) | Máy đó 18,9 s; 9 máy còn lại 5,8 s |
| Một máy vào sau 8 s | Nhận đủ, người gửi không phải gửi thêm (vẫn 1,00 lần) |
| Một máy gửi chunk giả | 4,7–4,9 s, mọi người nhận đúng |
| Ba máy thoát sau 2 s | 7 máy còn lại xong sau 4,0–4,3 s |
| Origin thoát khi có người đầu tiên nhận đủ, trong nhóm có một máy chậm | Origin thoát sau 3,8–5,8 s; máy chậm xong ở giây 18,9; 10/10 đúng |
| Như trên, nhưng chỉ giữ 2 máy trực và tắt đột ngột 1 máy ở giây 10 | Origin thoát sau 5,8–6,2 s; máy chậm xong ở giây 18,9–19,0; 10/10 đúng |
| Tin "tôi có chunk" trễ 200 ms | 4,6 s |
| 30 người | 4,4 s |
| **Người nhận chỉ upload 1 MiB/s** | swarm 16,4 s · p2p 39,8 s · relay phát lại 3,8 s |

---

## 6. Khi nào swarm không giúp ích

| Trường hợp | Vì sao | Nên dùng |
|---|---|---|
| Chỉ 1 người nhận | Không có ai để chia sẻ | `croc send` |
| **Mọi máy chung một wifi, không giới hạn tốc độ** | Wifi là môi trường dùng chung: mỗi bản sao giữa hai máy đi máy → router → máy, tốn sóng hai lần, **bất kể ai gửi**. Tổng lượng dữ liệu trên sóng gần như không đổi. *(Lý thuyết, chưa đo; cần nhiều laptop, việc 6.4)* | Swarm vẫn chạy đúng nhưng có thể không nhanh hơn |
| Mọi người nhận upload rất yếu | Tổng upload cả nhóm nhỏ | Vẫn hơn gửi lần lượt, nhưng ít |
| Người gửi có người nhận cùng LAN, và chỉ **một** mạng khác | Người gửi vẫn upload một bản cho mỗi bên (M17). Từ hai mạng ngoài trở lên thì có lợi rõ | Swarm vẫn ít tốn hơn gửi từng người |
| File rất nhỏ | Thời gian bắt tay lớn hơn thời gian truyền | Bất kỳ |
| Không máy nào nối thẳng được với nhau, và relay cũng từ chối cho các máy nhận gặp nhau | Chỉ còn đường tới người gửi | Swarm vẫn chạy (đã có test), nhưng không nhanh hơn `par` |

**Có lợi rõ nhất khi:** các máy nối dây qua switch (mỗi cổng có băng thông riêng), hoặc người gửi có đường upload hẹp trong khi những người nhận ở cùng mạng nội bộ.

Khi demo trên wifi, dùng `--throttleUpload` để mô phỏng đường upload hẹp và **nói rõ là đang mô phỏng**.

---

## 7. Danh mục minh chứng

| Mã | Nội dung | Ở đâu | Cách kiểm tra lại |
|---|---|---|---|
| M1 | Room chỉ chứa hai kết nối | `src/tcp/tcp.go:56`, `:120`, `:640` | Đọc code |
| M2 | Người thứ hai dùng cùng mã bị từ chối | [ket-qua-bo-sung.txt](minh-chung/ket-qua-bo-sung.txt), [log-trich.txt](minh-chung/log-trich.txt) | `bo-sung.sh` |
| M3 | Lần đo đầu, khi chưa có swarm | [ket-qua-do.csv](minh-chung/ket-qua-do.csv), [ket-qua-bo-sung.txt](minh-chung/ket-qua-bo-sung.txt) | `bench.sh` |
| M4 | Log một lần chạy `p2p` thật | [log-trich.txt](minh-chung/log-trich.txt) | `bench.sh` |
| M5 | Mô hình, trường hợp thường | [mohinh.csv](minh-chung/mohinh.csv) | `mo-hinh/chay-tat-ca.sh` |
| M6 | Mô hình, tình huống khó | [mohinh-tinh-huong.csv](minh-chung/mohinh-tinh-huong.csv) | `mo-hinh/chay-tat-ca.sh` |
| M10 | Năm cách gửi, chương trình thật, cùng một bản build | [ket-qua-do-swarm.csv](minh-chung/ket-qua-do-swarm.csv) | `bench.sh` |
| M11 | Thoát sớm, tắt máy đột ngột, tải tiếp, gian lận, thư mục | [kich-ban-swarm.txt](minh-chung/kich-ban-swarm.txt) | `kich-ban-swarm.sh` |
| M12 | Không giới hạn tốc độ | [khong-gioi-han.csv](minh-chung/khong-gioi-han.csv) | `khong-gioi-han.sh` |
| M13 | Đo trên Windows | [ket-qua-windows.csv](minh-chung/ket-qua-windows.csv) | `do-windows.ps1` |
| M14 | Thư mục, thoát sớm, tải tiếp trên Windows | [kich-ban-windows.txt](minh-chung/kich-ban-windows.txt) | `kich-ban-windows.ps1` |
| M15 | Máy upload yếu, máy ở mạng khác nhau | [mang-yeu.csv](minh-chung/mang-yeu.csv) | `TestPerfUneven` trên commit `a21caed5` |
| M16 | Như M15, sau Phase 8 | [mang-yeu-sau-phase8.csv](minh-chung/mang-yeu-sau-phase8.csv), [ket-qua-windows-phase8.csv](minh-chung/ket-qua-windows-phase8.csv) | `TestPerfUneven`, xem [README](minh-chung/README.md) |
| M17 | Người nhận ở nhiều mạng, trước và sau Phase 9 | [nhieu-mang.csv](minh-chung/nhieu-mang.csv) | `TestPerfNetworks`, xem [README](minh-chung/README.md) |
| M18 | Mạng ảo có NAT, 5 ca, 3 chế độ | [ket-qua.csv](minh-chung/mang-ao/ket-qua.csv) | [mang-ao/README.md](minh-chung/mang-ao/README.md) |
| M19 | Chi phí của trang theo dõi; vì sao có lần chậm 30 s | [chi-phi-ui.csv](minh-chung/chi-phi-ui.csv), [luu-file-cham.txt](minh-chung/luu-file-cham.txt) | Chạy có và không có `--ui`, rồi `group report --replay` |
| M20 | Giết người gửi giữa chừng, mở lại nhóm bằng cùng mã | [mo-lai-nhom.txt](minh-chung/mo-lai-nhom.txt) | [mo-lai-nhom.sh](minh-chung/mo-lai-nhom.sh) |
| M9 | Code thật `src/swarm`, có mã hoá, chưa ghép `croc group` | [swarm-code.csv](minh-chung/swarm-code.csv) | `$env:SWARM_PERF = "1"; go test -run TestPerf -v ./src/swarm` |
| M7, M8 | Hai lỗi có sẵn L1, L2 (đã sửa) | [log-trich.txt](minh-chung/log-trich.txt) | Xem [kế hoạch](03-ke-hoach.md#lỗi-có-sẵn-cần-sửa) |

Điều kiện đo (trừ M13–M20): ngày 2026-12-23, một máy ảo Linux 2 nhân CPU, relay và mọi máy là các tiến trình trên cùng máy đó. croc build với thẻ `croc_no_tailcat`. `--throttleUpload 4M`.
