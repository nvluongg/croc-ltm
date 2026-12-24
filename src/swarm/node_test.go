package swarm

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/receivefs"
	"golang.org/x/time/rate"
)

// fastTuning rút ngắn các mốc thời gian để test chạy nhanh.
var fastTuning = tuning{
	pingEvery: 100 * time.Millisecond, readTimeout: 2 * time.Second, needAfter: 200 * time.Millisecond,
	stale: 500 * time.Millisecond, stall: 2 * time.Second, retryMax: 300 * time.Millisecond,
	endgame: 500 * time.Millisecond, relayWait: 2 * time.Second,
}

// testSwarm là một nhóm máy trên 127.0.0.1. Máy 0 là origin.
type testSwarm struct {
	t      *testing.T
	files  []testFile
	m      *Manifest
	src    []SourceFile
	master []byte
	nodes  map[int]*Node
	roots  map[int]*receivefs.Root
	stores map[int]*Store
	// reach(from, to): máy from có địa chỉ của máy to để nối tới không.
	reach func(from, to int) bool
	// group(id): cụm mạng của máy id, origin dùng để hé lộ chunk. nil = chung một cụm.
	group func(id int) int

	mu  sync.Mutex
	bad map[int][]int // máy báo → các máy bị báo gửi chunk sai
}

func newTestSwarm(t *testing.T, files []testFile, members int, change func(id int, cfg *Config)) *testSwarm {
	t.Helper()
	m, src := buildManifest(t, files, "trong")
	g := &testSwarm{
		t: t, files: files, m: m, src: src, master: testMaster(t), nodes: map[int]*Node{},
		roots: map[int]*receivefs.Root{}, stores: map[int]*Store{}, bad: map[int][]int{},
		reach: func(from, to int) bool { return true },
	}
	for id := 0; id <= members; id++ {
		g.add(id, change)
	}
	return g
}

func (g *testSwarm) add(id int, change func(id int, cfg *Config)) {
	g.t.Helper()
	cfg := Config{ID: id, Seed: id == 0, tune: fastTuning}
	if id == 0 {
		cfg.Store = openSource(g.t, g.src, g.m)
	} else {
		g.roots[id] = openRoot(g.t)
		cfg.Store = createStore(g.t, g.roots[id], g.m)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		g.t.Fatal(err)
	}
	cfg.Listener = ln
	cfg.OnBadPeer = func(peer, chunk int) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.bad[id] = append(g.bad[id], peer)
	}
	if change != nil {
		change(id, &cfg)
	}
	n, err := NewNode(cfg)
	if err != nil {
		g.t.Fatal(err)
	}
	g.nodes[id], g.stores[id] = n, cfg.Store
	g.t.Cleanup(n.Close)
}

// connect gửi danh sách máy hiện tại cho mọi máy.
func (g *testSwarm) connect() {
	g.t.Helper()
	for id, n := range g.nodes {
		var peers []Peer
		for other, o := range g.nodes {
			if other == id {
				continue
			}
			p := Peer{ID: other, Origin: other == 0, Key: PairKey(g.master, id, other)}
			if g.group != nil {
				p.Group = g.group(other)
			}
			if g.reach(id, other) {
				p.Addrs = []string{"127.0.0.1:" + strconv.Itoa(o.Port())}
			}
			peers = append(peers, p)
		}
		if err := n.SetPeers(peers); err != nil {
			g.t.Fatal(err)
		}
	}
}

// wait chờ các máy cho trước nhận đủ, rồi hoàn tất và so từng file.
func (g *testSwarm) wait(ids ...int) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, id := range ids {
		if err := g.nodes[id].Wait(ctx); err != nil {
			for other, n := range g.nodes {
				g.t.Logf("máy %d: %+v", other, n.Stats())
			}
			g.t.Fatalf("máy %d: %v", id, err)
		}
		if err := g.stores[id].Finish(ctx, false); err != nil {
			g.t.Fatalf("máy %d: %v", id, err)
		}
		checkReceived(g.t, g.roots[id], g.files)
	}
}

