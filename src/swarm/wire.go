package swarm

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/crypt"
)

// Kết nối mã hoá giữa hai máy trong swarm (docsQ/03-ke-hoach.md mục 4.5).
//
// Bắt tay (A là máy nối tới, B là máy đang nghe):
//
//	A → B:  "croc-swarm-v1" | id A | id B | nonce A      (chưa mã hoá)
//	B → A:  nonce B                                       (chưa mã hoá)
//	hai bên tính khoá phiên từ khoá của cặp A, B và hai nonce
//	A → B, B → A:  khung HELLO đã mã hoá
//
// Giải mã được HELLO nghĩa là bên kia có đúng khoá của cặp, tức đúng là máy đó.
// Sau bắt tay, mỗi khung có dạng:
//
//	[số thứ tự: 8 byte][loại: 1 byte][nội dung]   → AES-256-GCM → comm.Send
//
// Số thứ tự phải tăng đúng 1 mỗi khung, nên kẻ đứng giữa không phát lại, đổi chỗ
// hay bỏ bớt khung được mà không bị phát hiện.

// Các loại khung. Số thứ tự chunk và vị trí đều là 4 byte, big-endian.
const (
	frameHello    byte = iota + 1
	frameBitfield      // toàn bộ chunk đang có; gửi một lần ngay sau HELLO
	frameHave          // một hoặc nhiều chunk vừa có thêm
	frameRequest       // xin một chunk
	framePiece         // [chunk][vị trí trong chunk][≤ 32 KiB dữ liệu]
	frameReject        // không đưa được chunk này
	frameNeed          // tôi đang kẹt, hãy hé lộ thêm (chỉ gửi cho origin)
	framePing          // giữ kết nối
	frameCancel        // không cần chunk này nữa (đã có từ máy khác)
	frameAskStay       // tôi muốn về, bạn ở lại trực thay được không
	frameStayOK        // được, từ giờ tôi trực
	frameStayNo        // không
)

const (
	pieceSize     = 32 << 10
	maxFrameSize  = 64 << 10 // khung lớn nhất sau khi mã hoá
	nonceSize     = 32
	frameHeader   = 9 // số thứ tự + loại
	maxHaveCount  = 4096
	handshakeTime = 5 * time.Second
)

var (
	// errAuth: bên kia không có đúng khoá, hoặc khung bị sửa trên đường.
	errAuth = errors.New("xác thực kết nối swarm thất bại")
	// errProtocol: bên kia gửi thứ không đúng giao thức.
	errProtocol = errors.New("máy kia gửi sai giao thức swarm")
)

type secureConn struct {
	c *comm.Comm

	sendMu        sync.Mutex // nhiều goroutine cùng gửi trên một kết nối
	sealer        cipher.AEAD
	sendSeq       uint64
	plain, sealed []byte // vùng nhớ dùng lại

	// Chỉ một goroutine đọc.
	opener  cipher.AEAD
	recvSeq uint64
}

func newSecureConn(c *comm.Comm, sendKey, recvKey []byte) (*secureConn, error) {
	sealer, err := crypt.NewAESGCM(sendKey)
	if err != nil {
		return nil, err
	}
	opener, err := crypt.NewAESGCM(recvKey)
	if err != nil {
		return nil, err
	}
	return &secureConn{c: c, sealer: sealer, opener: opener}, nil
}

// send mã hoá và gửi một khung. Nội dung là các phần nối lại.
func (s *secureConn) send(kind byte, parts ...[]byte) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	s.plain = binary.BigEndian.AppendUint64(s.plain[:0], s.sendSeq)
	s.plain = append(s.plain, kind)
	for _, part := range parts {
		s.plain = append(s.plain, part...)
	}
	sealed, err := crypt.EncryptAEADTo(s.sealed, s.plain, s.sealer)
	if err != nil {
		return err
	}
	s.sealed = sealed
	s.sendSeq++
	return s.c.Send(sealed)
}

