package swarm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/receivefs"
)

func TestChunkSizeFor(t *testing.T) {
	const mib, gib = int64(1 << 20), int64(1 << 30)
	for _, test := range []struct {
		size, chunkSize int64
		chunks          int
	}{
		{0, 256 << 10, 0},
		{1, 256 << 10, 1},
		{20 * mib, 256 << 10, 80},
		{gib, 256 << 10, 4096},
		{2 * gib, 256 << 10, 8192},
		{2*gib + 1, 512 << 10, 4097},
		{10 * gib, 2 * mib, 5120},
		{MaxSize, maxChunkSize, MaxChunks},
	} {
		got := ChunkSizeFor(test.size)
		if got != test.chunkSize || chunkCount(test.size, got) != test.chunks {
			t.Errorf("size %d: cỡ chunk %d, %d chunk; mong đợi %d, %d",
				test.size, got, chunkCount(test.size, got), test.chunkSize, test.chunks)
		}
	}
}

func TestBuildManifestSizes(t *testing.T) {
	c := int(MinChunkSize)
	for _, size := range []int{0, 1, c - 1, c, c + 1, 3 * c, 3*c + 5} {
		data := randomBytes(uint64(size), size)
		m, _ := buildManifest(t, []testFile{{"a.bin", data}})
		if m.Size != int64(size) || m.ChunkCount() != chunkCount(int64(size), MinChunkSize) {
			t.Fatalf("size %d: manifest có Size %d, %d chunk", size, m.Size, m.ChunkCount())
		}
		if sum := sha256.Sum256(data); !bytes.Equal(m.Files[0].SHA256, sum[:]) {
			t.Fatalf("size %d: SHA-256 của file sai", size)
		}
		for i := range m.ChunkCount() {
			if !m.Check(i, chunkData(m, data, i)) {
				t.Fatalf("size %d: chunk %d không khớp", size, i)
			}
		}
	}
}

func TestCheckRejectsWrongData(t *testing.T) {
	data := randomBytes(7, int(MinChunkSize)+10)
	m, _ := buildManifest(t, []testFile{{"a.bin", data}})
	changed := slices.Clone(chunkData(m, data, 0))
	changed[1234] ^= 1
	switch {
	case m.Check(0, changed):
		t.Error("nhận chunk bị sửa 1 bit")
	case m.Check(1, chunkData(m, data, 0)):
		t.Error("nhận nội dung của chunk khác")
	case m.Check(0, chunkData(m, data, 0)[1:]):
		t.Error("nhận chunk thiếu byte")
	case m.Check(-1, nil), m.Check(2, nil):
		t.Error("nhận số thứ tự ngoài phạm vi")
	}
}

// Ghép các Span của mọi chunk phải ra đúng dãy byte ban đầu.
func TestSpansCoverEveryByte(t *testing.T) {
	files := folder()
	m, _ := buildManifest(t, files)
	byName := map[string][]byte{}
	for _, f := range files {
		byName[f.name] = f.data
	}
	var rebuilt []byte
	most := 0
	for i := range m.ChunkCount() {
		spans := m.Spans(i)
		most = max(most, len(spans))
		for _, s := range spans {
			rebuilt = append(rebuilt, byName[m.Files[s.File].Path][s.Offset:s.Offset+s.Length]...)
		}
	}
	if !bytes.Equal(rebuilt, joined(m, files)) {
		t.Fatal("ghép các Span không ra dữ liệu gốc")
	}
	if most < 50 {
		t.Fatalf("mẫu phải có chunk chứa ít nhất 50 file, nhiều nhất chỉ có %d", most)
	}
}

func TestManifestIDDependsOnContentOnly(t *testing.T) {
	files := folder()
	first, _ := buildManifest(t, files, "trong/b", "trong/a")
	reversed := slices.Clone(files)
	slices.Reverse(reversed)
	second, _ := buildManifest(t, reversed, "trong/a", "trong/b")
	second.Files[0].ModTime = time.Unix(1, 0)
	second.Files[0].Mode = 0o600
	if first.ID() != second.ID() {
		t.Error("cùng nội dung mà khác ID")
	}
	files[2].data = append(slices.Clone(files[2].data), 'x')
	if changed, _ := buildManifest(t, files, "trong/a", "trong/b"); changed.ID() == first.ID() {
		t.Error("khác nội dung mà cùng ID")
	}
	if fewer, _ := buildManifest(t, folder(), "trong/a"); fewer.ID() == first.ID() {
		t.Error("khác thư mục rỗng mà cùng ID")
	}
}

func TestManifestSurvivesJSON(t *testing.T) {
	m, _ := buildManifest(t, folder(), "trong")
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var got Manifest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if err := got.Validate(); err != nil || got.ID() != m.ID() {
		t.Fatalf("sau JSON: lỗi %v, ID %s, mong đợi %s", err, got.ID(), m.ID())
	}
}

