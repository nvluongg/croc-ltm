package swarm

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// maxInflight: máy này xin tối đa chừng này chunk cùng lúc, trong đó mỗi máy
	// khác tối đa maxPerPeer.
	maxInflight = 8
	maxPerPeer  = 4
	// maxQueuedRequests: máy khác được xin máy này tối đa chừng này chunk cùng lúc.
	maxQueuedRequests = 16
	// seedWindow: origin hé lộ cho mỗi máy tối đa chừng này chunk chưa tải xong.
	seedWindow = 4
	// relayYield: hai người nhận chờ chừng này rồi mới gặp nhau qua relay.
	relayYield = 300 * time.Millisecond
	// maxPendingHandshakes giới hạn số kết nối lạ đang bắt tay.
	maxPendingHandshakes = 32
)

// Cổng nhận kết nối swarm: thử lần lượt, cùng cách với cổng probe (9040–9049)
// của croc group, để firewall mở sẵn được theo dải.
const (
	FirstPort = 9050
	LastPort  = 9059
)

// Peer là một máy khác trong nhóm.
type Peer struct {
	ID     int
	Origin bool
	Addrs  []string // các địa chỉ "IP:cổng" để thử; rỗng nếu không nối tới được
	Key    []byte   // khoá của cặp (PairKey). BÍ MẬT
	// Relay, nếu khác nil, nối tới máy này qua một điểm hẹn chung (room trên relay
	// của croc). CẢ HAI máy phải cùng gọi; trả về kết nối đã sẵn sàng để bắt tay.
	// Dùng khi hai máy không nối thẳng được với nhau.
	Relay func(ctx context.Context) (net.Conn, error)
	// Group: các máy cùng Group nối thẳng được với nhau. Chỉ origin dùng, để hé lộ
	// mỗi chunk một lần cho mỗi nhóm (Seeder).
	Group int
}

// Config là các thiết lập của một Node.
type Config struct {
	ID    int
	Store *Store
	// Seed: máy này là origin, dùng super-seeding (seeder.go).
	Seed bool
	// Limiter giới hạn tổng tốc độ upload của máy này; nil = không giới hạn. Burst
	// phải từ 32 KiB trở lên (croc.NewUploadLimiter luôn đạt).
	Limiter *rate.Limiter
	// Listener để nhận kết nối; nil thì tự mở một cổng trong FirstPort…LastPort.
	Listener net.Listener
	// OnBadPeer được gọi khi máy peer gửi chunk sai SHA-256. Máy đó đã bị ngắt và
	// không được nối lại.
	OnBadPeer func(peer, chunk int)
	// OnWarning nhận các lỗi không làm dừng việc truyền, ví dụ file nguồn bị sửa.
	OnWarning func(error)
	// OnAskStay: máy peer muốn về và hỏi máy này có trực thay không
	// (docsQ/03-ke-hoach.md mục 4.9). nil = luôn từ chối. Không được chờ lâu.
	OnAskStay func(peer int) bool
	// Tamper sửa dữ liệu ngay trước khi gửi. CHỈ ĐỂ DEMO và test máy gian lận.
	Tamper func(chunk int, data []byte)

	tune tuning // chỉ test đổi
}

// tuning gồm các mốc thời gian và chỗ móc cho test. Giá trị 0 = mặc định.
type tuning struct {
	pingEvery   time.Duration // không có gì để gửi thì ping
	readTimeout time.Duration // không nghe gì thì coi như đứt
	needAfter   time.Duration // không có gì để xin lâu chừng này thì gửi NEED
	stale       time.Duration // xem Seeder
	stall       time.Duration // đã xin mà không nhận được byte nào thì ngắt
	retryMax    time.Duration // khoảng cách lớn nhất giữa hai lần thử nối
	endgame     time.Duration // chờ một chunk lâu chừng này thì xin thêm máy khác
	relayWait   time.Duration // chờ máy kia tới điểm hẹn trên relay
}

func (t *tuning) setDefaults() {
	for _, d := range []struct {
		value    *time.Duration
		fallback time.Duration
	}{
		{&t.pingEvery, 10 * time.Second},
		{&t.readTimeout, 30 * time.Second},
		{&t.needAfter, 2 * time.Second},
		{&t.stale, 15 * time.Second},
		{&t.stall, time.Minute},
		{&t.retryMax, 5 * time.Second},
		{&t.endgame, 3 * time.Second},
		{&t.relayWait, 30 * time.Second},
	} {
		if *d.value == 0 {
			*d.value = d.fallback
		}
	}
}

