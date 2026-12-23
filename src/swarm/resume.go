package swarm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/schollz/croc/v11/src/receivefs"
)

// Tải tiếp phần còn thiếu.
//
// File "have" trong thư mục tạm lưu [mã manifest: 32 byte][bitfield]. Mỗi khi ghi
// xong một chunk thì ghi lại đúng một byte của bitfield.
//
// File này chỉ là GỢI Ý: máy có thể tắt giữa lúc đang ghi, nên khi mở lại, mọi
// chunk được đánh dấu đều phải băm lại. Vì vậy không cần đồng bộ (fsync) sau mỗi
// chunk, và một file "have" hỏng không bao giờ gây ra dữ liệu sai.

// ErrNoResume: không có phần tải dở nào dùng được cho manifest này.
var ErrNoResume = errors.New("không có phần tải dở phù hợp")

const idBytes = 32

func (s *Store) havePath() string { return path.Join(s.dir, haveName) }

func (s *Store) createHaveFile() error {
	id, err := hex.DecodeString(s.m.ID())
	if err != nil {
		return err
	}
	f, err := s.root.OpenFile(s.havePath(), os.O_RDWR|os.O_CREATE|os.O_TRUNC, partPerm)
	if err != nil {
		return err
	}
	if _, err := f.WriteAt(append(id, s.have.bits...), 0); err != nil {
		f.Close()
		return err
	}
	s.haveFile = f
	return nil
}

// saveHave ghi byte chứa bit i xuống ổ đĩa. Người gọi đang giữ s.mu.
func (s *Store) saveHave(i int) error {
	if s.haveFile == nil {
		return nil
	}
	_, err := s.haveFile.WriteAt(s.have.bits[i/8:i/8+1], int64(idBytes+i/8))
	if err != nil {
		return fmt.Errorf("lưu tiến độ: %w", err)
	}
	return nil
}

// ResumeStore mở lại phần tải dở trong dir nếu nó thuộc đúng manifest m, và băm
// lại từng chunk đã đánh dấu; chunk sai thì coi như chưa có. Không có gì để
// dùng lại thì trả về ErrNoResume; khi đó hãy gọi CreateStore.
func ResumeStore(ctx context.Context, root *receivefs.Root, dir string, m *Manifest) (*Store, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	s := newReceiveStore(root, dir, m)
	marked, err := s.readHaveFile()
	if err != nil {
		return nil, err
	}
	if err := s.prepareParts(); err != nil {
		return nil, err
	}
	var buffer []byte
	for i := range m.ChunkCount() {
		if !marked.Has(i) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, s.pool.closeAll())
		}
		if buffer, err = s.readRaw(i, buffer); err != nil {
			return nil, errors.Join(err, s.pool.closeAll())
		}
		if m.Check(i, buffer) {
			s.have.Set(i)
		}
	}
	if err := s.createHaveFile(); err != nil {
		return nil, errors.Join(err, s.pool.closeAll())
	}
	return s, nil
}

func (s *Store) readHaveFile() (*Bitfield, error) {
	f, err := s.root.Open(s.havePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoResume
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	want := idBytes + len(s.have.bits)
	data, err := io.ReadAll(io.LimitReader(f, int64(want)+1))
	if err != nil {
		return nil, err
	}
	if len(data) != want || hex.EncodeToString(data[:idBytes]) != s.m.ID() {
		return nil, ErrNoResume
	}
	marked, err := ParseBitfield(data[idBytes:], s.m.ChunkCount())
	if err != nil {
		return nil, ErrNoResume
	}
	return marked, nil
}