// uploaded là số lần cỡ file mà máy id đã upload.
func (g *testSwarm) uploaded(id int) float64 {
	var total int64
	for _, bytes := range g.nodes[id].Stats().Sent {
		total += bytes
	}
	return float64(total) / float64(g.m.Size)
}

func oneFile(chunks int) []testFile {
	return []testFile{{"phim.mp4", randomBytes(uint64(chunks), chunks*int(MinChunkSize)-1234)}}
}

func TestNodesShareFile(t *testing.T) {
	g := newTestSwarm(t, oneFile(60), 3, nil)
	g.connect()
	g.wait(1, 2, 3)
	fromMembers := int64(0)
	for id := 1; id <= 3; id++ {
		for from, bytes := range g.nodes[id].Stats().Received {
			if from != 0 {
				fromMembers += bytes
			}
		}
	}
	t.Logf("origin upload %.2f lần cỡ file; %.2f lần lấy từ thành viên khác", g.uploaded(0), float64(fromMembers)/float64(g.m.Size))
	if up := g.uploaded(0); up > 1.3 {
		t.Errorf("origin upload %.2f lần cỡ file", up)
	}
	if fromMembers < g.m.Size {
		t.Errorf("chỉ %d byte lấy từ thành viên khác", fromMembers)
	}
}

func TestNodesShareFolder(t *testing.T) {
	g := newTestSwarm(t, append(folder(), manyFiles(120, 40_000)...), 4, nil)
	g.connect()
	g.wait(1, 2, 3, 4)
}

func TestNodeWithNothingToDownload(t *testing.T) {
	g := newTestSwarm(t, []testFile{{"rong.txt", nil}}, 1, nil)
	g.connect()
	g.wait(1)
}

// Chỉ một chiều nối được: thành viên nối tới origin, và ID nhỏ nối tới ID lớn.
func TestNodesWithOneWayReachability(t *testing.T) {
	g := newTestSwarm(t, oneFile(30), 3, nil)
	g.reach = func(from, to int) bool { return to == 0 || (from != 0 && from > to) }
	g.connect()
	g.wait(1, 2, 3)
	if got := g.nodes[1].Stats().Connected; !slices.Equal(got, []int{0, 2, 3}) {
		t.Errorf("máy 1 nối với %v", got)
	}
}

// Máy 1 chỉ nối được với origin.
func TestIsolatedNodeStillFinishes(t *testing.T) {
	g := newTestSwarm(t, oneFile(40), 3, nil)
	g.reach = func(from, to int) bool { return from == 0 || to == 0 || (from != 1 && to != 1) }
	g.connect()
	g.wait(1, 2, 3)
	t.Logf("origin upload %.2f lần cỡ file", g.uploaded(0))
	if up := g.uploaded(0); up > 2.2 {
		t.Errorf("origin upload %.2f lần cỡ file, mong đợi không quá 2", up)
	}
}

// Máy 2 chỉ nối được với origin, và vào khi máy 1 đã giữ đủ mọi chunk. Origin
// không hé lộ gì cho nó lúc đầu, nên nó phải tự báo là đang kẹt.
func TestIsolatedNodeJoinsAfterOthersFinish(t *testing.T) {
	g := newTestSwarm(t, oneFile(8), 1, nil)
	g.connect()
	g.wait(1)
	g.add(2, nil)
	g.reach = func(from, to int) bool { return from == 0 || to == 0 }
	g.connect()
	g.wait(2)
}