// Node là một máy trong swarm: nối với các máy khác, tải chunk còn thiếu và phục
// vụ chunk đang có. Tải xong Node vẫn phục vụ tiếp cho tới khi Close.
type Node struct {
	cfg    Config
	tune   tuning
	chunks int
	ln     net.Listener

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	done     chan struct{} // đóng khi đã đủ mọi chunk
	fatal    chan struct{} // đóng khi có lỗi không đi tiếp được (fatalErr)
	fatalErr error

	// mu bảo vệ mọi trường bên dưới. Không giữ mu trong lúc đọc ghi mạng hay ổ đĩa.
	mu       sync.Mutex
	closed   bool
	peers    map[int]*knownPeer
	conns    map[int]*peerConn
	banned   map[int]bool
	picker   *Picker
	seeder   *Seeder   // nil nếu không phải origin
	idle     time.Time // bị kẹt từ lúc nào (updateIdle); zero = đang tải
	lastNeed time.Time // lần gần nhất gửi NEED
	received map[int]int64
	sent     map[int]int64
	arrivals []Arrival // mỗi chunk một lần, theo thứ tự có được
}

// Held là giá trị From của chunk đã có sẵn từ lần tải trước.
const Held = -1

// Arrival cho biết một chunk nhận được từ máy nào.
type Arrival struct {
	Chunk, From int
}

// knownPeer là một máy trong danh sách, kèm goroutine giữ kết nối tới nó.
type knownPeer struct {
	Peer
	stop context.CancelFunc
}

// NewNode mở cổng và bắt đầu nhận kết nối. Gọi SetPeers để biết các máy khác, và
// Close khi dùng xong.
func NewNode(cfg Config) (*Node, error) {
	have := cfg.Store.Have()
	if cfg.Seed && !have.Full() {
		return nil, errors.New("origin phải có đủ dữ liệu")
	}
	ln := cfg.Listener
	if ln == nil {
		var err error
		if ln, err = Listen(); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	n := &Node{
		cfg: cfg, tune: cfg.tune, chunks: have.Len(), ln: ln, ctx: ctx, cancel: cancel,
		done: make(chan struct{}), fatal: make(chan struct{}),
		peers: map[int]*knownPeer{}, conns: map[int]*peerConn{}, banned: map[int]bool{},
		picker:   NewPicker(have, maxPerPeer, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))),
		received: map[int]int64{}, sent: map[int]int64{},
	}
	n.tune.setDefaults()
	if cfg.Seed {
		n.seeder = NewSeeder(n.chunks, seedWindow, n.tune.stale)
	}
	if !cfg.Seed {
		for c := range n.chunks {
			if have.Has(c) {
				n.arrivals = append(n.arrivals, Arrival{c, Held})
			}
		}
	}
	if have.Full() {
		close(n.done)
	}
	n.wg.Go(n.acceptLoop)
	n.wg.Go(n.watch)
	return n, nil
}

