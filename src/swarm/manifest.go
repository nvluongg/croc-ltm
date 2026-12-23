package swarm

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
	"time"

	"github.com/schollz/croc/v11/src/receivefs"
)

const (
	// MinChunkSize là cỡ chunk nhỏ nhất. File lớn thì chunk to dần (ChunkSizeFor).
	MinChunkSize = int64(256 << 10)
	// maxChunkSize giới hạn bộ nhớ cho một chunk, vì chunk được giữ trọn trong RAM
	// để kiểm tra SHA-256 trước khi ghi hoặc gửi.
	maxChunkSize = int64(64 << 20)
	// MaxChunks giữ manifest đủ nhỏ để gửi qua kênh điều khiển (tin tối đa 1 MiB).
	MaxChunks = 8192
	// MaxSize là tổng dung lượng lớn nhất của một lần gửi: 512 GiB.
	MaxSize = MaxChunks * maxChunkSize
	// MaxEntries giới hạn tổng số file và thư mục rỗng.
	MaxEntries = 10000
	// maxPathBytes giới hạn độ dài một đường dẫn trong manifest.
	maxPathBytes = 1024
)

var (
	// ErrInvalidManifest: manifest sai cấu trúc. Manifest tới từ mạng nên phải
	// kiểm tra bằng Validate trước khi dùng.
	ErrInvalidManifest = errors.New("manifest không hợp lệ")
	// ErrSourceChanged: file gốc bị sửa trong lúc đang đọc.
	ErrSourceChanged = errors.New("file bị thay đổi trong lúc đọc")
)

// SourceFile là một file trên máy người gửi.
type SourceFile struct {
	Name string // đường dẫn mà người nhận sẽ thấy, dùng "/", ví dụ "anh/b.jpg"
	Path string // đường dẫn thật trên máy này
}

// FileEntry là một file trong manifest.
type FileEntry struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Mode    uint32    `json:"mode"`
	ModTime time.Time `json:"modTime"`
	SHA256  []byte    `json:"sha256"`
}

// Manifest mô tả toàn bộ dữ liệu của một lần gửi. Không sửa sau khi đã tạo.
type Manifest struct {
	Files     []FileEntry `json:"files"`               // xếp theo Path tăng dần
	EmptyDirs []string    `json:"emptyDirs,omitempty"` // xếp tăng dần
	Size      int64       `json:"size"`                // tổng kích thước các file
	ChunkSize int64       `json:"chunkSize"`
	Hashes    [][]byte    `json:"hashes"` // SHA-256 của từng chunk
}

// Span là phần của một chunk nằm trong một file.
type Span struct {
	File   int   // vị trí trong Manifest.Files
	Offset int64 // tính từ đầu file
	Length int64
}

// ChunkSizeFor chọn cỡ chunk cho tổng dung lượng size: bắt đầu từ MinChunkSize,
// gấp đôi tới khi số chunk không quá MaxChunks. Hai phía tính ra cùng kết quả.
func ChunkSizeFor(size int64) int64 {
	chunkSize := MinChunkSize
	for chunkSize < maxChunkSize && chunkCount(size, chunkSize) > MaxChunks {
		chunkSize *= 2
	}
	return chunkSize
}

func chunkCount(size, chunkSize int64) int {
	if size <= 0 {
		return 0
	}
	return int((size-1)/chunkSize + 1)
}

// BuildManifest đọc mọi file đúng MỘT lần, vừa băm từng chunk vừa băm từng file.
func BuildManifest(ctx context.Context, src []SourceFile, emptyDirs []string) (*Manifest, error) {
	src, emptyDirs, err := normalizeSource(src, emptyDirs)
	if err != nil {
		return nil, err
	}
	m := &Manifest{EmptyDirs: emptyDirs}
	for _, file := range src {
		info, err := os.Stat(file.Path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s không phải là file thường", file.Path)
		}
		if info.Size() > MaxSize-m.Size {
			return nil, fmt.Errorf("tổng dung lượng vượt quá %d GiB", MaxSize>>30)
		}
		m.Files = append(m.Files, FileEntry{
			Path: file.Name, Size: info.Size(), Mode: uint32(info.Mode().Perm()), ModTime: info.ModTime(),
		})
		m.Size += info.Size()
	}
	m.ChunkSize = ChunkSizeFor(m.Size)
	m.Hashes = make([][]byte, 0, chunkCount(m.Size, m.ChunkSize))

	chunks := &chunkHasher{size: m.ChunkSize, hash: sha256.New()}
	buffer := make([]byte, MinChunkSize)
	for i := range m.Files {
		if m.Files[i].SHA256, err = hashSource(ctx, src[i].Path, m.Files[i].Size, buffer, chunks); err != nil {
			return nil, err
		}
	}
	m.Hashes = append(m.Hashes, chunks.finish()...)
	return m, m.Validate()
}

