package group

// swarm_common.go: phần dùng chung của origin và member ở chế độ swarm.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/schollz/croc/v11/src/swarm"
	"github.com/schollz/croc/v11/src/tcp"
)

const (
	swarmManifestPart  = 256 << 10 // cỡ mỗi phần manifest trong một tin
	maxSwarmManifest   = 8 << 20   // manifest lớn nhất (JSON) mà member chấp nhận
	swarmProgressEvery = time.Second
	swarmPrintEvery    = 5 * time.Second
	// swarmHeld: "máy gửi" của chunk đã có sẵn từ lần tải trước.
	swarmHeld = swarm.Held
	// swarmManifestIDShown: số ký tự của mã manifest dùng làm tên thư mục tạm.
	swarmManifestIDShown = 16
)

// swarmMinReports: origin cấm một máy khi có từ chừng này máy KHÁC NHAU báo nó
// gửi chunk sai, để một máy không vu oan được cho máy khác. Máy nhận phải chunk
// sai thì tự ngắt máy gửi ngay, không chờ origin.
const swarmMinReports = 2

// swarmSource liệt kê dữ liệu cần gửi. path là file hoặc thư mục; với thư mục,
// tên trong manifest bắt đầu bằng tên thư mục đó, giống croc send.
// skipped là số mục bị bỏ qua (symlink và các loại file đặc biệt).
func swarmSource(root string) (src []swarm.SourceFile, emptyDirs []string, skipped int, err error) {
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, nil, 0, err
	}
	base := filepath.Base(root)
	err = filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		shown := path.Join(base, filepath.ToSlash(rel))
		switch {
		case entry.IsDir():
			children, err := os.ReadDir(name)
			if err == nil && len(children) == 0 {
				emptyDirs = append(emptyDirs, shown)
			}
			return err
		case entry.Type().IsRegular() || name == root: // root có thể là symlink tới file
			src = append(src, swarm.SourceFile{Name: shown, Path: name})
		default:
			skipped++
		}
		if len(src) > swarm.MaxEntries {
			return fmt.Errorf("thư mục có hơn %d file, hãy nén lại trước khi gửi", swarm.MaxEntries)
		}
		return nil
	})
	return src, emptyDirs, skipped, err
}

// relayMeeting trả về hàm nối hai máy qua một room trên relay của croc, dùng khi
// chúng không nối thẳng được với nhau. Tên room tính từ khóa riêng của cặp nên
// chỉ hai máy đó biết; relay chỉ thấy một chuỗi hex, và dữ liệu đi qua vẫn được
// mã hóa bằng khóa của cặp.
func relayMeeting(relay, relayPass string, pairKey []byte) func(ctx context.Context) (net.Conn, error) {
	mac := hmac.New(sha256.New, pairKey)
	mac.Write([]byte("croc-group-swarm|relay-room"))
	room := hex.EncodeToString(mac.Sum(nil))
	return func(ctx context.Context) (net.Conn, error) {
		conn, _, _, _, err := tcp.ConnectToTCPServerControlContext(ctx, relay, relayPass, room, relayDialTimeout)
		if err == nil {
			return conn.Connection(), nil
		}
		// Relay giới hạn số lần vào room (F7): thử lại ngay chỉ tốn thêm lượt.
		if isRateLimited(err) {
			select {
			case <-time.After(rateLimitBackoff):
			case <-ctx.Done():
			}
		}
		return nil, err
	}
}

// joinSwarmParts ghép các phần manifest đã nhận và kiểm tra SHA-256.
type swarmParts struct {
	parts map[int][]byte
	total int
	size  int
}

// add nhận thêm một phần. Trả về toàn bộ JSON khi đã đủ, hoặc nil khi còn thiếu.
func (p *swarmParts) add(m swarmManifestMsg) ([]byte, error) {
	if p.parts == nil {
		p.parts, p.total = map[int][]byte{}, m.Parts
	}
	if m.Parts != p.total || m.Parts < 1 || m.Part < 0 || m.Part >= m.Parts || p.parts[m.Part] != nil {
		return nil, errors.New("các phần manifest không khớp nhau")
	}
	if p.size += len(m.Data); p.size > maxSwarmManifest || len(m.Data) == 0 {
		return nil, errors.New("manifest quá lớn hoặc có phần rỗng")
	}
	p.parts[m.Part] = m.Data
	if len(p.parts) < p.total {
		return nil, nil
	}
	var all []byte
	for i := range p.total {
		all = append(all, p.parts[i]...)
	}
	if sum := sha256.Sum256(all); hex.EncodeToString(sum[:]) != m.SHA256 {
		return nil, errors.New("manifest sai SHA-256")
	}
	return all, nil
}