// Listen mở cổng nhận kết nối swarm trên mọi card mạng. Gọi trước NewNode khi cần
// báo số cổng cho máy khác sớm hơn; kết nối tới sớm sẽ chờ tới khi có Node.
func Listen() (net.Listener, error) {
	for port := FirstPort; port <= LastPort; port++ {
		if ln, err := net.Listen("tcp", ":"+strconv.Itoa(port)); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", ":0")
}

// Port là cổng đang nhận kết nối.
func (n *Node) Port() int { return n.ln.Addr().(*net.TCPAddr).Port }

// Wait chờ tới khi máy này có đủ mọi chunk, gặp lỗi không đi tiếp được, hoặc ctx
// bị huỷ.
func (n *Node) Wait(ctx context.Context) error {
	select {
	case <-n.done:
		return nil
	case <-n.fatal:
		return n.fatalErr
	case <-n.ctx.Done():
		return net.ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close ngắt mọi kết nối và chờ mọi goroutine thoát. Không đóng Store.
func (n *Node) Close() {
	n.mu.Lock()
	n.closed = true
	conns := make([]*peerConn, 0, len(n.conns))
	for _, p := range n.conns {
		conns = append(conns, p)
	}
	n.mu.Unlock()
	n.cancel()
	n.ln.Close()
	for _, p := range conns {
		p.close()
	}
	n.wg.Wait()
}

// Stats là số liệu tại một thời điểm.
type Stats struct {
	Have, Total int
	Connected   []int         // ID các máy đang nối, tăng dần
	Relayed     []int         // trong đó, các máy nối qua relay
	Received    map[int]int64 // byte đã nhận ĐÚNG từ mỗi máy
	Sent        map[int]int64 // byte đã gửi cho mỗi máy, kể cả phần bị bỏ
	PeerHave    map[int]int   // số chunk mỗi máy đang nối báo là có
}

// Stats trả về số liệu hiện tại.
func (n *Node) Stats() Stats {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := Stats{
		Have: n.picker.mine.Count(), Total: n.chunks,
		Received: make(map[int]int64, len(n.received)), Sent: make(map[int]int64, len(n.sent)), PeerHave: map[int]int{},
	}
	for id, p := range n.conns {
		s.Connected = append(s.Connected, id)
		if p.far {
			s.Relayed = append(s.Relayed, id)
		}
		s.PeerHave[id] = n.picker.peers[id].have.Count()
	}
	slices.Sort(s.Connected)
	slices.Sort(s.Relayed)
	maps.Copy(s.Received, n.received)
	maps.Copy(s.Sent, n.sent)
	return s
}

// Arrivals trả về các chunk có được sau after chunk đầu tiên.
func (n *Node) Arrivals(after int) []Arrival {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.arrivals[min(after, len(n.arrivals)):])
}

// ---------------------------------------------------------------------------
// Danh sách máy và kết nối
// ---------------------------------------------------------------------------

// SetPeers thay danh sách các máy trong nhóm. Máy không còn trong danh sách bị
// ngắt; máy mới được nối tới.
func (n *Node) SetPeers(peers []Peer) error {
	wanted := map[int]Peer{}
	for _, p := range peers {
		if p.ID == n.cfg.ID || p.ID < 0 || len(p.Key) != KeySize {
			return fmt.Errorf("máy #%d trong danh sách không hợp lệ", p.ID)
		}
		p.Addrs = slices.Clone(p.Addrs)
		wanted[p.ID] = p
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return net.ErrClosed
	}
	for id, old := range n.peers {
		p, keep := wanted[id]
		if keep && slices.Equal(p.Key, old.Key) && slices.Equal(p.Addrs, old.Addrs) &&
			p.Origin == old.Origin && (p.Relay == nil) == (old.Relay == nil) {
			old.Group = p.Group
			delete(wanted, id) // không đổi gì
			continue
		}
		old.stop()
		delete(n.peers, id)
		if conn := n.conns[id]; conn != nil && (!keep || !slices.Equal(p.Key, old.Key)) {
			conn.close()
		}
	}
	for id, p := range wanted {
		ctx, stop := context.WithCancel(n.ctx)
		n.peers[id] = &knownPeer{Peer: p, stop: stop}
		if len(p.Addrs) > 0 {
			n.wg.Go(func() { n.keepConnected(ctx, p) })
		}
		if p.Relay != nil {
			n.wg.Go(func() { n.keepRelayed(ctx, p) })
		}
	}
	if n.seeder != nil {
		for id, p := range n.peers {
			n.seeder.SetGroup(id, p.Group)
		}
		n.revealAll() // nhóm đổi thì có thể có chunk mới để hé lộ
	}
	return nil
}

// keepConnected nối tới máy p và nối lại mỗi khi đứt.
//
// Cả hai máy cùng thử nối tới nhau, vì có khi chỉ một chiều nối được (NAT,
// firewall). Máy có ID lớn hơn chờ một chút trước, để thường chỉ có một kết nối.
func (n *Node) keepConnected(ctx context.Context, p Peer) {
	const firstRetry = 200 * time.Millisecond
	delay := time.Duration(0)
	if n.cfg.ID > p.ID {
		delay = 300 * time.Millisecond
	}
	retry := firstRetry
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		n.mu.Lock()
		connected, banned := n.conns[p.ID] != nil, n.banned[p.ID]
		n.mu.Unlock()
		if banned {
			return
		}
		if connected {
			delay, retry = firstRetry, firstRetry
			continue
		}
		if conn := n.dialAny(ctx, p); conn != nil {
			n.start(newPeerConn(n, p.ID, n.cfg.ID, conn))
		}
		delay = retry
		retry = min(2*retry, n.tune.retryMax)
	}
}

// keepRelayed giữ kết nối tới máy p qua điểm hẹn trên relay. Hai máy cùng tới
// room; máy có ID nhỏ hơn đóng vai "nối tới" khi bắt tay.
func (n *Node) keepRelayed(ctx context.Context, p Peer) {
	if !p.Origin && !n.cfg.Seed {
		// Relay giới hạn số lần vào room: nhường các cặp có origin vào trước, vì
		// thiếu chúng thì cả mạng này không nhận được gì.
		select {
		case <-ctx.Done():
			return
		case <-time.After(relayYield):
		}
	}
	for {
		n.mu.Lock()
		connected, banned := n.conns[p.ID] != nil, n.banned[p.ID]
		n.mu.Unlock()
		if banned {
			return
		}
		if !connected {
			if s := n.meet(ctx, p); s != nil {
				conn := newPeerConn(n, p.ID, min(n.cfg.ID, p.ID), s)
				conn.far = true
				n.start(conn)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(time.Second, n.tune.retryMax)):
		}
	}
}

func (n *Node) meet(ctx context.Context, p Peer) *secureConn {
	conn, err := p.Relay(ctx)
	if err != nil {
		return nil
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	var s *secureConn
	id := p.ID
	if n.cfg.ID < p.ID {
		s, err = dialHandshake(conn, n.cfg.ID, p.ID, p.Key, n.tune.relayWait)
	} else {
		s, id, err = acceptHandshake(conn, n.cfg.ID, n.keyOf, n.tune.relayWait)
	}
	if !stop() || err != nil || id != p.ID {
		conn.Close()
		return nil
	}
	return s
}

// dialAny thử mọi địa chỉ của máy p cùng lúc, dùng địa chỉ bắt tay xong trước.
func (n *Node) dialAny(ctx context.Context, p Peer) *secureConn {
	ctx, cancel := context.WithTimeout(ctx, handshakeTime)
	defer cancel()
	results := make(chan *secureConn, len(p.Addrs))
	for _, addr := range p.Addrs {
		go func() {
			var dialer net.Dialer
			conn, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				results <- nil
				return
			}
			// Bị huỷ giữa lúc bắt tay (địa chỉ khác đã xong): đóng để thoát ngay.
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			s, err := dialHandshake(conn, n.cfg.ID, p.ID, p.Key, handshakeTime)
			if !stop() || err != nil {
				conn.Close()
				s = nil
			}
			results <- s
		}()
	}
	var chosen *secureConn
	for range p.Addrs {
		s := <-results
		switch {
		case s == nil:
		case chosen == nil:
			chosen = s
			cancel()
		default:
			s.close()
		}
	}
	return chosen
}

func (n *Node) acceptLoop() {
	pending := make(chan struct{}, maxPendingHandshakes)
	for {
		conn, err := n.ln.Accept()
		if err != nil {
			if n.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond) // ví dụ tạm hết chỗ mở file
			continue
		}
		select {
		case pending <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		n.wg.Go(func() {
			defer func() { <-pending }()
			stop := context.AfterFunc(n.ctx, func() { conn.Close() })
			defer stop()
			s, id, err := acceptHandshake(conn, n.cfg.ID, n.keyOf, handshakeTime)
			if err != nil {
				conn.Close()
				return
			}
			n.start(newPeerConn(n, id, id, s))
		})
	}
}

func (n *Node) keyOf(id int) []byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	if p := n.peers[id]; p != nil && !n.banned[id] {
		return p.Key
	}
	return nil
}