// Hai máy cùng nối tới nhau thì cuối cùng chỉ còn một kết nối, do máy có ID nhỏ
// hơn mở, và cả hai phía cùng thấy như vậy.
func TestDuplicateConnectionsCollapse(t *testing.T) {
	for range 5 {
		g := newTestSwarm(t, oneFile(4), 2, nil)
		g.connect()
		g.wait(1, 2)
		deadline := time.Now().Add(3 * time.Second)
		for {
			ok := true
			for a, n := range g.nodes {
				n.mu.Lock()
				ok = ok && len(n.conns) == 2
				for b, p := range n.conns {
					ok = ok && p.dialer == min(a, b)
				}
				n.mu.Unlock()
			}
			if ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("các máy không thống nhất giữ kết nối nào")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func TestBadPeerIsBanned(t *testing.T) {
	g := newTestSwarm(t, oneFile(60), 4, func(id int, cfg *Config) {
		if id == 1 {
			cfg.Tamper = func(chunk int, data []byte) { data[len(data)/2] ^= 1 }
		}
	})
	g.connect()
	g.wait(1, 2, 3, 4) // máy gian lận vẫn nhận được file đúng
	g.mu.Lock()
	defer g.mu.Unlock()
	reports := 0
	for reporter, accused := range g.bad {
		for _, id := range accused {
			reports++
			if id != 1 {
				t.Errorf("máy %d báo nhầm máy %d", reporter, id)
			}
		}
		if len(accused) > 1 {
			t.Errorf("máy %d nhận chunk sai %d lần từ máy đã bị cấm", reporter, len(accused))
		}
		if slices.Contains(g.nodes[reporter].Stats().Connected, 1) {
			t.Errorf("máy %d vẫn nối với máy bị cấm", reporter)
		}
	}
	if reports == 0 {
		t.Error("không ai phát hiện máy gian lận")
	}
	t.Logf("%d máy báo; origin upload %.2f lần", reports, g.uploaded(0))
}

// Origin cấm hẳn máy gian lận khi được báo: các chunk chỉ máy đó giữ được hé lộ
// lại cho người khác, và nó không nối lại được.
func TestOriginBan(t *testing.T) {
	g := newTestSwarm(t, oneFile(40), 3, func(id int, cfg *Config) { cfg.Limiter = rate.NewLimiter(8<<20, 1<<20) })
	g.connect()
	for g.nodes[1].Stats().Have < 5 {
		time.Sleep(5 * time.Millisecond)
	}
	for _, id := range []int{0, 2, 3} {
		g.nodes[id].Ban(1)
	}
	g.wait(2, 3)
	if g.nodes[1].Stats().Have == g.m.ChunkCount() {
		t.Error("máy bị cấm vẫn tải được đủ file")
	}
	for _, id := range []int{0, 2, 3} {
		if slices.Contains(g.nodes[id].Stats().Connected, 1) {
			t.Errorf("máy %d vẫn nối với máy bị cấm", id)
		}
	}
}

func TestMemberLeavesMidway(t *testing.T) {
	limits := func(id int, cfg *Config) { cfg.Limiter = rate.NewLimiter(8<<20, 1<<20) }
	g := newTestSwarm(t, oneFile(60), 4, limits)
	g.connect()
	for g.nodes[1].Stats().Have < 15 {
		time.Sleep(5 * time.Millisecond)
	}
	g.nodes[1].Close()
	g.wait(2, 3, 4)
	t.Logf("origin upload %.2f lần cỡ file", g.uploaded(0))
}

func TestMemberJoinsLate(t *testing.T) {
	g := newTestSwarm(t, oneFile(40), 3, nil)
	g.connect()
	g.wait(1, 2, 3)
	before := g.uploaded(0)
	g.add(4, nil)
	g.connect()
	g.wait(4)
	if extra := g.uploaded(0) - before; extra > 0.5 {
		t.Errorf("origin phải upload thêm %.2f lần cho người vào muộn", extra)
	}
}

func TestResumedNodeOnlyFetchesMissing(t *testing.T) {
	g := newTestSwarm(t, oneFile(40), 1, nil)
	copyChunks(t, g.stores[0], g.stores[1], []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9})
	// Mở lại Node để nó thấy phần đã có.
	g.nodes[1].Close()
	n, err := NewNode(Config{ID: 1, Store: g.stores[1], tune: fastTuning, Listener: mustListen(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	g.nodes[1] = n
	g.connect()
	g.wait(1)
	if up := g.uploaded(0); up > 0.80 {
		t.Errorf("origin upload %.2f lần, mong đợi khoảng 0.75", up)
	}
}

func mustListen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// Nhiều người cùng tải từ một máy vẫn chỉ dùng chung một giới hạn upload.
func TestUploadLimitIsPerMachine(t *testing.T) {
	const perSecond, burst = 4 << 20, 1 << 20
	g := newTestSwarm(t, oneFile(20), 3, func(id int, cfg *Config) {
		if id == 0 {
			cfg.Limiter = rate.NewLimiter(perSecond, burst)
		}
	})
	g.reach = func(from, to int) bool { return from == 0 || to == 0 } // chỉ tải được từ origin
	started := time.Now()
	g.connect()
	g.wait(1, 2, 3)
	elapsed := time.Since(started)
	sent := g.uploaded(0) * float64(g.m.Size)
	least := time.Duration((sent - burst) / perSecond * float64(time.Second))
	t.Logf("gửi %.1f MiB trong %.2f s, ít nhất phải mất %.2f s", sent/(1<<20), elapsed.Seconds(), least.Seconds())
	if elapsed < least*9/10 {
		t.Errorf("nhanh hơn giới hạn cho phép")
	}
	if elapsed > least+3*time.Second {
		t.Errorf("chậm hơn giới hạn quá nhiều")
	}
}

// Người gửi sửa file giữa chừng: có cảnh báo, và không ai bị cấm oan.
func TestChangedSourceWarnsInsteadOfBan(t *testing.T) {
	var warnings atomic.Int32
	g := newTestSwarm(t, oneFile(8), 1, func(id int, cfg *Config) {
		cfg.OnWarning = func(err error) {
			if errors.Is(err, ErrDiskChanged) {
				warnings.Add(1)
			}
		}
	})
	if err := os.WriteFile(g.src[0].Path, make([]byte, g.m.Size), 0o644); err != nil {
		t.Fatal(err)
	}
	g.connect()
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	if err := g.nodes[1].Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("lỗi %v", err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if warnings.Load() == 0 || len(g.bad) != 0 {
		t.Errorf("%d cảnh báo, máy bị báo: %v", warnings.Load(), g.bad)
	}
}

// Một máy nhận yêu cầu mà không bao giờ trả lời: phải bỏ nó và xin máy khác.
func TestSilentPeerIsDropped(t *testing.T) {
	g := newTestSwarm(t, oneFile(20), 2, func(id int, cfg *Config) { cfg.tune.stall = 400 * time.Millisecond })
	// Máy 1 đã có sẵn mọi chunk, nên máy 2 sẽ ưu tiên xin nó hơn là origin.
	g.nodes[1].Close()
	copyChunks(t, g.stores[0], g.stores[1], allChunks(g.m))
	block := make(chan struct{})
	n, err := NewNode(Config{ID: 1, Store: g.stores[1], Listener: mustListen(t), tune: fastTuning,
		Tamper: func(int, []byte) { <-block }})
	if err != nil {
		t.Fatal(err)
	}
	g.nodes[1] = n
	t.Cleanup(func() { close(block); n.Close() })
	g.connect()
	g.wait(2)
}

func TestCloseStopsEveryGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	g := newTestSwarm(t, oneFile(40), 4, func(id int, cfg *Config) { cfg.Limiter = rate.NewLimiter(2<<20, 1<<20) })
	g.connect()
	for g.nodes[1].Stats().Have < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	started := time.Now()
	for _, n := range g.nodes {
		n.Close()
		n.Close()
		if err := n.Wait(context.Background()); err == nil && n.cfg.ID != 0 {
			t.Error("Wait báo xong dù đã đóng giữa chừng")
		}
		if err := n.SetPeers(nil); !errors.Is(err, net.ErrClosed) {
			t.Errorf("SetPeers sau khi đóng: %v", err)
		}
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("đóng mất %v", took)
	}
	for deadline := time.Now().Add(3 * time.Second); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			buffer := make([]byte, 1<<16)
			t.Fatalf("còn %d goroutine, lúc đầu %d\n%s", runtime.NumGoroutine(), before, buffer[:runtime.Stack(buffer, true)])
		}
	}
}

func TestSetPeersRejectsBadList(t *testing.T) {
	g := newTestSwarm(t, oneFile(1), 1, nil)
	key := make([]byte, KeySize)
	for _, p := range []Peer{{ID: 1, Key: key}, {ID: -1, Key: key}, {ID: 2, Key: key[1:]}} {
		if err := g.nodes[1].SetPeers([]Peer{p}); err == nil {
			t.Errorf("nhận máy %+v", p)
		}
	}
}

func TestRemovedPeerIsDisconnected(t *testing.T) {
	g := newTestSwarm(t, oneFile(2), 2, nil)
	g.connect()
	g.wait(1, 2)
	if err := g.nodes[1].SetPeers(nil); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); len(g.nodes[1].Stats().Connected) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("vẫn nối với %v", g.nodes[1].Stats().Connected)
		}
	}
}

