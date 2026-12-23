# Mạng ảo

Chạy chương trình `croc group` thật trên một mạng giả lập **trong một container Docker**. Mỗi máy là một *network namespace*: có card mạng, địa chỉ IP và bảng định tuyến riêng. Mỗi mạng LAN có một router NAT thật, nên hai máy ở hai LAN không nối thẳng với nhau được, giống ngoài đời.

Tốc độ, độ trễ và tỉ lệ mất gói được đặt ở card mạng bằng `tc`, **không** dùng `--throttleUpload`.

| Ca | Mạng |
|---|---|
| `deu` | 1 người gửi, 4 người nhận, cùng LAN, mỗi máy upload 32 Mbit/s (4 MB/s) |
| `yeu` | Như trên, 6 người nhận, trong đó 2 máy chỉ upload 2 Mbit/s |
| `4mang` | Người gửi và 4 người nhận ở **5 mạng khác nhau**, sau NAT, trễ 10 ms mỗi chiều |
| `tre` | Như `deu`, thêm trễ 50 ms mỗi chiều và mất 1 % gói |
| `rut` | Như `deu`, nhưng rút mạng máy `m1` sau 2 giây; tính giờ tới khi 3 máy còn lại xong |

Chạy từ thư mục gốc của repo, cần Docker:

```powershell
docker build -f docsQ/minh-chung/mang-ao/Dockerfile -t croc-mang-ao .
docker run --rm --cap-add NET_ADMIN --cap-add SYS_ADMIN --security-opt apparmor=unconfined --security-opt seccomp=unconfined croc-mang-ao yeu swarm 3
```

Tham số: tên ca, chế độ (`seq`, `par`, `p2p`, `swarm`), số lần. Thêm `-e DEBUG=1` để xem màn hình từng máy.

**Lưu ý khi đo:** đừng chạy quá 3 container cùng lúc. Lần đầu chạy 9 container một lượt và ca `deu` nhảy từ 6 s lên 12 s, nên đã bỏ loạt số đó.

**Không dùng để kết luận về wifi**: ở đây mỗi máy có đường truyền riêng, như nối dây qua switch. Trên wifi, mọi máy chia nhau cùng một sóng.