// start đưa một kết nối vừa bắt tay xong vào sử dụng.
func (n *Node) start(p *peerConn) {
	if !n.attach(p) {
		p.close()
		return
	}
	n.wg.Go(func() {
		err := p.run()
		n.detach(p)
		if errors.Is(err, errAuth) || errors.Is(err, errProtocol) {
			n.warn(fmt.Errorf("ngắt máy #%d: %w", p.id, err))
		}
	})
}

// attach đăng ký kết nối mới. Hai máy cùng nối tới nhau sẽ tạo ra hai kết nối;
// cả hai phía đều giữ kết nối do máy có ID NHỎ HƠN mở, nên luôn giữ cùng một cái.
func (n *Node) attach(p *peerConn) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	known := n.peers[p.id]
	if n.closed || known == nil || n.banned[p.id] {
		return false
	}
	if old := n.conns[p.id]; old != nil {
		if keep := min(n.cfg.ID, p.id); old.dialer == keep && p.dialer != keep {
			return false
		}
		n.forget(old)
		old.close()
	}
	n.conns[p.id] = p
	p.lastPiece = time.Now()
	n.picker.AddPeer(p.id, known.Origin)
	n.picker.SetFar(p.id, p.far)
	if n.seeder != nil {
		n.seeder.PeerJoined(p.id, n.peers[p.id].Group)
		n.reveal(p, false)
	} else {
		p.enqueue(frameBitfield, n.cfg.Store.Have().Bytes())
		// Bắt đầu tính giờ "không có gì để xin" ngay từ đây: origin có thể không hé
		// lộ chunk nào vì các máy khác đã giữ đủ, và máy này phải tự gửi NEED.
		n.fill()
	}
	return true
}