// meetingPoint giả lập room trên relay của croc: người tới trước được gửi gói 1
// byte đều đặn trong lúc chờ; đủ hai người thì nối thẳng hai kết nối.
func meetingPoint(t *testing.T) func(ctx context.Context) (net.Conn, error) {
	ln := mustListen(t)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			first, err := ln.Accept()
			if err != nil {
				return
			}
			second := make(chan net.Conn, 1)
			go func() {
				c, err := ln.Accept()
				if err != nil {
					first.Close()
				}
				second <- c
			}()
			var other net.Conn
			for other == nil {
				select {
				case other = <-second:
					if other == nil {
						return
					}
				case <-time.After(20 * time.Millisecond):
					_ = comm.New(first).Send([]byte{1})
				}
			}
			go func() { _, _ = io.Copy(first, other); first.Close(); other.Close() }()
			go func() { _, _ = io.Copy(other, first); first.Close(); other.Close() }()
		}
	}()
	return func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", ln.Addr().String())
	}
}

// Máy 1 không nối thẳng được với ai, chỉ gặp origin qua relay.
func TestNodesMeetThroughRelay(t *testing.T) {
	g := newTestSwarm(t, oneFile(20), 3, nil)
	relay := meetingPoint(t)
	for id, n := range g.nodes {
		var peers []Peer
		for other, o := range g.nodes {
			if other == id {
				continue
			}
			p := Peer{ID: other, Origin: other == 0, Key: PairKey(g.master, id, other)}
			switch {
			case id != 1 && other != 1:
				p.Addrs = []string{"127.0.0.1:" + strconv.Itoa(o.Port())}
			case id == 0 || other == 0:
				p.Relay = relay
			}
			peers = append(peers, p)
		}
		if err := n.SetPeers(peers); err != nil {
			t.Fatal(err)
		}
	}
	g.wait(1, 2, 3)
	if got := g.nodes[1].Stats().Connected; !slices.Equal(got, []int{0}) {
		t.Errorf("máy 1 nối với %v, mong đợi chỉ origin", got)
	}
}

