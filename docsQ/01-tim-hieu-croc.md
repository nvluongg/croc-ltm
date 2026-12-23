# 01. Tìm hiểu croc

> **Phiên bản được mô tả:** croc gốc 11.7.5, đọc trên nhánh `feat/swarm` (commit `88fe70a4`).
> Số dòng dạng `file.go:123` tính theo commit đó. Code sửa thêm thì số dòng sẽ lệch; khi ấy hãy tìm theo **tên hàm**.
> Tài liệu này chỉ nói về croc gốc. Phần nhóm đã thêm (`croc group`) và phần đề xuất (swarm) nằm ở [02-so-sanh.md](02-so-sanh.md).

## Mục lục

1. [croc là gì](#1-croc-là-gì)
2. [Dùng để làm gì, dùng như thế nào](#2-dùng-để-làm-gì-dùng-như-thế-nào)
3. [Kiến trúc tổng thể](#3-kiến-trúc-tổng-thể)
4. [Một lần gửi file diễn ra thế nào](#4-một-lần-gửi-file-diễn-ra-thế-nào)
5. [Relay hoạt động ra sao](#5-relay-hoạt-động-ra-sao)
6. [Mã croc và bảo mật](#6-mã-croc-và-bảo-mật)
7. [Dữ liệu được cắt, nén, gửi và resume thế nào](#7-dữ-liệu-được-cắt-nén-gửi-và-resume-thế-nào)
8. [Ba đường đi của dữ liệu](#8-ba-đường-đi-của-dữ-liệu)
9. [Các chế độ khác: store và ssh](#9-các-chế-độ-khác-store-và-ssh)
10. [Bản đồ mã nguồn](#10-bản-đồ-mã-nguồn)
11. [Giới hạn của croc](#11-giới-hạn-của-croc)
12. [Từ điển thuật ngữ](#12-từ-điển-thuật-ngữ)
13. [Tự kiểm tra](#13-tự-kiểm-tra)

---

## 1. croc là gì

croc là chương trình dòng lệnh **gửi file giữa hai máy tính bất kỳ**, viết bằng Go, giấy phép MIT, tác giả Zack Scholl (`schollz`).

Người gửi chạy một lệnh và nhận được một **mã ngắn**. Người nhận gõ mã đó là nhận được file. Không cần tài khoản, không cần mở cổng trên router, không cần biết địa chỉ IP của nhau.

Theo README, croc gộp các điểm sau vào một công cụ:

- Hai máy bất kỳ gửi được cho nhau, ưu tiên đi trực tiếp, không được thì qua relay.
- Mã hoá đầu-cuối: chỉ hai máy ở hai đầu đọc được nội dung.
- Chạy trên Windows, Linux, macOS và trình duyệt.
- Gửi nhiều file, cả thư mục; đứt giữa chừng thì gửi tiếp được.
- Ưu tiên IPv6, có dự phòng IPv4; dùng được qua proxy.

**So với cách gửi quen thuộc:**

| Cách gửi | File nằm ở đâu | Ai đọc được nội dung | Hai bên phải cùng online? |
|---|---|---|---|
| Google Drive, email | Trên máy chủ, lâu dài | Nhà cung cấp dịch vụ có thể | Không |
| **croc** | Chỉ ở hai máy | Chỉ hai máy | **Có** |

Đó là bản chất của croc: **một phiên truyền trực tiếp, ngắn hạn, giữa hai người đang online**. Khi cải tiến croc, nên giữ bản chất này.

## 2. Dùng để làm gì, dùng như thế nào

### Các lệnh chính

| Lệnh | Việc | Khai báo ở |
|---|---|---|
| `croc send <file>` | Gửi file hoặc thư mục | `src/cli/cli.go:114` |
| `croc` (rồi nhập mã) | Nhận file | `src/cli/cli.go` |
| `croc relay` | Tự chạy máy chủ relay | `src/cli/cli.go:186` |
| `croc store <file>` | Gửi lên kho tạm để người khác tải sau | `src/cli/cli.go:142` |
| `croc ssh` | Chia sẻ một cửa sổ dòng lệnh | `src/cli/cli.go:156` |

### Ví dụ (PowerShell)

Người gửi:
```powershell
croc send bai-tap.zip
# croc in ra mã, ví dụ: amber-bridge-canyon
```

Người nhận:
```powershell
croc amber-bridge-canyon
```

> Trên Linux/macOS, người nhận dùng `CROC_SECRET=amber-bridge-canyon croc`. Lý do: tham số dòng lệnh hiện trong danh sách tiến trình, người dùng khác trên cùng máy có thể nhìn thấy mã.

### Các cờ hay dùng

| Cờ | Ý nghĩa |
|---|---|
| `--relay 192.168.1.10:9009` | Dùng relay của mình thay cho relay công cộng |
| `--throttleUpload 500k` | Giới hạn tốc độ gửi |
| `--local` | Chỉ gửi trong mạng nội bộ |
| `--confirm` | Hai bên so hai từ xác nhận trước khi gửi (SAS) |
| `--yes`, `--overwrite` | Tự đồng ý, tự ghi đè |
| `--transport auto\|derp\|relay` | Chọn đường đi của dữ liệu (cờ của `send`) |

### Dùng khi nào

- Gửi file lớn cho bạn bè mà không muốn tải lên mạng.
- Chuyển file giữa hai máy khác hệ điều hành trong cùng wifi.
- Lấy file từ một máy chủ không mở cổng vào.

## 3. Kiến trúc tổng thể

### Ba vai

```
   ┌────────────┐      kết nối ra       ┌─────────────┐      kết nối ra      ┌────────────┐
   │ NGƯỜI GỬI  │ ────────────────────► │    RELAY    │ ◄─────────────────── │ NGƯỜI NHẬN │
   │ croc send  │                       │ ghép đôi +  │                      │    croc    │
   └─────┬──────┘                       │  chép byte  │                      └──────┬─────┘
         │                              └─────────────┘                             │
         └───────────────── đường trực tiếp nếu nối được (LAN, Tailcat) ────────────┘
```

- **Người gửi** có file, sinh mã, và tự chạy thêm một relay nhỏ trên máy mình (*local relay*).
- **Người nhận** có mã.
- **Relay** là máy có địa chỉ công khai mà cả hai cùng nối **ra** được. Nhờ vậy không ai phải mở cổng vào.

### Hai loại kênh

| Kênh | Số lượng | Chở gì |
|---|---|---|
| **Điều khiển** | 1 (cổng 9009) | Bắt tay, danh sách file, yêu cầu chunk, báo xong |
| **Dữ liệu** | Mặc định 4 (cổng 9010–9013) | Các chunk của file, đã mã hoá |

Mỗi kênh dữ liệu là một kết nối TCP riêng và vào **một room riêng** trên relay, tên là `<room>-0`, `<room>-1`… (`openRelayDataChannels`, `src/croc/croc.go:3077`). Dùng nhiều kết nối thường tận dụng băng thông tốt hơn khi đường truyền có độ trễ lớn hoặc mất gói.

### Các lớp

```
 ┌──────────────────────────────────────────────────────────────┐
 │ src/cli          đọc lệnh, cờ                                │
 ├──────────────────────────────────────────────────────────────┤
 │ src/croc         điều khiển cả phiên truyền (máy trạng thái) │
 ├───────────────┬───────────────┬───────────────┬──────────────┤
 │ src/message   │ src/pakekey   │ src/compress  │ src/crypt    │
 │ tin điều khiển│ sinh khoá     │ nén           │ mã hoá       │
 ├───────────────┴───────────────┴───────────────┴──────────────┤
 │ src/comm         đóng khung tin trên TCP                     │
 ├──────────────────────────────────────────────────────────────┤
 │ src/tcp (relay) │ local relay │ src/tailcattransport         │
 └──────────────────────────────────────────────────────────────┘
```

### Khung tin trên TCP

TCP là dòng byte liên tục, không có ranh giới giữa các tin. croc tự đóng khung (`writeWithLimit`, `src/comm/comm.go:204`):

```
┌──────────┬─────────────────────────────┬─────────────────┐
│ "croc"   │ độ dài (4 byte, little-endian) │ nội dung      │
│ 4 byte   │                             │ tối đa 64 MiB   │
└──────────┴─────────────────────────────┴─────────────────┘
```

Bên nhận đọc đúng 8 byte đầu, kiểm tra chữ `croc`, rồi đọc đúng số byte đã ghi.

## 4. Một lần gửi file diễn ra thế nào

```
 NGƯỜI GỬI                          RELAY                         NGƯỜI NHẬN
     │ 1. vào room R                  │                                │
     ├───────────────────────────────►│                                │
     │                                │◄───────────────────────────────┤ 2. vào room R
     │                    relay nối thẳng hai kết nối (pipe)           │
     │◄═══════════════ 3. thử tìm đường LAN (hỏi IP nội bộ) ══════════►│
     │◄═══════════════ 4. PAKE + xác nhận khoá ═══════════════════════►│
     │                    từ đây mọi tin đều mã hoá                    │
     ├──────────────── 5. danh sách file ─────────────────────────────►│ hỏi "nhận không?"
     │◄═══════════════ 6. mở các kênh dữ liệu ════════════════════════►│
     │◄─────────────── 7. "tôi cần những chunk này" ───────────────────┤
     ├════════════════ 8. các chunk (4 kênh song song) ═══════════════►│ ghi vào file
     │◄─────────────── 9. xong file này, tới file kế / kết thúc ───────┤ kiểm tra hash
```

| Bước | Hàm | Vị trí |
|---|---|---|
| Khởi động gửi | `Client.Send` | `src/croc/croc.go:1950` |
| Khởi động nhận | `Client.Receive` | `src/croc/croc.go:2219` |
| Vòng lặp chính của cả hai phía | `Client.transfer` | `src/croc/croc.go:2377` |
| Xử lý từng tin | `processMessage` | `src/croc/croc.go:3210` |
| 4. Bắt tay PAKE | `processMessagePake`, `processMessagePakeConfirm` | `src/croc/croc.go:2896`, `:3020` |
| 5. Gửi danh sách file | `updateIfSenderChannelSecured` | `src/croc/croc.go:3375` |
| 6. Mở kênh dữ liệu | `openRelayDataChannels` | `src/croc/croc.go:3077` |
| 7. Báo chunk còn thiếu | `recipientInitializeFile`, `recipientGetFileReady` | `src/croc/croc.go:3429`, `:3498` |
| 8. Gửi / nhận chunk | `sendData`, `receiveData` | `src/croc/croc.go:4029`, `:3837` |
| Mất mạng thì nối lại | `transferWithReconnect` | `src/croc/croc.go:898` |

**Điểm đáng chú ý:** ở bước 7, **người nhận** nói mình thiếu gì (`RemoteFileRequest`, `src/croc/croc.go:413`). Người gửi chỉ đáp ứng. Nhờ vậy resume chỉ đơn giản là "xin ít chunk hơn".

## 5. Relay hoạt động ra sao

Relay nằm ở `src/tcp/tcp.go`. Toàn bộ trạng thái của một room (`:56`):

```go
type roomInfo struct {
    first             *comm.Comm   // người vào trước
    second            *comm.Comm   // người vào sau
    opened            time.Time
    full              bool
    firstConfirmation chan error
}
```

Trình tự:

1. Máy khách nối tới, chứng minh biết **mật khẩu relay** (`clientHandshake`, `:443`). Mật khẩu này chỉ để hạn chế ai được dùng relay, không bảo vệ nội dung file.
2. Máy khách nói tên room. `admitToRoom` (`:120`) xử lý:
   - Room chưa có → tạo mới, người này là `first`, ngồi chờ.
   - Room có một người → người này là `second`, room chuyển thành `full`.
   - Room đã `full` → trả lời `room full` (`:640`).
3. Đủ hai người thì `pipeWithProtocol` (`:804`) chạy hai vòng `io.Copy`, mỗi vòng chép một chiều.
4. Một bên ngắt thì room bị xoá.

**Relay không lưu file, không giải mã được và không biết nội dung.** Nó chỉ thấy tên room (đã băm), địa chỉ IP, thời điểm và số byte.

Giới hạn mặc định chống lạm dụng (`src/tcp/defaults.go`):

| Giới hạn | Mặc định |
|---|---|
| Số lần vào room mỗi IP | 30 lần/phút |
| Số lần vào mỗi room | 30 lần/phút |
| Số room đang chờ trên một cổng | 128 |
| Thời gian sống của room | 3 giờ |

## 6. Mã croc và bảo mật

### Mã được tách làm hai

Với mã ba từ `amber-bridge-canyon` (`codephrase.Parse`, `src/codephrase/codephrase.go:276`):

| Phần | Dùng làm gì | Relay có biết không |
|---|---|---|
| `amber` | Tên room = SHA-256(`"amber" + "croc"`) | Thấy bản băm |
| `bridge-canyon` | Mật khẩu PAKE | **Không bao giờ** |

Tách như vậy vì relay nhìn thấy tên room. Nếu băm cả mã làm tên room, chủ relay có thể thử lần lượt mọi mã trên máy mình cho tới khi khớp, rồi biết luôn mật khẩu.

### PAKE là gì

**PAKE** (Password-Authenticated Key Exchange) cho phép hai bên cùng biết một mật khẩu **ngắn** tạo ra một khoá **mạnh**, mà không gửi mật khẩu đi.

- Người nghe lén toàn bộ cuộc trao đổi cũng **không dò được mật khẩu trên máy mình**.
- Muốn đoán, kẻ tấn công phải kết nối thật. **Mỗi lần kết nối chỉ thử được một mật khẩu**, đoán sai là phiên hỏng.

Đó là lý do một mã chỉ ba từ vẫn dùng được. Hai từ sau có 7223² ≈ 52 triệu khả năng.

croc 11 mặc định `--pake auto`: hai máy cùng hỗ trợ thì dùng bản lai hậu lượng tử (P-384 + ML-KEM-1024), không thì dùng SPAKE2 trên P-384. README ghi rõ bản hậu lượng tử còn **thử nghiệm và chưa được kiểm định độc lập**.

### Sau PAKE

1. Từ khoá chung, HKDF-SHA256 sinh ra khoá mã hoá và hai thẻ xác nhận (`Derive`, `src/pakekey/pakekey.go:107`).
2. Hai bên trao thẻ xác nhận. Thẻ sai nghĩa là sai mã hoặc có kẻ đứng giữa.
3. Mọi tin và chunk sau đó mã hoá bằng **AES-256-GCM** với nonce ngẫu nhiên (`src/crypt/crypt.go`). GCM vừa giấu nội dung vừa phát hiện sửa đổi.

### Ai làm được gì

| Kẻ tấn công | Đọc được file? | Làm được gì |
|---|---|---|
| Người nghe lén mạng | Không | Thấy IP, thời điểm, dung lượng |
| Chủ relay | Không | Như trên; có thể ngắt kết nối |
| Người có mã, vào trước người nhận thật | **Có** | Nhận file thay. Vì vậy phải giữ kín mã |

### Hash của file

croc còn băm cả file để biết file đích đã có sẵn hay chưa và đã nhận đúng chưa. Mặc định là `xxhash` (`src/cli/cli.go:123`). xxhash rất nhanh nhưng **không phải hàm băm mật mã**: nó bắt lỗi ngẫu nhiên, không chống được người cố ý tạo dữ liệu giả. Với croc 1-1 điều này chấp nhận được, vì người gửi duy nhất chính là người mình tin và AES-GCM đã chống kẻ ngoài. Khi có nhiều người chuyển tiếp thì không còn đủ (xem [02-so-sanh.md](02-so-sanh.md)).

## 7. Dữ liệu được cắt, nén, gửi và resume thế nào

- **Cỡ chunk:** 32 KiB = `TCP_BUFFER_SIZE / 2` (`src/models/constants.go:16`).
- **Chia việc:** các kênh dữ liệu cùng lấy chunk từ một hàng đợi chung, `requestedChunkQueue` (`src/croc/chunk_queue.go`). Kênh nào nhanh thì lấy nhiều hơn.
- **Mỗi chunk trên đường truyền:**

```
[vị trí trong file: 8 byte] [dữ liệu: ≤ 32 KiB]
        │  nén (nếu có lợi)
        ▼
   DEFLATE, chỉ dùng Huffman
        │  mã hoá
        ▼
[nonce: 12 byte] [dữ liệu đã mã hoá] [thẻ xác thực: 16 byte]
        │  đóng khung
        ▼
["croc"] [độ dài] [...]
```

- **Vì chunk có ghi vị trí**, chúng tới theo thứ tự nào cũng ghi đúng chỗ.
- **Nén có chọn lọc:** croc nén thử một mẫu nhỏ trước. File đã nén sẵn (video, zip) thì bỏ qua (`shouldCompressFile`).

### Resume

1. Người nhận tạo file đủ kích thước, ban đầu toàn byte 0.
2. Đứt giữa chừng rồi chạy lại: croc quét file, **chunk nào toàn byte 0 thì coi là chưa nhận** (`MissingChunksFile`, `src/utils/utils.go:463`).
3. Chỉ xin lại các chunk đó.

Cách này đơn giản và không cần file phụ. Nhược điểm: nó không phân biệt được chunk đã nhận đúng với chunk chứa dữ liệu cũ hoặc hỏng; croc dựa vào hash cả file để phát hiện sau cùng.

Nếu mất mạng trong lúc đang chạy, croc tự nối lại tối đa **10 lần** (`src/croc/croc.go:79`), qua một room mới có tên ngẫu nhiên đã hẹn trước (`NextReconnectRoom`, `:3411`).

## 8. Ba đường đi của dữ liệu

| Đường | Khi nào dùng | Dữ liệu đi qua đâu |
|---|---|---|
| **LAN** | Hai máy nối thẳng được với nhau | Thẳng tới *local relay* của người gửi |
| **Tailcat** | `auto` và tổng dữ liệu từ 128 MiB (`src/croc/tailcat_negotiation.go:27`), hoặc `--transport derp` | WireGuard trong tiến trình; đục lỗ NAT để đi thẳng, không được thì qua máy chủ DERP của Tailscale |
| **Relay croc** | Còn lại | Qua relay |

**Người nhận tìm đường LAN bằng hai cách:**
1. Nghe gói UDP multicast `239.255.255.250` do người gửi phát (`broadcastOnLocalNetwork`, `src/croc/croc.go:1575`).
2. Hỏi người gửi danh sách IP nội bộ qua relay, sau một lượt PAKE riêng, rồi thử nối.

> Kiến thức mạng liên quan: **NAT** khiến máy ở nhà không nhận được kết nối từ ngoài vào. Relay giải quyết bằng cách cho cả hai cùng nối ra. "Đục lỗ NAT" là cho hai máy cùng gửi gói ra đúng lúc, để router của mỗi bên mở đường cho gói trả lời.

## 9. Các chế độ khác: store và ssh

**`croc store`** là chế độ không đồng bộ: người gửi tải bản mã hoá lên máy chủ `croc-web`, rồi gửi link cho người nhận tải sau. Có giới hạn số lượt tải và hạn dùng. Khoá nằm trong phần `#...` của link nên không gửi tới máy chủ. Các lượt tải diễn ra **lần lượt**: khi một người đang tải, người khác nhận lỗi "already claimed" (`src/store/service.go:1122`). Chi tiết: [STORED_TRANSFERS.md](../src/docs/STORED_TRANSFERS.md).

**`croc ssh`** chia sẻ một cửa sổ dòng lệnh cho người khác qua mã mời sáu từ. Đây là ví dụ có sẵn về việc croc phục vụ **nhiều người cùng lúc**, dù không phải để gửi file.

## 10. Bản đồ mã nguồn

| Thư mục | Vai trò | Nên đọc |
|---|---|---|
| `main.go` → `src/cli` | Điểm vào, lệnh, cờ | Lần 1 |
| `src/comm` | Đóng khung tin trên TCP | Lần 1 (ngắn, dễ) |
| `src/tcp` | Relay | Lần 1 |
| `src/message` | Các loại tin điều khiển | Lần 2 |
| `src/croc/croc.go` | Lõi: khoảng 4.200 dòng | Lần 2, đọc theo bảng ở mục 4 |
| `src/croc/chunk_queue.go` | Chia chunk cho các kênh | Lần 2 |
| `src/codephrase` | Sinh và tách mã | Lần 2 |
| `src/pakekey`, `src/crypt` | Khoá và mã hoá | Lần 3 |
| `src/croc/relay_dial.go`, `receiver_probe.go` | Tìm đường LAN | Lần 3 |
| `src/tailcattransport`, `internal/tailcat` | Đường Tailcat | Khi cần |
| `src/store*`, `src/sshshare`, `web/` | Store, ssh, giao diện web | Khi cần |

**Cách đọc `croc.go` đỡ ngợp:** mở `transfer` (vòng lặp), rồi `processMessage` (mỗi `case` là một loại tin), rồi lần theo từng tin theo thứ tự ở mục 4.

## 11. Giới hạn của croc

| Giới hạn | Bằng chứng | Hệ quả |
|---|---|---|
| **Một phiên chỉ có hai người** | `roomInfo` chỉ có `first` và `second` | Gửi cho N người phải gửi N lần |
| Người gửi là nguồn duy nhất | `Client` chỉ giữ một khoá, một bộ kết nối | Upload của người gửi là nút thắt |
| Người đã nhận không giúp được gì | Nhận xong là thoát | Lãng phí băng thông của người nhận |
| Cả hai phải online | Bản chất của phiên trực tiếp | Muốn gửi sau thì dùng `store` |
| Kiểm tra toàn vẹn theo cả file | xxhash cả file; resume dựa vào byte 0 | Không biết chunk nào sai |

Ba dòng đầu là lý do của đề tài cải tiến.

## 12. Từ điển thuật ngữ

| Từ | Nghĩa |
|---|---|
| **Relay** | Máy trung gian ghép đôi hai kết nối và chép byte |
| **Room** | Chỗ hẹn trên relay, chứa đúng hai kết nối |
| **Local relay** | Relay nhỏ chạy ngay trên máy người gửi, dùng cho LAN |
| **PAKE** | Tạo khoá mạnh từ mật khẩu ngắn, không lộ mật khẩu |
| **Mã hoá đầu-cuối** | Chỉ hai máy ở hai đầu giải mã được |
| **AEAD / AES-GCM** | Mã hoá kèm phát hiện sửa đổi |
| **Nonce** | Số chỉ dùng một lần cho mỗi lần mã hoá |
| **HKDF** | Hàm sinh nhiều khoá con từ một khoá gốc |
| **SAS** | Hai từ hai bên đọc cho nhau để chắc chắn không có kẻ đứng giữa |
| **Chunk** | Một mảnh nhỏ của file |
| **NAT** | Nhiều máy dùng chung một IP công cộng |
| **DERP** | Máy chủ chuyển tiếp của Tailscale |
| **Multicast** | Gửi một gói tới nhiều máy trong LAN |

## 13. Tự kiểm tra

Trả lời được các câu này là đã nắm croc. Đáp án nằm ở mục ghi trong ngoặc.

1. Vì sao hai máy sau NAT vẫn gửi được cho nhau? (3, 5)
2. Relay có đọc được file không? Nó biết những gì? (5, 6)
3. Vì sao mã ba từ là đủ, trong khi mật khẩu ba từ cho một file zip thì không? (6)
4. Vì sao không dùng cả mã để làm tên room? (6)
5. TCP đã đảm bảo thứ tự, vậy sao mỗi chunk vẫn phải ghi vị trí? (3, 7)
6. Đứt mạng ở 60 % thì croc biết phải gửi tiếp phần nào bằng cách nào? (7)
7. Người thứ ba nhập cùng một mã thì chuyện gì xảy ra? (5)
8. xxhash khác SHA-256 ở điểm nào, và khi nào điều đó thành vấn đề? (6)