// forget xoá kết nối khỏi mọi bảng. Người gọi giữ mu.
func (n *Node) forget(p *peerConn) {
	delete(n.conns, p.id)
	n.picker.RemovePeer(p.id)
	if n.seeder != nil {
		n.seeder.PeerLeft(p.id)
	}
}

// detach được gọi khi kết nối đã đứt.
func (n *Node) detach(p *peerConn) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.conns[p.id] != p {
		return // đã được thay bằng kết nối khác
	}
	n.forget(p)
	if n.seeder != nil {
		// Chunk mà chỉ máy vừa rớt giữ phải được hé lộ lại cho máy khác.
		n.revealAll()
	}
	n.fill()
}

// ---------------------------------------------------------------------------
// Trao đổi chunk
// ---------------------------------------------------------------------------

// fill xin thêm chunk cho tới khi đủ maxInflight. Người gọi giữ mu.
func (n *Node) fill() {
	for n.picker.Inflight() < maxInflight {
		chunk, id, ok := n.picker.Pick()
		if !ok {
			break
		}
		n.request(id, chunk)
	}
	n.updateIdle(time.Now())
}

// updateIdle: máy này có đang kẹt không, tức không xin được gì, hoặc chỉ còn chờ
// các máy rất chậm. Kẹt đủ lâu thì watch gửi NEED cho origin. Người gọi giữ mu.
func (n *Node) updateIdle(now time.Time) {
	switch {
	case n.picker.mine.Full() || !n.picker.OnlySlow():
		n.idle = time.Time{}
	case n.idle.IsZero():
		n.idle = now
	}
}

// request xin chunk từ máy id. Người gọi giữ mu.
func (n *Node) request(id, chunk int) {
	p := n.conns[id]
	now := time.Now()
	if n.picker.peers[id].inflight == 0 {
		p.lastPiece = now
	}
	p.askedAt[chunk] = now
	n.picker.Requested(id, chunk)
	p.enqueueChunk(frameRequest, chunk)
}

// reveal cho máy p biết thêm vài chunk (chỉ origin), trả về số chunk. Người gọi giữ mu.
func (n *Node) reveal(p *peerConn, need bool) int {
	chunks := n.seeder.Reveal(p.id, time.Now(), need)
	for _, chunk := range chunks {
		p.enqueueChunk(frameHave, chunk)
	}
	return len(chunks)
}

// revealAll xét lại mọi máy. Máy được ưu tiên đã đầy chỗ thì tới lượt máy đang phải
// chờ, nên lặp tới khi không hé lộ thêm được gì. Người gọi giữ mu.
func (n *Node) revealAll() {
	for more := true; more; {
		more = false
		for _, p := range n.conns {
			more = n.reveal(p, false) > 0 || more
		}
	}
}

func (n *Node) onHave(p *peerConn, chunks []int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.conns[p.id] != p {
		return
	}
	for _, c := range chunks {
		n.picker.PeerHas(p.id, c)
		if n.seeder != nil {
			n.seeder.PeerHas(p.id, c)
		}
	}
	if n.seeder != nil {
		// Máy p vừa có chunk của máy khác thì máy khác đó cũng được hé lộ tiếp.
		n.revealAll()
		return
	}
	n.fill()
}

func (n *Node) onNeed(p *peerConn) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.seeder != nil && n.conns[p.id] == p {
		n.reveal(p, true)
	}
}