func TestValidateRejectsBadManifests(t *testing.T) {
	build := func() *Manifest {
		m, _ := buildManifest(t, []testFile{
			{"a.bin", randomBytes(1, int(MinChunkSize)+1)}, {"b.bin", randomBytes(2, 10)},
		}, "trong")
		return m
	}
	for name, change := range map[string]func(m *Manifest){
		"trống":                     func(m *Manifest) { *m = Manifest{ChunkSize: MinChunkSize} },
		"thiếu hash":                func(m *Manifest) { m.Hashes = m.Hashes[1:] },
		"thừa hash":                 func(m *Manifest) { m.Hashes = append(m.Hashes, m.Hashes[0]) },
		"hash ngắn":                 func(m *Manifest) { m.Hashes[0] = m.Hashes[0][:31] },
		"cỡ chunk 0":                func(m *Manifest) { m.ChunkSize = 0 },
		"cỡ chunk âm":               func(m *Manifest) { m.ChunkSize = -1 },
		"cỡ chunk lạ":               func(m *Manifest) { m.ChunkSize *= 2 },
		"tổng âm":                   func(m *Manifest) { m.Size = -1 },
		"tổng quá lớn":              func(m *Manifest) { m.Size = MaxSize + 1 },
		"tổng không khớp":           func(m *Manifest) { m.Files[1].Size-- },
		"file âm":                   func(m *Manifest) { m.Files[1].Size = -10 },
		"cộng tràn số":              func(m *Manifest) { m.Files[0].Size, m.Files[1].Size = 1<<63-1, 1<<63-1 },
		"SHA-256 của file ngắn":     func(m *Manifest) { m.Files[0].SHA256 = nil },
		"sai thứ tự":                func(m *Manifest) { m.Files[0], m.Files[1] = m.Files[1], m.Files[0] },
		"trùng tên":                 func(m *Manifest) { m.Files[1].Path = "a.bin" },
		"chỉ khác hoa thường":       func(m *Manifest) { m.Files[0].Path = "B.bin" },
		"ra ngoài thư mục":          func(m *Manifest) { m.Files[0].Path = "../a.bin" },
		"ra ngoài kiểu Windows":     func(m *Manifest) { m.Files[0].Path = `..\a.bin` },
		"tuyệt đối":                 func(m *Manifest) { m.Files[0].Path = "/etc/passwd" },
		"ổ đĩa Windows":             func(m *Manifest) { m.Files[0].Path = `C:\a.bin` },
		"tên thiết bị Windows":      func(m *Manifest) { m.Files[0].Path = "CON" },
		"tên rỗng":                  func(m *Manifest) { m.Files[0].Path = "" },
		"chưa chuẩn hoá":            func(m *Manifest) { m.Files[0].Path = "./a.bin" },
		"tên quá dài":               func(m *Manifest) { m.Files[0].Path = "a/" + string(bytes.Repeat([]byte("b/"), 600)) + "c" },
		"file nằm dưới file":        func(m *Manifest) { m.Files[1].Path = "a.bin/x" },
		"thư mục rỗng là gốc":       func(m *Manifest) { m.EmptyDirs = []string{"."} },
		"thư mục trùng tên file":    func(m *Manifest) { m.EmptyDirs = []string{"a.bin"} },
		"thư mục rỗng ra ngoài":     func(m *Manifest) { m.EmptyDirs = []string{"../x"} },
		"quá nhiều file và thư mục": func(m *Manifest) { m.EmptyDirs = make([]string, MaxEntries) },
	} {
		m := build()
		change(m)
		if err := m.Validate(); !errors.Is(err, ErrInvalidManifest) {
			t.Errorf("%s: lỗi là %v, mong đợi ErrInvalidManifest", name, err)
		}
	}
	if err := build().Validate(); err != nil {
		t.Errorf("manifest đúng bị từ chối: %v", err)
	}
}

func TestBuildManifestErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := BuildManifest(ctx, nil, nil); err == nil {
		t.Error("không có file nào mà không báo lỗi")
	}
	if _, err := BuildManifest(ctx, []SourceFile{{Name: "a", Path: t.TempDir()}}, nil); err == nil {
		t.Error("thư mục được coi là file")
	}
	src := writeSource(t, []testFile{{"a.bin", randomBytes(1, 10)}})
	if _, err := BuildManifest(ctx, []SourceFile{{Name: "../a.bin", Path: src[0].Path}}, nil); !errors.Is(err, receivefs.ErrUnsafePath) {
		t.Errorf("đường dẫn nguy hiểm: lỗi %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := BuildManifest(canceled, src, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("đã huỷ mà lỗi là %v", err)
	}
	// Chỉ có thư mục rỗng vẫn gửi được.
	if m, err := BuildManifest(ctx, nil, []string{"trong"}); err != nil || m.ChunkCount() != 0 {
		t.Errorf("chỉ có thư mục rỗng: %v", err)
	}
}

// File đổi kích thước giữa lúc xem kích thước và lúc đọc phải bị phát hiện.
func TestHashSourceDetectsSizeChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(path, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int64{99, 101} {
		chunks := &chunkHasher{size: MinChunkSize, hash: sha256.New()}
		if _, err := hashSource(context.Background(), path, size, make([]byte, 64), chunks); !errors.Is(err, ErrSourceChanged) {
			t.Errorf("mong đợi %d byte, file có 100: lỗi %v", size, err)
		}
	}
}
