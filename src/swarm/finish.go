package swarm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
)

// Finish kiểm tra SHA-256 của từng file rồi chuyển chúng ra thư mục nhận với
// đúng tên, quyền và thời gian sửa. Sau đó xoá thư mục tạm.
//
// overwrite = false: nếu bất kỳ file nào đã tồn tại thì trả về ErrExists và
// chưa chuyển file nào. Gọi lại Finish sau khi hỏng giữa chừng thì làm tiếp.
//
// ReadChunk vẫn dùng được trong và sau Finish, nên máy này tiếp tục gửi chunk
// cho máy khác.
func (s *Store) Finish(ctx context.Context, overwrite bool) error {
	if s.root == nil {
		return errors.New("chỉ người nhận mới gọi Finish")
	}
	if !s.Have().Full() {
		return ErrIncomplete
	}
	for i := range s.m.Files {
		if err := s.checkFile(ctx, i); err != nil {
			return err
		}
	}
	if !overwrite {
		for i, entry := range s.m.Files {
			if _, err := s.root.Lstat(entry.Path); err == nil && !s.isMoved(i) {
				return fmt.Errorf("%w: %s", ErrExists, entry.Path)
			}
		}
	}
	for i := range s.m.Files {
		if err := s.clearSparse(i); err != nil {
			return err
		}
	}
	for _, dir := range s.m.EmptyDirs {
		if err := s.root.MkdirAll(dir, dirPerm); err != nil {
			return err
		}
	}
	for i := range s.m.Files {
		if err := s.publish(i, overwrite); err != nil {
			return fmt.Errorf("lưu %s: %w", s.m.Files[i].Path, err)
		}
	}
	if err := s.closeHave(); err != nil {
		return err
	}
	return s.root.RemoveAll(s.dir)
}

func (s *Store) isMoved(i int) bool {
	s.moving.RLock()
	defer s.moving.RUnlock()
	return s.moved[i]
}

// checkFile băm lại cả file i. Từng chunk đã đúng thì cả file phải đúng; sai ở
// đây nghĩa là ổ đĩa hỏng, hoặc manifest tự mâu thuẫn.
func (s *Store) checkFile(ctx context.Context, i int) error {
	s.moving.RLock()
	defer s.moving.RUnlock()
	return s.withFile(i, func(f *os.File) error {
		h := sha256.New()
		size := s.m.Files[i].Size
		if _, err := io.Copy(h, &contextReader{ctx, io.NewSectionReader(f, 0, size)}); err != nil {
			return err
		}
		if !bytes.Equal(h.Sum(nil), s.m.Files[i].SHA256) {
			return fmt.Errorf("%w: SHA-256 của %s không khớp", ErrDiskChanged, s.m.Files[i].Path)
		}
		return nil
	})
}

// clearSparse bỏ dấu sparse, vì vài chương trình không nhận file sparse. Windows
// ghi hết dữ liệu xuống ổ trong lúc này nên có thể lâu; vì vậy làm riêng, không
// làm trong publish, để máy khác vẫn lấy được chunk.
func (s *Store) clearSparse(i int) error {
	s.moving.RLock()
	defer s.moving.RUnlock()
	if s.moved[i] || s.m.Files[i].Size < sparseFrom {
		return nil
	}
	return s.withFile(i, func(f *os.File) error { setSparse(f, false); return nil })
}

// contextReader dừng việc đọc khi ctx bị huỷ.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// publish chuyển file i ra vị trí cuối cùng.
func (s *Store) publish(i int, overwrite bool) error {
	s.moving.Lock()
	defer s.moving.Unlock()
	if s.moved[i] {
		return nil
	}
	entry := s.m.Files[i]
	if dir := path.Dir(entry.Path); dir != "." {
		if err := s.root.MkdirAll(dir, dirPerm); err != nil {
			return err
		}
	}
	// Quyền phải đặt khi file còn mở; thời gian sửa đặt sau khi đã đóng, vì đóng
	// file có thể làm nó đổi. Luôn giữ quyền đọc và ghi của chủ file: file chỉ
	// đọc thì lần nhận sau không ghi đè được trên Windows.
	mode := fs.FileMode(entry.Mode).Perm() | 0o600
	if err := s.withFile(i, func(f *os.File) error { return f.Chmod(mode) }); err != nil {
		return err
	}
	if err := s.pool.drop(i); err != nil {
		return err
	}
	part := s.partPath(i)
	if err := s.root.Chtimes(part, entry.ModTime, entry.ModTime); err != nil {
		return err
	}
	move := s.root.PublishNew // không bao giờ ghi đè, kể cả khi file vừa xuất hiện
	if overwrite {
		move = s.root.Rename
	}
	if err := move(part, entry.Path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			err = fmt.Errorf("%w: %w", ErrExists, err)
		}
		return err
	}
	s.moved[i] = true
	return nil
}