func (n *Node) onReject(p *peerConn, chunk int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if p.ignored[chunk] {
		delete(p.ignored, chunk) // máy kia xác nhận đã huỷ
		return
	}
	if n.conns[p.id] == p {
		delete(p.askedAt, chunk)
		n.picker.Finished(p.id, chunk, false)
		n.fill()
	}
}

type pieceState int

const (
	pieceUnasked pieceState = iota // chưa từng xin: máy kia sai giao thức
	pieceWanted
	pieceIgnored // đã xin rồi huỷ
)

// expecting: phần dữ liệu vừa tới từ máy p thuộc loại nào. last = đây là phần
// cuối của chunk. Cũng ghi nhận máy p còn đang gửi dữ liệu.
func (n *Node) expecting(p *peerConn, chunk int, last bool) pieceState {
	n.mu.Lock()
	defer n.mu.Unlock()
	p.lastPiece = time.Now()
	if p.ignored[chunk] {
		if last {
			delete(p.ignored, chunk)
		}
		return pieceIgnored
	}
	if n.conns[p.id] == p && n.picker.RequestedFrom(p.id, chunk) {
		return pieceWanted
	}
	return pieceUnasked
}

// onChunk: đã nhận đủ byte của một chunk. Kiểm tra, ghi, rồi báo cho mọi máy.
func (n *Node) onChunk(p *peerConn, chunk int, data []byte) error {
	err := n.cfg.Store.WriteChunk(chunk, data)
	if errors.Is(err, ErrBadChunk) {
		n.Ban(p.id)
		if n.cfg.OnBadPeer != nil {
			n.cfg.OnBadPeer(p.id, chunk)
		}
		return err
	}
	if err != nil {
		n.fail(err) // ổ đĩa đầy, không ghi được...
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.picker.mine.Has(chunk) {
		n.arrivals = append(n.arrivals, Arrival{chunk, p.id})
	}
	if n.conns[p.id] != p {
		// Kết nối vừa bị thay thế: chunk đã ghi rồi nên vẫn phải ghi nhận.
		n.picker.Got(chunk)
	} else {
		now := time.Now()
		n.picker.Measured(p.id, now.Sub(p.waitingSince(p.askedAt[chunk])).Seconds())
		p.lastChunk = now
		delete(p.askedAt, chunk)
		n.picker.Finished(p.id, chunk, true)
	}
	// Chunk này còn được xin từ máy khác (endgame): báo máy đó khỏi gửi.
	for _, id := range n.picker.CancelOthers(chunk) {
		other := n.conns[id]
		delete(other.askedAt, chunk)
		other.ignored[chunk] = true
		other.enqueueChunk(frameCancel, chunk)
	}
	n.received[p.id] += int64(len(data))
	for _, other := range n.conns {
		other.enqueueChunk(frameHave, chunk)
	}
	if n.picker.mine.Full() {
		select {
		case <-n.done:
		default:
			close(n.done)
		}
	}
	n.fill()
	return nil
}

// Ban ngắt máy id và không bao giờ nối lại. Node tự gọi khi nhận chunk sai; origin
// gọi thêm khi các thành viên báo về một máy gian lận.
func (n *Node) Ban(id int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.banned[id] = true
	if p := n.conns[id]; p != nil {
		p.close()
	}
}

func (n *Node) fail(err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fatalErr == nil {
		n.fatalErr = err
		close(n.fatal)
	}
}

func (n *Node) warn(err error) {
	if n.cfg.OnWarning != nil {
		n.cfg.OnWarning(err)
	}
}

func (n *Node) countSent(id, bytes int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent[id] += int64(bytes)
}

// watch xử lý những việc chỉ nhận ra được theo thời gian: máy này bị kẹt, hoặc
// một máy khác nhận yêu cầu mà không gửi gì.
func (n *Node) watch() {
	ticker := time.NewTicker(min(n.tune.needAfter, n.tune.stall, n.tune.endgame) / 4)
	defer ticker.Stop()
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
		}
		n.checkTimers(time.Now())
	}
}

func (n *Node) checkTimers(now time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id, p := range n.conns {
		for _, at := range p.askedAt {
			n.picker.StillWaiting(id, now.Sub(p.waitingSince(at)).Seconds())
		}
	}
	n.updateIdle(now)
	if !n.idle.IsZero() && now.Sub(n.idle) >= n.tune.needAfter {
		n.askOrigin(now)
	}
	n.moveFromSlowPeers(now)
	n.endgame(now)
	for id, p := range n.conns {
		if n.picker.peers[id].inflight > 0 && now.Sub(p.lastPiece) >= n.tune.stall {
			p.close() // detach sẽ xin lại các chunk đó từ máy khác
		}
	}
}

