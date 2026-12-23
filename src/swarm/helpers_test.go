package swarm

import (
	"bytes"
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/schollz/croc/v11/src/receivefs"
)

// testFile là một file mẫu: tên trong manifest và nội dung.
type testFile struct {
	name string
	data []byte
}

// randomBytes sinh n byte cố định theo seed, để lỗi (nếu có) lặp lại được.
func randomBytes(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 1))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// writeSource ghi các file mẫu ra ổ đĩa, giống thư mục của người gửi.
func writeSource(t *testing.T, files []testFile) []SourceFile {
	t.Helper()
	dir := t.TempDir()
	var src []SourceFile
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, f.data, 0o644); err != nil {
			t.Fatal(err)
		}
		src = append(src, SourceFile{Name: f.name, Path: path})
	}
	return src
}

func buildManifest(t *testing.T, files []testFile, emptyDirs ...string) (*Manifest, []SourceFile) {
	t.Helper()
	src := writeSource(t, files)
	m, err := BuildManifest(context.Background(), src, emptyDirs)
	if err != nil {
		t.Fatal(err)
	}
	return m, src
}

// joined trả về dãy byte ảo: mọi file nối đuôi nhau theo thứ tự của manifest.
func joined(m *Manifest, files []testFile) []byte {
	var all bytes.Buffer
	for _, entry := range m.Files {
		for _, f := range files {
			if f.name == entry.Path {
				all.Write(f.data)
			}
		}
	}
	return all.Bytes()
}

// chunkData cắt chunk i từ dãy byte ảo.
func chunkData(m *Manifest, all []byte, i int) []byte {
	offset, length := m.ChunkRange(i)
	return all[offset : offset+length]
}

// folder là thư mục mẫu: file rỗng, nhiều file nhỏ chung một chunk, file lớn
// vắt qua nhiều chunk.
func folder() []testFile {
	files := []testFile{
		{"rong.txt", nil},
		{"anh/lon.jpg", randomBytes(1, int(MinChunkSize)*2+777)},
		{"z/cuoi.bin", randomBytes(2, 100_000)},
	}
	for i := range 50 {
		name := "nho/" + string(rune('a'+i/10)) + string(rune('0'+i%10)) + ".txt"
		files = append(files, testFile{name, randomBytes(uint64(100+i), 10+i*37)})
	}
	return files
}

func openRootAt(t *testing.T, dir string) *receivefs.Root {
	t.Helper()
	root, err := receivefs.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func itoa(n int) string { return strconv.Itoa(n) }
