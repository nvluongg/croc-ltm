package swarm

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// setSparse bật hoặc tắt dấu "sparse" của một file.
//
// Chunk tới theo thứ tự ngẫu nhiên. Với file thường, ghi một chunk ở gần cuối
// buộc NTFS ghi số 0 xuống ổ cho MỌI phần ở trước, và lệnh ghi phải đứng chờ. Ổ
// chậm thì một chunk có thể chờ hàng chục giây, làm cả nhóm chờ theo. File sparse
// không cần bước đó.
//
// Chỉ để chạy nhanh hơn, nên bỏ qua lỗi: ổ FAT32 và exFAT không có file sparse.
func setSparse(f *os.File, on bool) {
	raw, err := f.SyscallConn()
	if err != nil {
		return
	}
	var set byte // FILE_SET_SPARSE_BUFFER
	if on {
		set = 1
	}
	_ = raw.Control(func(fd uintptr) {
		var returned uint32
		_ = windows.DeviceIoControl(windows.Handle(fd), windows.FSCTL_SET_SPARSE, &set, uint32(unsafe.Sizeof(set)), nil, 0, &returned, nil)
	})
}