// moveFromSlowPeers: chunk đang chờ một máy chậm mà máy khác đưa được nhanh hơn hẳn
// thì xin thêm từ máy đó; chunk nào tới trước thì lấy, bên kia được báo huỷ. Khác
// endgame ở chỗ không đợi tới cuối lần tải. Người gọi giữ mu.
func (n *Node) moveFromSlowPeers(now time.Time) {
	for chunk, asked := range n.picker.requested {
		// Mọi máy đang được xin chunk này đều phải chậm: có khi đã chuyển một lần
		// nhưng lại gặp một máy chậm khác.
		waited, fastest := time.Duration(math.MaxInt64), math.Inf(1)
		for _, id := range asked {
			waited = min(waited, now.Sub(n.conns[id].askedAt[chunk]))
			fastest = min(fastest, n.picker.slowness[id])
		}
		if waited < n.tune.endgame/3 {
			continue
		}
		other, ok := n.picker.PickAgain(chunk)
		// Phải nhanh hơn ít nhất hai lần, vì phần máy chậm đã gửi sẽ bị bỏ; khi mọi
		// máy cùng chậm như nhau thì xin lại chỉ tốn thêm. Máy chưa đo thì cứ thử.
		if ok && 2*n.picker.waitFor(other) < fastest {
			n.request(other, chunk)
		}
	}
}

// endgame: cuối lần tải, vài chunk cuối có thể nằm ở một máy rất chậm. Chunk nào
// chờ quá lâu thì xin thêm từ một máy khác; chunk nào tới trước thì lấy, bên còn
// lại được báo huỷ. Chỉ làm khi không còn gì khác để xin. Người gọi giữ mu.
func (n *Node) endgame(now time.Time) {
	if n.picker.Inflight() == 0 || n.picker.Inflight() >= maxInflight {
		return
	}
	stuck := false
	for id, p := range n.conns {
		for chunk, at := range p.askedAt {
			if now.Sub(at) < n.tune.endgame || len(n.picker.requested[chunk]) > 1 {
				continue
			}
			if other, ok := n.picker.PickAgain(chunk); ok && other != id {
				n.request(other, chunk)
			} else {
				stuck = true // không máy nào khác báo có chunk này
			}
		}
	}
	if stuck {
		n.askOrigin(now)
	}
}

// askOrigin gửi NEED cho origin, không dày hơn một lần mỗi needAfter. Người gọi
// giữ mu.
func (n *Node) askOrigin(now time.Time) {
	if now.Sub(n.lastNeed) < n.tune.needAfter {
		return
	}
	n.lastNeed = now
	for id, p := range n.conns {
		if n.peers[id] != nil && n.peers[id].Origin {
			p.enqueue(frameNeed, nil)
		}
	}
}

// ---------------------------------------------------------------------------
// Nhờ trực thay (docsQ/03-ke-hoach.md mục 4.9)
// ---------------------------------------------------------------------------

// AskStay hỏi máy peer có ở lại trực thay không. Trả về true khi máy đó đã nhận
// lời; từ lúc đó nó tự coi mình là máy trực.
func (n *Node) AskStay(ctx context.Context, peer int) bool {
	n.mu.Lock()
	p := n.conns[peer]
	if p == nil || p.stay != nil {
		n.mu.Unlock()
		return false
	}
	answer := make(chan bool, 1)
	p.stay = answer
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		p.stay = nil
		n.mu.Unlock()
	}()
	p.enqueue(frameAskStay, nil)
	select {
	case ok := <-answer:
		return ok
	case <-p.ctx.Done():
		return false
	case <-ctx.Done():
		return false
	}
}

func (n *Node) onAskStay(p *peerConn) {
	kind := frameStayNo
	if n.cfg.OnAskStay != nil && n.cfg.OnAskStay(p.id) {
		kind = frameStayOK
	}
	p.enqueue(kind, nil)
}

func (n *Node) onStayAnswer(p *peerConn, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if p.stay != nil {
		select {
		case p.stay <- ok:
		default:
		}
	}
}