// normalizeSource chuẩn hoá tên rồi xếp thứ tự. Nhờ xếp thứ tự, hai máy khác
// nhau gửi cùng nội dung sẽ tạo ra cùng một mã manifest (ID).
func normalizeSource(src []SourceFile, emptyDirs []string) ([]SourceFile, []string, error) {
	src, emptyDirs = slices.Clone(src), slices.Clone(emptyDirs)
	var err error
	for i := range src {
		if src[i].Name, err = receivefs.Normalize(src[i].Name, false); err != nil {
			return nil, nil, err
		}
	}
	for i := range emptyDirs {
		if emptyDirs[i], err = receivefs.Normalize(emptyDirs[i], false); err != nil {
			return nil, nil, err
		}
	}
	slices.SortFunc(src, func(a, b SourceFile) int { return cmp.Compare(a.Name, b.Name) })
	slices.Sort(emptyDirs)
	return src, emptyDirs, nil
}

// hashSource đọc một file, đưa dữ liệu vào chunks và trả về SHA-256 của file.
func hashSource(ctx context.Context, path string, size int64, buffer []byte, chunks *chunkHasher) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	whole := sha256.New()
	for left := size; left > 0; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(f, buffer[:min(left, int64(len(buffer)))])
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, fmt.Errorf("%w: %s ngắn đi", ErrSourceChanged, path)
		}
		if err != nil {
			return nil, err
		}
		whole.Write(buffer[:n])
		chunks.write(buffer[:n])
		left -= int64(n)
	}
	// Đọc thử thêm 1 byte: còn dữ liệu nghĩa là file vừa dài ra.
	if n, _ := f.Read(buffer[:1]); n > 0 {
		return nil, fmt.Errorf("%w: %s dài thêm", ErrSourceChanged, path)
	}
	return whole.Sum(nil), nil
}

// chunkHasher cắt dòng dữ liệu liên tục thành các chunk và băm từng chunk.
type chunkHasher struct {
	size   int64
	filled int64 // số byte đã vào chunk hiện tại
	hash   hash.Hash
	sums   [][]byte
}

func (c *chunkHasher) write(data []byte) {
	for len(data) > 0 {
		n := min(int64(len(data)), c.size-c.filled)
		c.hash.Write(data[:n])
		c.filled += n
		data = data[n:]
		if c.filled == c.size {
			c.cut()
		}
	}
}

func (c *chunkHasher) cut() {
	c.sums = append(c.sums, c.hash.Sum(nil))
	c.hash.Reset()
	c.filled = 0
}

func (c *chunkHasher) finish() [][]byte {
	if c.filled > 0 {
		c.cut()
	}
	return c.sums
}

