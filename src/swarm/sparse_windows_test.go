package swarm

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func isSparse(t *testing.T, name string) bool {
	t.Helper()
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Win32FileAttributeData).FileAttributes&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0
}

// File tạm phải là sparse (xem setSparse); file giao cho người dùng thì không.
func TestPartFilesAreSparseUntilFinished(t *testing.T) {
	m, src := buildManifest(t, oneFile(70))
	root := openRoot(t)
	s := createStore(t, root, m)
	part := filepath.Join(root.Name(), filepath.FromSlash(s.partPath(0)))
	if !isSparse(t, part) {
		t.Skip("ổ đĩa này không có file sparse")
	}
	copyChunks(t, openSource(t, src, m), s, allChunks(m))
	if err := s.Finish(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if isSparse(t, filepath.Join(root.Name(), "phim.mp4")) {
		t.Error("file đã nhận xong vẫn còn dấu sparse")
	}
	checkReceived(t, root, oneFile(70))
}
