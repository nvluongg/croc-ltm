package swarm

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sync"

	"github.com/schollz/croc/v11/src/receivefs"
)

var (
	// ErrBadChunk: dữ liệu nhận được không khớp SHA-256 trong manifest. Đây là
	// lỗi của MÁY GỬI chunk đó.
	ErrBadChunk = errors.New("chunk sai SHA-256")
	// ErrMissing: máy này chưa có chunk được hỏi.
	ErrMissing = errors.New("chưa có chunk này")
	// ErrDiskChanged: dữ liệu trên ổ đĩa của CHÍNH MÁY NÀY không còn khớp manifest,
	// ví dụ người dùng sửa file trong lúc đang chia sẻ.
	ErrDiskChanged = errors.New("dữ liệu trên ổ đĩa đã bị thay đổi")
	// ErrIncomplete: gọi Finish khi chưa đủ chunk.
	ErrIncomplete = errors.New("chưa nhận đủ mọi chunk")
	// ErrExists: thư mục nhận đã có file cùng tên và không được phép ghi đè.
	ErrExists = errors.New("file đã tồn tại")
)

const (
	haveName = "have" // file lưu bitfield, xem resume.go
	partPerm = fs.FileMode(0o600)
	dirPerm  = fs.FileMode(0o755)
	// sparseFrom: file tạm từ cỡ này trở lên mới đánh dấu sparse (setSparse). File
	// nhỏ thì phần số 0 phải ghi thêm không đáng kể.
	sparseFrom = 16 << 20
)

// Store đọc và ghi chunk trên ổ đĩa.
//
// Phía nhận: dữ liệu nằm ở <dir>/0.part, <dir>/1.part... (số thứ tự trong
// Manifest.Files) tới khi Finish kiểm tra xong và chuyển ra đúng tên. Dùng số
// thay cho tên thật để file tạm không bao giờ bị nhầm với file hoàn chỉnh.
//
// Mọi hàm dùng được từ nhiều goroutine cùng lúc.
type Store struct {
	m    *Manifest
	root *receivefs.Root // thư mục nhận; nil ở phía người gửi gốc
	dir  string          // thư mục tạm, tính từ root
	pool *filePool

	mu   sync.Mutex // bảo vệ have và haveFile
	have *Bitfield
	// haveFile lưu bitfield trên ổ đĩa để tải tiếp sau này; nil nếu không cần.
	haveFile *os.File

	// Windows không cho đổi tên file đang mở. moving giữ khoá "ghi" trong lúc
	// Finish đóng và đổi tên một file; mọi lần đọc giữ khoá "đọc", nên ReadChunk
	// vẫn chạy được trước, giữa và sau khi các file được chuyển đi.
	moving sync.RWMutex
	moved  []bool // file nào đã ở vị trí cuối cùng
}

// OpenComplete mở dữ liệu gốc của người gửi. src phải là danh sách đã dùng để
// tạo m.
func OpenComplete(src []SourceFile, m *Manifest) (*Store, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	src, _, err := normalizeSource(src, nil)
	if err != nil {
		return nil, err
	}
	if len(src) != len(m.Files) {
		return nil, fmt.Errorf("có %d file nguồn cho manifest %d file", len(src), len(m.Files))
	}
	for i := range src {
		if src[i].Name != m.Files[i].Path {
			return nil, fmt.Errorf("file nguồn %q không có trong manifest", src[i].Name)
		}
	}
	s := &Store{m: m, have: NewBitfield(m.ChunkCount())}
	for i := range m.ChunkCount() {
		s.have.Set(i)
	}
	s.pool = newFilePool(func(i int) (*os.File, error) { return os.Open(src[i].Path) })
	return s, nil
}