// Validate kiểm tra một manifest tới từ mạng. Phải gọi trước khi dùng: các hàm
// khác giả định manifest đã hợp lệ.
func (m *Manifest) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidManifest, fmt.Sprintf(format, args...))
	}
	entryCount := len(m.Files) + len(m.EmptyDirs)
	if entryCount == 0 {
		return bad("không có file nào")
	}
	if entryCount > MaxEntries {
		return bad("có %d file và thư mục rỗng, tối đa %d", entryCount, MaxEntries)
	}
	if m.Size < 0 || m.Size > MaxSize {
		return bad("tổng dung lượng %d", m.Size)
	}
	if m.ChunkSize != ChunkSizeFor(m.Size) {
		return bad("cỡ chunk %d", m.ChunkSize)
	}
	if len(m.Hashes) != chunkCount(m.Size, m.ChunkSize) {
		return bad("có %d hash cho %d chunk", len(m.Hashes), chunkCount(m.Size, m.ChunkSize))
	}
	for i, sum := range m.Hashes {
		if len(sum) != sha256.Size {
			return bad("hash của chunk %d dài %d byte", i, len(sum))
		}
	}

	entries := make([]receivefs.Entry, 0, entryCount)
	var total int64
	for i, f := range m.Files {
		if f.Size < 0 || f.Size > m.Size-total {
			return bad("kích thước file %q là %d", f.Path, f.Size)
		}
		total += f.Size
		if len(f.SHA256) != sha256.Size {
			return bad("SHA-256 của file %q dài %d byte", f.Path, len(f.SHA256))
		}
		if i > 0 && m.Files[i-1].Path >= f.Path {
			return bad("danh sách file không theo thứ tự ở %q", f.Path)
		}
		entries = append(entries, receivefs.Entry{Path: f.Path, Kind: receivefs.KindFile})
	}
	if total != m.Size {
		return bad("tổng kích thước các file là %d, manifest ghi %d", total, m.Size)
	}
	for i, dir := range m.EmptyDirs {
		if i > 0 && m.EmptyDirs[i-1] >= dir {
			return bad("danh sách thư mục không theo thứ tự ở %q", dir)
		}
		entries = append(entries, receivefs.Entry{Path: dir, Kind: receivefs.KindDirectory})
	}
	// receivefs từ chối "../", đường dẫn tuyệt đối, tên thiết bị Windows (CON...),
	// và hai tên chỉ khác nhau chữ hoa chữ thường.
	normalized, err := receivefs.ValidateEntries(entries)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidManifest, err)
	}
	for i, entry := range normalized {
		if entry.Path != entries[i].Path || entry.Path == "." || len(entry.Path) > maxPathBytes {
			return bad("đường dẫn %.100q", entries[i].Path)
		}
	}
	return nil
}

// ChunkCount trả về số chunk.
func (m *Manifest) ChunkCount() int { return len(m.Hashes) }

// ChunkRange trả về vị trí của chunk i trong dãy byte chung. Chunk cuối có thể
// ngắn hơn ChunkSize.
func (m *Manifest) ChunkRange(i int) (offset, length int64) {
	offset = int64(i) * m.ChunkSize
	return offset, min(m.ChunkSize, m.Size-offset)
}

// Check cho biết data có đúng là nội dung của chunk i không.
func (m *Manifest) Check(i int, data []byte) bool {
	if i < 0 || i >= len(m.Hashes) {
		return false
	}
	if _, length := m.ChunkRange(i); int64(len(data)) != length {
		return false
	}
	sum := sha256.Sum256(data)
	return bytes.Equal(sum[:], m.Hashes[i])
}

// Spans cho biết chunk i gồm những phần nào của những file nào, theo thứ tự.
// File rỗng không nằm trong chunk nào.
func (m *Manifest) Spans(i int) []Span {
	start, length := m.ChunkRange(i)
	end := start + length
	var spans []Span
	var fileStart int64
	for index, f := range m.Files {
		if fileStart >= end {
			break
		}
		from, to := max(start, fileStart), min(end, fileStart+f.Size)
		if from < to {
			spans = append(spans, Span{File: index, Offset: from - fileStart, Length: to - from})
		}
		fileStart += f.Size
	}
	return spans
}

// ID là mã của nội dung: cùng đường dẫn và cùng dữ liệu thì cùng ID, dù người
// gửi là ai. Quyền và thời gian sửa file không tính, vì chúng khác nhau giữa các
// máy. Dùng để nhận ra phần tải dở (resume.go).
func (m *Manifest) ID() string {
	h := sha256.New()
	// Ghi độ dài trước mỗi trường để hai danh sách khác nhau không thể nối lại
	// thành cùng một dãy byte.
	field := func(b []byte) {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(b)))
		h.Write(length[:])
		h.Write(b)
	}
	number := func(n int64) { field(binary.BigEndian.AppendUint64(nil, uint64(n))) }
	field([]byte("croc-swarm-manifest-v1"))
	number(m.ChunkSize)
	number(int64(len(m.Files)))
	for _, f := range m.Files {
		field([]byte(f.Path))
		number(f.Size)
		field(f.SHA256)
	}
	number(int64(len(m.EmptyDirs)))
	for _, dir := range m.EmptyDirs {
		field([]byte(dir))
	}
	for _, sum := range m.Hashes {
		field(sum)
	}
	return hex.EncodeToString(h.Sum(nil))
}