// Cuối lần tải, vài chunk nằm ở một máy rất chậm: phải lấy từ máy khác, và máy
// chậm được báo khỏi gửi.
func TestEndgameAvoidsSlowPeer(t *testing.T) {
	g := newTestSwarm(t, oneFile(12), 2, nil)
	g.nodes[1].Close()
	copyChunks(t, g.stores[0], g.stores[1], allChunks(g.m))
	n, err := NewNode(Config{ID: 1, Store: g.stores[1], Listener: mustListen(t), tune: fastTuning,
		Limiter: rate.NewLimiter(40<<10, 32<<10)}) // 40 KiB/s: mỗi chunk mất hơn 6 s
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	g.nodes[1] = n
	started := time.Now()
	g.connect()
	g.wait(2)
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("mất %v, bị máy chậm kéo lại", took)
	}
	sent := n.Stats().Sent[2]
	time.Sleep(1200 * time.Millisecond)
	if later := n.Stats().Sent[2]; later > sent+3*pieceSize {
		t.Errorf("máy chậm vẫn gửi tiếp %d byte sau khi được báo huỷ", later-sent)
	}
	if got := g.nodes[2].Stats().Connected; !slices.Contains(got, 1) {
		t.Error("huỷ chunk không được làm đứt kết nối")
	}
}

