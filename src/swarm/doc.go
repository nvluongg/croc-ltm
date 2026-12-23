// Package swarm chia dữ liệu thành các chunk để nhiều máy cùng trao đổi: ai có
// chunk nào thì gửi được chunk đó ngay, không phải đợi nhận xong cả file.
//
// Package này không biết gì về `croc group`, relay hay PAKE. Phần ghép vào
// `croc group --mode swarm` nằm ở src/group (Phase 4).
//
// Các file:
//
//   - manifest.go: "bản kê" gồm danh sách file và SHA-256 của từng chunk.
//     Người gửi tạo ra, người nhận dùng để kiểm tra từng chunk.
//   - bitfield.go: mảng bit cho biết máy này đang có những chunk nào.
//   - store.go: đọc và ghi chunk trên ổ đĩa.
//   - resume.go: mở lại phần tải dở của lần chạy trước.
//   - picker.go: chọn xin chunk nào, từ ai (hiếm nhất trước).
//   - seeder.go: giúp origin chỉ phải gửi mỗi chunk khoảng một lần.
//   - keys.go, wire.go: khoá, bắt tay và khung tin mã hoá giữa hai máy.
//   - peer.go: một kết nối đang hoạt động.
//   - node.go: một máy trong swarm, ghép mọi phần trên lại. Bắt đầu đọc từ đây.
//
// Mọi file được xếp nối đuôi nhau thành MỘT dãy byte ảo rồi chia chunk trên dãy
// đó. Gửi một file chỉ là trường hợp danh sách có một phần tử:
//
//	file:   [ a.txt ][      anh/b.jpg      ][ c.pdf ]
//	chunk:  [   0   ][   1   ][   2   ][    3    ]
//
// Kế hoạch và thiết kế: docsQ/03-ke-hoach.md.
package swarm
