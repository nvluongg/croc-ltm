package swarm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/receivefs"
)

const testDir = ".croc-group/thu"

func openRoot(t *testing.T) *receivefs.Root {
	t.Helper()
	return openRootAt(t, t.TempDir())
}

func createStore(t *testing.T, root *receivefs.Root, m *Manifest) *Store {
	t.Helper()
	s, err := CreateStore(root, testDir, m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func openSource(t *testing.T, src []SourceFile, m *Manifest) *Store {
	t.Helper()
	s, err := OpenComplete(src, m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// copyChunks chép các chunk cho trước từ from sang to.
func copyChunks(t *testing.T, from, to *Store, chunks []int) {
	t.Helper()
	for _, i := range chunks {
		data, err := from.ReadChunk(i, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := to.WriteChunk(i, data); err != nil {
			t.Fatal(err)
		}
	}
}

func allChunks(m *Manifest) []int { return rand.Perm(m.ChunkCount()) }

func checkReceived(t *testing.T, root *receivefs.Root, files []testFile) {
	t.Helper()
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(root.Name(), filepath.FromSlash(f.name)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, f.data) {
			t.Fatalf("%s: nội dung sai", f.name)
		}
	}
}

func exists(root *receivefs.Root, name string) bool {
	_, err := os.Lstat(filepath.Join(root.Name(), filepath.FromSlash(name)))
	return err == nil
}

func TestStoreRoundTrip(t *testing.T) {
	c := int(MinChunkSize)
	for name, files := range map[string][]testFile{
		"file rỗng":       {{"a.bin", nil}},
		"1 byte":          {{"a.bin", []byte{7}}},
		"đúng 2 chunk":    {{"a.bin", randomBytes(1, 2*c)}},
		"2 chunk + 1":     {{"a.bin", randomBytes(2, 2*c+1)}},
		"thư mục":         folder(),
		"200 file 5 KB":   manyFiles(200, 5000),
		"tên tiếng Việt":  {{"Lập trình mạng/báo cáo.docx", randomBytes(3, 1000)}},
		"chỉ có file nhỏ": manyFiles(3, 1),
	} {
		t.Run(name, func(t *testing.T) {
			m, src := buildManifest(t, files, "trong/sau")
			root := openRoot(t)
			origin, s := openSource(t, src, m), createStore(t, root, m)
			copyChunks(t, origin, s, allChunks(m))
			if err := s.Finish(context.Background(), false); err != nil {
				t.Fatal(err)
			}
			checkReceived(t, root, files)
			if !exists(root, "trong/sau") {
				t.Error("thiếu thư mục rỗng")
			}
			if exists(root, testDir) {
				t.Error("chưa xoá thư mục tạm")
			}
			// Nhận xong vẫn gửi tiếp được cho máy khác.
			second := createStore(t, openRoot(t), m)
			copyChunks(t, s, second, allChunks(m))
			if n := len(s.pool.files); n > maxOpenFiles {
				t.Errorf("mở cùng lúc %d file, tối đa %d", n, maxOpenFiles)
			}
		})
	}
}

func manyFiles(count, size int) []testFile {
	var files []testFile
	for i := range count {
		files = append(files, testFile{fmt.Sprintf("d%d/f%03d.bin", i%7, i), randomBytes(uint64(i), size)})
	}
	return files
}

func TestFinishKeepsModeAndTime(t *testing.T) {
	src := writeSource(t, []testFile{{"chay.sh", []byte("#!/bin/sh\n")}})
	when := time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := errors.Join(os.Chmod(src[0].Path, 0o755), os.Chtimes(src[0].Path, when, when)); err != nil {
		t.Fatal(err)
	}
	m, err := BuildManifest(context.Background(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	root := openRoot(t)
	s := createStore(t, root, m)
	copyChunks(t, openSource(t, src, m), s, allChunks(m))
	if err := s.Finish(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(root.Name(), "chay.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(when) {
		t.Errorf("thời gian sửa là %v, mong đợi %v", info.ModTime(), when)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("quyền là %v, mong đợi 0755", info.Mode().Perm())
	}
}

func TestWriteChunkRejectsBadData(t *testing.T) {
	data := randomBytes(5, int(MinChunkSize)*2)
	m, _ := buildManifest(t, []testFile{{"a.bin", data}})
	s := createStore(t, openRoot(t), m)
	bad := bytes.Clone(chunkData(m, data, 0))
	bad[len(bad)/2] ^= 0x10
	for _, chunk := range [][]byte{bad, chunkData(m, data, 1), nil} {
		if err := s.WriteChunk(0, chunk); !errors.Is(err, ErrBadChunk) {
			t.Fatalf("lỗi %v, mong đợi ErrBadChunk", err)
		}
	}
	if s.Have().Count() != 0 {
		t.Error("chunk sai vẫn được đánh dấu là đã có")
	}
	if raw, err := s.readRaw(0, nil); err != nil || !bytes.Equal(raw, make([]byte, MinChunkSize)) {
		t.Errorf("chunk sai đã bị ghi xuống ổ đĩa (lỗi đọc: %v)", err)
	}
	if _, err := s.ReadChunk(0, nil); !errors.Is(err, ErrMissing) {
		t.Errorf("đọc chunk chưa có: lỗi %v", err)
	}
	if err := s.Finish(context.Background(), true); !errors.Is(err, ErrIncomplete) {
		t.Errorf("Finish khi chưa đủ: lỗi %v", err)
	}
}

// Người gửi sửa file trong lúc đang chia sẻ: phải báo lỗi trên máy đó, không
// được gửi chunk sai đi.
func TestReadChunkDetectsChangedSource(t *testing.T) {
	m, src := buildManifest(t, []testFile{{"a.bin", randomBytes(6, 1000)}})
	origin := openSource(t, src, m)
	if err := os.WriteFile(src[0].Path, randomBytes(7, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := origin.ReadChunk(0, nil); !errors.Is(err, ErrDiskChanged) {
		t.Errorf("sửa nội dung: lỗi %v", err)
	}
	if err := os.Truncate(src[0].Path, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := origin.ReadChunk(0, nil); !errors.Is(err, ErrDiskChanged) {
		t.Errorf("cắt ngắn file: lỗi %v", err)
	}
}

func TestFinishDoesNotOverwriteUnlessAsked(t *testing.T) {
	files := []testFile{{"a.txt", []byte("mới a")}, {"b.txt", []byte("mới b")}}
	m, src := buildManifest(t, files)
	root := openRoot(t)
	old := filepath.Join(root.Name(), "b.txt")
	if err := os.WriteFile(old, []byte("cũ"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := createStore(t, root, m)
	copyChunks(t, openSource(t, src, m), s, allChunks(m))
	if err := s.Finish(context.Background(), false); !errors.Is(err, ErrExists) {
		t.Fatalf("lỗi %v, mong đợi ErrExists", err)
	}
	if data, _ := os.ReadFile(old); string(data) != "cũ" || exists(root, "a.txt") {
		t.Fatal("đã đụng tới thư mục nhận dù báo lỗi")
	}
	if err := s.Finish(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	checkReceived(t, root, files)
}

// File cùng tên xuất hiện SAU khi Finish đã kiểm tra xong, ngay trước lúc chuyển.
func TestPublishDoesNotReplaceLateFile(t *testing.T) {
	m, src := buildManifest(t, []testFile{{"a.txt", []byte("mới")}})
	root := openRoot(t)
	s := createStore(t, root, m)
	copyChunks(t, openSource(t, src, m), s, allChunks(m))
	late := filepath.Join(root.Name(), "a.txt")
	if err := os.WriteFile(late, []byte("của người dùng"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.publish(0, false); !errors.Is(err, ErrExists) {
		t.Fatalf("lỗi %v, mong đợi ErrExists", err)
	}
	if data, _ := os.ReadFile(late); string(data) != "của người dùng" {
		t.Error("đã ghi đè file của người dùng")
	}
}

func TestFinishRefusesSymlinkedFolder(t *testing.T) {
	m, src := buildManifest(t, []testFile{{"anh/a.txt", []byte("a")}})
	root, outside := openRoot(t), t.TempDir()
	link := filepath.Join(root.Name(), "anh")
	err := os.Symlink(outside, link)
	if err != nil && runtime.GOOS == "windows" {
		// Tạo symlink cần quyền Administrator; junction thì không, và cũng dẫn ra ngoài.
		err = exec.Command("cmd", "/c", "mklink", "/J", link, outside).Run()
	}
	if err != nil {
		t.Fatal("không tạo được liên kết:", err)
	}
	s := createStore(t, root, m)
	copyChunks(t, openSource(t, src, m), s, allChunks(m))
	if err := s.Finish(context.Background(), true); err == nil {
		t.Error("ghi file xuyên qua symlink")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Error("có file bị ghi ra ngoài thư mục nhận")
	}
}

// Nhiều goroutine cùng ghi (có chunk trùng nhau) và cùng đọc trong lúc Finish
// đang chuyển file. Chạy với -race.
func TestStoreConcurrentUse(t *testing.T) {
	files := append(folder(), manyFiles(100, 3000)...)
	m, src := buildManifest(t, files)
	root := openRoot(t)
	origin, s := openSource(t, src, m), createStore(t, root, m)
	var writers sync.WaitGroup
	for range 4 {
		writers.Go(func() {
			for _, i := range allChunks(m) {
				data, err := origin.ReadChunk(i, nil)
				if err == nil {
					err = s.WriteChunk(i, data)
				}
				if err != nil {
					t.Error(err)
				}
			}
		})
	}
	writers.Wait()
	if !s.Have().Full() {
		t.Fatal("chưa đủ chunk")
	}
	done := make(chan struct{})
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for {
				for _, i := range allChunks(m) {
					if _, err := s.ReadChunk(i, nil); err != nil {
						t.Errorf("đọc trong lúc Finish: %v", err)
						return
					}
				}
				select {
				case <-done:
					return
				default:
				}
			}
		})
	}
	err := s.Finish(context.Background(), false)
	close(done)
	readers.Wait()
	if err != nil {
		t.Fatal(err)
	}
	checkReceived(t, root, files)
}

func TestClosedStore(t *testing.T) {
	m, src := buildManifest(t, []testFile{{"a.bin", []byte("abc")}})
	origin := openSource(t, src, m)
	if err := errors.Join(origin.Close(), origin.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := origin.ReadChunk(0, nil); !errors.Is(err, os.ErrClosed) || errors.Is(err, ErrDiskChanged) {
		t.Errorf("đọc sau khi đóng: lỗi %v", err)
	}
}

func TestOpenCompleteChecksSource(t *testing.T) {
	m, src := buildManifest(t, []testFile{{"a.bin", nil}, {"b.bin", nil}})
	if _, err := OpenComplete(src[:1], m); err == nil {
		t.Error("thiếu file nguồn mà không báo lỗi")
	}
	src[1].Name = "c.bin"
	if _, err := OpenComplete(src, m); err == nil {
		t.Error("sai tên file nguồn mà không báo lỗi")
	}
}
