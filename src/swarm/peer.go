package swarm

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"
)

// peerConn là một kết nối đang hoạt động với một máy khác. Mỗi kết nối dùng được
// cả hai chiều: vừa xin chunk vừa phục vụ chunk. Có ba goroutine:
//
//   - readLoop: đọc mọi khung, ghép các PIECE thành chunk.
//   - controlLoop: gửi các khung nhỏ (HAVE, REQUEST, REJECT, NEED, PING).
//   - serveLoop: đọc chunk từ ổ đĩa và gửi PIECE, theo giới hạn upload.
//
// Tách controlLoop khỏi serveLoop để tin nhỏ không phải chờ giới hạn upload.
type peerConn struct {
	node   *Node
	id     int
	dialer int  // máy nào đã mở kết nối này
	far    bool // kết nối đi qua relay
	conn   *secureConn

	ctx    context.Context
	cancel context.CancelFunc

	queueMu sync.Mutex
	queue   []controlFrame
	wake    chan struct{} // báo controlLoop có khung mới

	serve chan int // các chunk máy kia đang xin

	partial map[int][]byte // chunk đang nhận dở; chỉ readLoop dùng

	// canceled: chunk mà MÁY KIA không cần nữa (queueMu bảo vệ).
	canceled map[int]bool

	// Các trường dưới do node.mu bảo vệ.
	lastPiece time.Time
	lastChunk time.Time         // lần gần nhất nhận xong một chunk
	askedAt   map[int]time.Time // chunk đang xin → lúc xin
	// ignored: chunk máy này đã huỷ nhưng máy kia có thể đang gửi dở; bỏ qua cho
	// tới phần cuối cùng, hoặc tới khi máy kia xác nhận bằng REJECT.
	ignored map[int]bool
	stay    chan bool // chờ trả lời ASK_STAY; nil nếu không hỏi
}

type controlFrame struct {
	kind    byte
	payload []byte
}

func newPeerConn(n *Node, id, dialer int, conn *secureConn) *peerConn {
	ctx, cancel := context.WithCancel(n.ctx)
	return &peerConn{
		node: n, id: id, dialer: dialer, conn: conn, ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1), serve: make(chan int, maxQueuedRequests), partial: map[int][]byte{},
		canceled: map[int]bool{}, askedAt: map[int]time.Time{}, ignored: map[int]bool{},
	}
}

// close ngắt kết nối; các goroutine tự thoát theo. Gọi nhiều lần được.
func (p *peerConn) close() {
	p.cancel()
	p.conn.close()
}

// run chạy tới khi kết nối đứt, rồi trả về lý do.
func (p *peerConn) run() error {
	var workers sync.WaitGroup
	var controlErr, serveErr error
	workers.Go(func() { controlErr = p.controlLoop(); p.close() })
	workers.Go(func() { serveErr = p.serveLoop(); p.close() })
	readErr := p.readLoop()
	p.close()
	workers.Wait()
	// Khi một goroutine đóng kết nối, các goroutine khác chỉ thấy "kết nối đã
	// đóng"; lấy lý do gốc nếu có.
	for _, err := range []error{readErr, controlErr, serveErr} {
		if errors.Is(err, errAuth) || errors.Is(err, errProtocol) || errors.Is(err, ErrBadChunk) {
			return err
		}
	}
	return readErr
}

// enqueue xếp một khung nhỏ vào hàng gửi. Không bao giờ chờ, nên gọi được khi
// đang giữ node.mu.
func (p *peerConn) enqueue(kind byte, payload []byte) {
	p.queueMu.Lock()
	// Gộp các HAVE liền nhau vào một khung: lúc cao điểm có rất nhiều HAVE.
	last := len(p.queue) - 1
	if kind == frameHave && last >= 0 && p.queue[last].kind == frameHave && len(p.queue[last].payload) < 4*(maxHaveCount-1) {
		p.queue[last].payload = append(p.queue[last].payload, payload...)
	} else {
		p.queue = append(p.queue, controlFrame{kind, payload})
	}
	p.queueMu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *peerConn) enqueueChunk(kind byte, chunk int) {
	p.enqueue(kind, binary.BigEndian.AppendUint32(nil, uint32(chunk)))
}

// takeCancel: máy kia đã huỷ chunk này chưa. Có thì xoá dấu và trả về true.
func (p *peerConn) takeCancel(chunk int) bool {
	p.queueMu.Lock()
	defer p.queueMu.Unlock()
	was := p.canceled[chunk]
	delete(p.canceled, chunk)
	return was
}

func (p *peerConn) controlLoop() error {
	ping := time.NewTicker(p.node.tune.pingEvery)
	defer ping.Stop()
	for {
		p.queueMu.Lock()
		frames := p.queue
		p.queue = nil
		p.queueMu.Unlock()
		for _, f := range frames {
			if err := p.conn.send(f.kind, f.payload); err != nil {
				return err
			}
		}
		select {
		case <-p.wake:
		case <-ping.C:
			if err := p.conn.send(framePing); err != nil {
				return err
			}
		case <-p.ctx.Done():
			return p.ctx.Err()
		}
	}
}

func (p *peerConn) serveLoop() error {
	var buffer []byte
	for {
		var chunk int
		select {
		case chunk = <-p.serve:
		case <-p.ctx.Done():
			return p.ctx.Err()
		}
		if p.takeCancel(chunk) {
			p.enqueueChunk(frameReject, chunk)
			continue
		}
		data, err := p.node.cfg.Store.ReadChunk(chunk, buffer)
		if err != nil {
			if errors.Is(err, ErrDiskChanged) {
				p.node.warn(err)
			}
			p.enqueueChunk(frameReject, chunk)
			continue
		}
		buffer = data
		if p.node.cfg.Tamper != nil {
			p.node.cfg.Tamper(chunk, data)
		}
		if err := p.sendChunk(chunk, data); err != nil {
			return err
		}
	}
}