// CreateStore chuẩn bị nơi nhận dữ liệu mới trong thư mục tạm dir (tính từ
// root). Phần tải dở cũ trong dir bị bỏ. root phải mở tới khi dùng xong Store.
func CreateStore(root *receivefs.Root, dir string, m *Manifest) (*Store, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if err := root.RemoveAll(dir); err != nil {
		return nil, err
	}
	s := newReceiveStore(root, dir, m)
	if err := s.prepareParts(); err != nil {
		return nil, err
	}
	if err := s.createHaveFile(); err != nil {
		return nil, err
	}
	return s, nil
}

func newReceiveStore(root *receivefs.Root, dir string, m *Manifest) *Store {
	s := &Store{m: m, root: root, dir: dir, have: NewBitfield(m.ChunkCount()), moved: make([]bool, len(m.Files))}
	s.pool = newFilePool(func(i int) (*os.File, error) {
		if s.moved[i] { // đọc an toàn: mọi nơi gọi pool đều đang giữ moving
			return root.Open(m.Files[i].Path)
		}
		return root.OpenFile(s.partPath(i), os.O_RDWR, partPerm)
	})
	return s
}

func (s *Store) partPath(i int) string { return path.Join(s.dir, fmt.Sprintf("%d.part", i)) }

// prepareParts tạo đủ các file tạm với đúng kích thước. File đã có đúng kích
// thước thì giữ nguyên nội dung (dùng khi tải tiếp).
func (s *Store) prepareParts() error {
	if err := s.root.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	for i, entry := range s.m.Files {
		f, err := s.root.OpenFile(s.partPath(i), os.O_RDWR|os.O_CREATE, partPerm)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err == nil && info.Size() != entry.Size {
			if entry.Size >= sparseFrom {
				setSparse(f, true) // phải trước khi đặt kích thước
			}
			err = f.Truncate(entry.Size)
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return fmt.Errorf("tạo file tạm cho %q: %w", entry.Path, err)
		}
	}
	return nil
}

// Manifest trả về manifest của kho này.
func (s *Store) Manifest() *Manifest { return s.m }

// Have trả về bản sao của bitfield hiện tại.
func (s *Store) Have() *Bitfield {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.have.Clone()
}

// Has cho biết đã có chunk i chưa.
func (s *Store) Has(i int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.have.Has(i)
}

// WriteChunk kiểm tra rồi ghi chunk i. Sai SHA-256 thì trả về ErrBadChunk và
// không ghi gì. Ghi lại chunk đã có thì không làm gì.
func (s *Store) WriteChunk(i int, data []byte) error {
	if !s.m.Check(i, data) {
		return fmt.Errorf("%w: chunk %d", ErrBadChunk, i)
	}
	if s.Has(i) {
		return nil
	}
	s.moving.RLock()
	defer s.moving.RUnlock()
	for _, span := range s.m.Spans(i) {
		if err := s.withFile(span.File, func(f *os.File) error {
			_, err := f.WriteAt(data[:span.Length], span.Offset)
			return err
		}); err != nil {
			return fmt.Errorf("ghi chunk %d: %w", i, err)
		}
		data = data[span.Length:]
	}
	// Chỉ đánh dấu SAU khi ghi xong, nếu không máy khác có thể đọc phải vùng
	// chưa có dữ liệu.
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.have.Set(i) {
		return nil // goroutine khác vừa ghi xong cùng chunk này
	}
	return s.saveHave(i)
}

// ReadChunk đọc chunk i để gửi cho máy khác. buffer được dùng lại nếu đủ chỗ.
//
// Dữ liệu được kiểm tra SHA-256 trước khi trả về: nếu file trên máy này vừa bị
// sửa thì báo ErrDiskChanged, thay vì gửi chunk sai và bị coi là gian lận.
func (s *Store) ReadChunk(i int, buffer []byte) ([]byte, error) {
	if !s.Has(i) {
		return nil, fmt.Errorf("%w: chunk %d", ErrMissing, i)
	}
	data, err := s.readRaw(i, buffer)
	if errors.Is(err, os.ErrClosed) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: đọc chunk %d: %w", ErrDiskChanged, i, err)
	}
	if !s.m.Check(i, data) {
		return nil, fmt.Errorf("%w: chunk %d", ErrDiskChanged, i)
	}
	return data, nil
}