// receive chờ khung tiếp theo, tối đa timeout.
func (s *secureConn) receive(timeout time.Duration) (kind byte, payload []byte, err error) {
	sealed, err := s.c.ReceiveWithDeadlineLimit(time.Now().Add(timeout), maxFrameSize)
	if err != nil {
		return 0, nil, err
	}
	plain, err := crypt.DecryptAEADInPlace(sealed, s.opener)
	if err != nil {
		return 0, nil, errAuth
	}
	if len(plain) < frameHeader || binary.BigEndian.Uint64(plain) != s.recvSeq {
		return 0, nil, fmt.Errorf("%w: sai số thứ tự khung", errAuth)
	}
	s.recvSeq++
	return plain[8], plain[frameHeader:], nil
}

func (s *secureConn) close() { s.c.Close() }

// confirm trao đổi HELLO để hai bên chắc chắn cùng khoá.
func (s *secureConn) confirm() error {
	if err := s.send(frameHello); err != nil {
		return err
	}
	kind, _, err := s.receive(handshakeTime)
	if err != nil {
		return err
	}
	if kind != frameHello {
		return errProtocol
	}
	return nil
}

// receivePlain đọc một tin của bước bắt tay. Khi hai máy gặp nhau qua room trên
// relay, relay gửi gói 1 byte mỗi giây cho máy đang chờ một mình; phải bỏ qua.
func receivePlain(c *comm.Comm, wait time.Duration, limit int) ([]byte, error) {
	deadline := time.Now().Add(wait)
	for {
		data, err := c.ReceiveWithDeadlineLimit(deadline, limit)
		if err != nil || len(data) != 1 || data[0] != 1 {
			return data, err
		}
	}
}

// dialHandshake: phía nối tới. Chờ máy kia trả lời tối đa wait. Lỗi thì người gọi
// phải đóng conn.
func dialHandshake(conn net.Conn, self, peer int, pairKey []byte, wait time.Duration) (*secureConn, error) {
	c := comm.New(conn)
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	hello := []byte(protocolName)
	hello = binary.BigEndian.AppendUint32(hello, uint32(self))
	hello = binary.BigEndian.AppendUint32(hello, uint32(peer))
	if err := c.Send(append(hello, nonce...)); err != nil {
		return nil, err
	}
	reply, err := receivePlain(c, wait, nonceSize)
	if err != nil {
		return nil, err
	}
	if len(reply) != nonceSize {
		return nil, errProtocol
	}
	mine, theirs, err := sessionKeys(pairKey, nonce, reply, self, peer)
	if err != nil {
		return nil, err
	}
	s, err := newSecureConn(c, mine, theirs)
	if err != nil {
		return nil, err
	}
	return s, s.confirm()
}

// acceptHandshake: phía đang nghe. keyOf trả về khoá của cặp với máy id, hoặc
// nil nếu không biết máy đó. Lỗi thì người gọi phải đóng conn.
func acceptHandshake(conn net.Conn, self int, keyOf func(id int) []byte, wait time.Duration) (s *secureConn, peer int, err error) {
	c := comm.New(conn)
	const helloSize = len(protocolName) + 8 + nonceSize
	hello, err := receivePlain(c, wait, helloSize)
	if err != nil {
		return nil, 0, err
	}
	if len(hello) != helloSize || string(hello[:len(protocolName)]) != protocolName {
		return nil, 0, errProtocol
	}
	hello = hello[len(protocolName):]
	peer = int(binary.BigEndian.Uint32(hello))
	pairKey := keyOf(peer)
	if int(binary.BigEndian.Uint32(hello[4:])) != self || peer == self || pairKey == nil {
		return nil, 0, errAuth
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, 0, err
	}
	if err := c.Send(nonce); err != nil {
		return nil, 0, err
	}
	theirs, mine, err := sessionKeys(pairKey, hello[8:], nonce, peer, self)
	if err != nil {
		return nil, 0, err
	}
	if s, err = newSecureConn(c, mine, theirs); err != nil {
		return nil, 0, err
	}
	return s, peer, s.confirm()
}