func (p *peerConn) sendChunk(chunk int, data []byte) error {
	var header [8]byte
	binary.BigEndian.PutUint32(header[:], uint32(chunk))
	for offset := 0; offset < len(data); offset += pieceSize {
		if p.takeCancel(chunk) {
			p.enqueueChunk(frameReject, chunk)
			return nil
		}
		piece := data[offset:min(offset+pieceSize, len(data))]
		if limiter := p.node.cfg.Limiter; limiter != nil {
			if err := limiter.WaitN(p.ctx, len(piece)); err != nil {
				return err
			}
		}
		binary.BigEndian.PutUint32(header[4:], uint32(offset))
		if err := p.conn.send(framePiece, header[:], piece); err != nil {
			return err
		}
		p.node.countSent(p.id, len(piece))
	}
	return nil
}

func (p *peerConn) readLoop() error {
	for {
		kind, payload, err := p.conn.receive(p.node.tune.readTimeout)
		if err != nil {
			return err
		}
		if err := p.handle(kind, payload); err != nil {
			return err
		}
	}
}

// chunkNumbers đọc danh sách số thứ tự chunk và kiểm tra từng số.
func (p *peerConn) chunkNumbers(payload []byte) ([]int, error) {
	if len(payload) == 0 || len(payload)%4 != 0 {
		return nil, fmt.Errorf("%w: danh sách chunk dài %d byte", errProtocol, len(payload))
	}
	chunks := make([]int, 0, len(payload)/4)
	for ; len(payload) > 0; payload = payload[4:] {
		c := binary.BigEndian.Uint32(payload)
		if c >= uint32(p.node.chunks) {
			return nil, fmt.Errorf("%w: không có chunk %d", errProtocol, c)
		}
		chunks = append(chunks, int(c))
	}
	return chunks, nil
}

func (p *peerConn) handle(kind byte, payload []byte) error {
	switch kind {
	case framePing:
		return nil
	case frameNeed:
		p.node.onNeed(p)
		return nil
	case frameAskStay:
		p.node.onAskStay(p)
		return nil
	case frameStayOK, frameStayNo:
		p.node.onStayAnswer(p, kind == frameStayOK)
		return nil
	case framePiece:
		return p.onPiece(payload)
	case frameBitfield:
		have, err := ParseBitfield(payload, p.node.chunks)
		if err != nil {
			return fmt.Errorf("%w: %w", errProtocol, err)
		}
		var chunks []int
		for c := range have.Len() {
			if have.Has(c) {
				chunks = append(chunks, c)
			}
		}
		p.node.onHave(p, chunks)
		return nil
	case frameHave:
		chunks, err := p.chunkNumbers(payload)
		if err != nil {
			return err
		}
		p.node.onHave(p, chunks)
		return nil
	case frameRequest, frameReject, frameCancel:
		chunks, err := p.chunkNumbers(payload)
		if err != nil {
			return err
		}
		if len(chunks) != 1 {
			return fmt.Errorf("%w: chỉ được nêu một chunk", errProtocol)
		}
		switch kind {
		case frameReject:
			delete(p.partial, chunks[0])
			p.node.onReject(p, chunks[0])
			return nil
		case frameCancel:
			p.queueMu.Lock()
			p.canceled[chunks[0]] = true
			p.queueMu.Unlock()
			return nil
		}
		p.takeCancel(chunks[0]) // dấu huỷ cũ không áp cho yêu cầu mới
		select {
		case p.serve <- chunks[0]:
			return nil
		default:
			return fmt.Errorf("%w: xin quá nhiều chunk cùng lúc", errProtocol)
		}
	default:
		return fmt.Errorf("%w: khung loại %d", errProtocol, kind)
	}
}

// onPiece ghép một phần của chunk. Bên gửi gửi lần lượt từ đầu chunk, và TCP giữ
// đúng thứ tự, nên vị trí phải luôn khớp với số byte đã nhận.
func (p *peerConn) onPiece(payload []byte) error {
	if len(payload) <= 8 {
		return fmt.Errorf("%w: PIECE rỗng", errProtocol)
	}
	chunk, offset, data := binary.BigEndian.Uint32(payload), binary.BigEndian.Uint32(payload[4:]), payload[8:]
	if chunk >= uint32(p.node.chunks) {
		return fmt.Errorf("%w: không có chunk %d", errProtocol, chunk)
	}
	c := int(chunk)
	_, length := p.node.cfg.Store.Manifest().ChunkRange(c)
	switch p.node.expecting(p, c, int64(offset)+int64(len(data)) >= length) {
	case pieceUnasked:
		return fmt.Errorf("%w: gửi chunk %d mà không ai xin", errProtocol, chunk)
	case pieceIgnored:
		delete(p.partial, c)
		return nil
	}
	got := p.partial[c]
	if int64(offset) != int64(len(got)) || int64(len(got)+len(data)) > length {
		return fmt.Errorf("%w: PIECE sai vị trí", errProtocol)
	}
	if got == nil {
		got = make([]byte, 0, length)
	}
	got = append(got, data...)
	if int64(len(got)) < length {
		p.partial[c] = got
		return nil
	}
	delete(p.partial, c)
	return p.node.onChunk(p, c, got)
}

// waitingSince: chunk xin lúc askedAt thực sự được gửi từ khi nào. Máy kia gửi lần
// lượt, nên chỉ bắt đầu tính từ lúc nó đưa xong chunk trước. Người gọi giữ node.mu.
func (p *peerConn) waitingSince(askedAt time.Time) time.Time {
	if p.lastChunk.After(askedAt) {
		return p.lastChunk
	}
	return askedAt
}