func TestAskStay(t *testing.T) {
	var asked atomic.Int32
	g := newTestSwarm(t, oneFile(1), 3, func(id int, cfg *Config) {
		if id == 2 {
			cfg.OnAskStay = func(peer int) bool { asked.Add(1); return peer == 1 }
		}
	})
	g.connect()
	g.wait(1, 2, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for len(g.nodes[1].Stats().Connected) < 3 || len(g.nodes[3].Stats().Connected) < 3 {
		time.Sleep(10 * time.Millisecond)
	}
	if !g.nodes[1].AskStay(ctx, 2) {
		t.Error("máy 2 phải nhận lời máy 1")
	}
	if g.nodes[3].AskStay(ctx, 2) || g.nodes[1].AskStay(ctx, 3) || g.nodes[1].AskStay(ctx, 99) {
		t.Error("nhận lời dù máy kia từ chối hoặc không tồn tại")
	}
	if asked.Load() != 2 {
		t.Errorf("máy 2 được hỏi %d lần, mong đợi 2", asked.Load())
	}
}

// Hai máy rất chậm và một máy nhanh cùng giữ đủ mọi chunk. Hai máy chậm không được
// giữ hết chỗ xin, và chunk đã lỡ xin chúng phải lấy được từ máy nhanh.
func TestSlowPeersDoNotHoldEverySlot(t *testing.T) {
	g := newTestSwarm(t, oneFile(60), 4, nil)
	for id, speed := range map[int]int{1: 64 << 10, 2: 64 << 10, 3: 64 << 20} {
		g.nodes[id].Close()
		copyChunks(t, g.stores[0], g.stores[id], allChunks(g.m))
		n, err := NewNode(Config{ID: id, Store: g.stores[id], Listener: mustListen(t), tune: fastTuning,
			Limiter: rate.NewLimiter(rate.Limit(speed), 64<<10)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(n.Close)
		g.nodes[id] = n
	}
	started := time.Now()
	g.connect()
	g.wait(4)
	took := time.Since(started)
	t.Logf("xong sau %.1f s; nhận từ %v", took.Seconds(), g.nodes[4].Stats().Received)
	if took > 3*time.Second { // mỗi chunk từ một máy chậm mất 4 s
		t.Errorf("mất %.1f s, bị máy chậm kéo lại", took.Seconds())
	}
}

// Mỗi chunk được ghi lại đúng một lần, kèm đúng máy đã gửi nó; chunk có sẵn từ lần
// trước mang nhãn Held.
func TestArrivalsNameTheSender(t *testing.T) {
	g := newTestSwarm(t, []testFile{{"phim.bin", randomBytes(77, 40*int(MinChunkSize))}}, 3, nil)
	g.connect()
	g.wait(1, 2, 3)
	fromMembers := 0
	for id := 1; id <= 3; id++ {
		n := g.nodes[id]
		all := n.Arrivals(0)
		seen, count := NewBitfield(n.chunks), map[int]int{}
		for _, a := range all {
			if !seen.Set(a.Chunk) {
				t.Errorf("máy %d: chunk %d bị kể hai lần", id, a.Chunk)
			}
			count[a.From]++
			if a.From != 0 {
				fromMembers++
			}
		}
		if !seen.Full() {
			t.Errorf("máy %d: mới kể %d/%d chunk", id, seen.Count(), n.chunks)
		}
		received := n.Stats().Received
		for from, chunks := range count {
			if want := int64(chunks) * MinChunkSize; received[from] != want {
				t.Errorf("máy %d: nhận %d byte từ máy %d, nhưng kể %d chunk", id, received[from], from, chunks)
			}
		}
		if rest := n.Arrivals(len(all) - 2); len(rest) != 2 || rest[1] != all[len(all)-1] {
			t.Errorf("máy %d: hai chunk cuối = %v", id, rest)
		}
	}
	if fromMembers == 0 {
		t.Error("không chunk nào đi giữa các thành viên")
	}

	// Máy đã có đủ từ trước: mọi chunk mang nhãn Held.
	again, err := NewNode(Config{ID: 9, Store: g.stores[1]})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if held := again.Arrivals(0); len(held) != 40 || held[0] != (Arrival{0, Held}) {
		t.Errorf("chunk có sẵn = %v", held)
	}
}
