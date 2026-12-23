package swarm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// startPartial nhận một nửa số chunk rồi đóng, giống như chương trình bị tắt.
func startPartial(t *testing.T) (files []testFile, m *Manifest, origin *Store, dir string, half []int) {
	t.Helper()
	files = folder()
	m, src := buildManifest(t, files, "trong")
	origin = openSource(t, src, m)
	root := openRoot(t)
	s := createStore(t, root, m)
	half = allChunks(m)[:m.ChunkCount()/2]
	copyChunks(t, origin, s, half)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return files, m, origin, root.Name(), half
}

func missing(s *Store) []int {
	var chunks []int
	have := s.Have()
	for i := range have.Len() {
		if !have.Has(i) {
			chunks = append(chunks, i)
		}
	}
	return chunks
}

func TestResumeKeepsFinishedChunks(t *testing.T) {
	files, _, _, dir, half := startPartial(t)
	root := openRootAt(t, dir)

	// Người gửi khác, thứ tự file khác, nhưng cùng nội dung.
	slices.Reverse(files)
	m, src := buildManifest(t, files, "trong")
	s, err := ResumeStore(context.Background(), root, testDir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Have().Count() != len(half) {
		t.Fatalf("giữ lại %d chunk, mong đợi %d", s.Have().Count(), len(half))
	}
	copyChunks(t, openSource(t, src, m), s, missing(s))
	if err := s.Finish(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	checkReceived(t, root, files)
}

func TestResumeDropsDamagedChunks(t *testing.T) {
	_, m, _, dir, half := startPartial(t)
	// Làm hỏng 1 byte trong một chunk đã nhận.
	span := m.Spans(half[0])[0]
	f, err := os.OpenFile(filepath.Join(dir, testDir, itoa(span.File)+".part"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	_, readErr := f.ReadAt(b[:], span.Offset)
	b[0] ^= 1
	_, writeErr := f.WriteAt(b[:], span.Offset)
	if err := errors.Join(readErr, writeErr, f.Close()); err != nil {
		t.Fatal(err)
	}
	s, err := ResumeStore(context.Background(), openRootAt(t, dir), testDir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Has(half[0]) || s.Have().Count() != len(half)-1 {
		t.Errorf("còn %d chunk, mong đợi %d", s.Have().Count(), len(half)-1)
	}
}

// Mất hẳn một file tạm: các chunk của nó phải tải lại, phần khác vẫn giữ.
func TestResumeAfterLosingPartFile(t *testing.T) {
	files, m, origin, dir, _ := startPartial(t)
	if err := os.Remove(filepath.Join(dir, testDir, "0.part")); err != nil {
		t.Fatal(err)
	}
	root := openRootAt(t, dir)
	s, err := ResumeStore(context.Background(), root, testDir, m)
	if err != nil {
		t.Fatal(err)
	}
	copyChunks(t, origin, s, missing(s))
	if err := s.Finish(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	checkReceived(t, root, files)
}

func TestResumeRefusesOtherData(t *testing.T) {
	ctx := context.Background()
	_, m, _, dir, _ := startPartial(t)
	root := openRootAt(t, dir)
	other, _ := buildManifest(t, []testFile{{"khac.bin", randomBytes(9, 10)}})
	if _, err := ResumeStore(ctx, root, testDir, other); !errors.Is(err, ErrNoResume) {
		t.Errorf("manifest khác: lỗi %v", err)
	}
	if _, err := ResumeStore(ctx, root, ".croc-group/khong-co", m); !errors.Is(err, ErrNoResume) {
		t.Errorf("chưa từng tải: lỗi %v", err)
	}
	have := filepath.Join(dir, testDir, haveName)
	if err := os.WriteFile(have, []byte("rác"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResumeStore(ctx, root, testDir, m); !errors.Is(err, ErrNoResume) {
		t.Errorf("file have hỏng: lỗi %v", err)
	}
	// CreateStore bắt đầu lại từ đầu trong cùng thư mục.
	s := createStore(t, root, m)
	if s.Have().Count() != 0 {
		t.Error("CreateStore giữ lại phần tải dở")
	}
}

func TestResumeCanBeCanceled(t *testing.T) {
	_, m, _, dir, half := startPartial(t)
	root := openRootAt(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResumeStore(ctx, root, testDir, m); !errors.Is(err, context.Canceled) {
		t.Fatalf("lỗi %v", err)
	}
	// Huỷ giữa chừng không được làm mất phần đã tải.
	s, err := ResumeStore(context.Background(), root, testDir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Have().Count() != len(half) {
		t.Errorf("còn %d chunk, mong đợi %d", s.Have().Count(), len(half))
	}
}