// readRaw đọc chunk i mà không kiểm tra gì.
func (s *Store) readRaw(i int, buffer []byte) ([]byte, error) {
	_, length := s.m.ChunkRange(i)
	if int64(cap(buffer)) < length {
		buffer = make([]byte, length)
	}
	data := buffer[:length]
	s.moving.RLock()
	defer s.moving.RUnlock()
	rest := data
	for _, span := range s.m.Spans(i) {
		if err := s.withFile(span.File, func(f *os.File) error {
			_, err := f.ReadAt(rest[:span.Length], span.Offset)
			return err
		}); err != nil {
			return nil, err
		}
		rest = rest[span.Length:]
	}
	return data, nil
}

func (s *Store) withFile(i int, use func(*os.File) error) error {
	f, err := s.pool.acquire(i)
	if err != nil {
		return err
	}
	defer s.pool.release(i)
	return use(f)
}

// Close đóng mọi file. Phần tải dở vẫn còn trên ổ đĩa để tải tiếp.
func (s *Store) Close() error {
	s.moving.Lock()
	defer s.moving.Unlock()
	return errors.Join(s.pool.closeAll(), s.closeHave())
}

func (s *Store) closeHave() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.haveFile == nil {
		return nil
	}
	err := s.haveFile.Close()
	s.haveFile = nil
	return err
}

// maxOpenFiles giới hạn số file mở cùng lúc: thư mục có thể có hàng nghìn file,
// mà hệ điều hành chỉ cho mỗi tiến trình mở một số lượng nhất định.
const maxOpenFiles = 64

// filePool giữ các file đang mở để khỏi mở lại cho từng chunk. Khi quá
// maxOpenFiles thì đóng file lâu không dùng nhất.
type filePool struct {
	open func(i int) (*os.File, error)

	mu    sync.Mutex
	files map[int]*pooledFile
	clock uint64
	// closed: Store đã đóng, không mở thêm file nào nữa.
	closed bool
}

type pooledFile struct {
	f    *os.File
	refs int // số nơi đang dùng; > 0 thì không được đóng
	used uint64
}

func newFilePool(open func(i int) (*os.File, error)) *filePool {
	return &filePool{open: open, files: map[int]*pooledFile{}}
}

func (p *filePool) acquire(i int) (*os.File, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, os.ErrClosed
	}
	entry := p.files[i]
	if entry == nil {
		p.evict()
		f, err := p.open(i)
		if err != nil {
			return nil, err
		}
		entry = &pooledFile{f: f}
		p.files[i] = entry
	}
	p.clock++
	entry.used = p.clock
	entry.refs++
	return entry.f, nil
}

func (p *filePool) release(i int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.files[i].refs--
}

// evict đóng bớt file cho tới khi còn chỗ. Nếu mọi file đều đang dùng thì tạm
// cho vượt giới hạn, còn hơn là bắt chờ.
func (p *filePool) evict() {
	for len(p.files) >= maxOpenFiles {
		oldest := -1
		for i, entry := range p.files {
			if entry.refs == 0 && (oldest < 0 || entry.used < p.files[oldest].used) {
				oldest = i
			}
		}
		if oldest < 0 {
			return
		}
		p.files[oldest].f.Close()
		delete(p.files, oldest)
	}
}

// drop đóng file i. Chỉ gọi khi không ai đang dùng nó.
func (p *filePool) drop(i int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.files[i]
	if entry == nil {
		return nil
	}
	delete(p.files, i)
	return entry.f.Close()
}

func (p *filePool) closeAll() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	var err error
	for i, entry := range p.files {
		err = errors.Join(err, entry.f.Close())
		delete(p.files, i)
	}
	return err
}
