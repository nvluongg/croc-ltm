// Mô hình so sánh các cách gửi 1 file cho N người, chạy trên TCP thật (127.0.0.1).
//
// ĐÂY KHÔNG PHẢI CODE CROC. Mô hình chỉ giữ lại phần quyết định tốc độ: ai gửi
// chunk nào cho ai, với giới hạn upload của từng máy. Không có mã hoá, PAKE,
// NAT hay độ trễ mạng thật. Dữ liệu và SHA-256 từng chunk là thật.
//
// Thư mục có go.mod riêng nên `go build ./...` của croc bỏ qua nó.
// Chạy:  go run . -mode swarm -n 10      (xem chay-tat-ca.sh)
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const chunkSize = 256 << 10

// bucket giới hạn tốc độ; burst byte đầu được đi ngay, giống rate.Limiter của croc.
type bucket struct {
	mu    sync.Mutex
	next  time.Time
	rate  float64
	burst float64
}

func newBucket(rate float64) *bucket {
	b := &bucket{rate: rate, burst: rate}
	b.next = time.Now().Add(-time.Second)
	return b
}

func (b *bucket) take(n int) {
	b.mu.Lock()
	now := time.Now()
	if floor := now.Add(-time.Duration(b.burst / b.rate * 1e9)); b.next.Before(floor) {
		b.next = floor
	}
	b.next = b.next.Add(time.Duration(float64(n) / b.rate * 1e9))
	until := b.next
	b.mu.Unlock()
	time.Sleep(time.Until(until))
}

type node struct {
	id       int
	up, down *bucket
	sent     atomic.Int64
	mu       sync.Mutex
	data     [][]byte
	evil     bool // gửi chunk bị sửa 1 bit
	addr     string
	ln       net.Listener
	open     map[net.Conn]bool // kết nối đang phục vụ, để giả lập tắt máy đột ngột
}

func newNode(id, chunks int, up, down float64) *node {
	n := &node{id: id, up: newBucket(up), down: newBucket(down), data: make([][]byte, chunks), open: map[net.Conn]bool{}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	n.ln, n.addr = ln, ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.mu.Lock()
			n.open[c] = true
			n.mu.Unlock()
			go n.serve(c)
		}
	}()
	return n
}

// kill: tắt máy đột ngột, cắt cả những chunk đang gửi dở.
func (n *node) kill() {
	n.ln.Close()
	n.mu.Lock()
	defer n.mu.Unlock()
	for c := range n.open {
		c.Close()
	}
}

// serve: nhận số thứ tự chunk (4 byte), trả về nội dung chunk.
func (n *node) serve(c net.Conn) {
	defer c.Close()
	var h [4]byte
	for {
		if _, err := io.ReadFull(c, h[:]); err != nil {
			return
		}
		n.mu.Lock()
		d := n.data[binary.BigEndian.Uint32(h[:])]
		n.mu.Unlock()
		if n.evil {
			d = append([]byte(nil), d...)
			d[0] ^= 1
		}
		n.up.take(len(d))
		n.sent.Add(int64(len(d)))
		if _, err := c.Write(d); err != nil {
			return
		}
	}
}

func (n *node) has(i int) bool { n.mu.Lock(); defer n.mu.Unlock(); return n.data[i] != nil }

type conns map[int]net.Conn

func (cs conns) get(self, src *node, i int) ([]byte, error) {
	c := cs[src.id]
	if c == nil {
		var err error
		if c, err = net.Dial("tcp", src.addr); err != nil {
			return nil, err
		}
		cs[src.id] = c
	}
	var h [4]byte
	binary.BigEndian.PutUint32(h[:], uint32(i))
	if _, err := c.Write(h[:]); err != nil {
		return nil, err
	}
	b := make([]byte, chunkSize)
	if _, err := io.ReadFull(c, b); err != nil {
		return nil, err
	}
	self.down.take(chunkSize)
	return b, nil
}

// swarm giữ trạng thái chung. Trong croc thật mỗi máy chỉ biết phần của mình
// qua tin "have"; ở đây độ trễ của tin đó được mô phỏng bằng lat.
type swarm struct {
	mu       sync.Mutex
	nodes    []*node // nodes[0] = origin
	lat      time.Duration
	haveAt   [][]time.Time // lúc máy m có chunk c (zero = chưa có)
	alive    []bool
	banned   []bool
	busy     []int // số chunk máy đang gửi
	flight   []map[int]bool
	revealed [][]bool // origin đã "hé lộ" chunk c cho member m
	nReveal  []int    // số lần chunk c được hé lộ
	bad      int

	originGone bool // tình huống leave: origin đã thoát
}

const (
	slots  = 4 // mỗi máy phục vụ tối đa 4 chunk cùng lúc
	window = 4 // origin hé lộ cho mỗi member tối đa 4 chunk chưa tải
)

func (s *swarm) copies(c int) int {
	k := 0
	for m := 1; m < len(s.nodes); m++ {
		if s.alive[m] && !s.banned[m] && !s.haveAt[m][c].IsZero() {
			k++
		}
	}
	return k
}

// reveal (super-seeding): origin chỉ cho member biết vài chunk mà chưa ai có,
// để mỗi chunk rời khỏi origin khoảng một lần.
func (s *swarm) reveal(m int) {
	if s.originGone {
		return
	}
	open := 0
	for c := range s.nReveal {
		if s.revealed[m][c] && s.haveAt[m][c].IsZero() {
			open++
		}
	}
	for c := 0; c < len(s.nReveal) && open < window; c++ {
		if s.revealed[m][c] || !s.haveAt[m][c].IsZero() {
			continue
		}
		pending := false // có member còn sống đang giữ lời hứa tải chunk này không
		for k := 1; k < len(s.nodes); k++ {
			if s.alive[k] && !s.banned[k] && s.revealed[k][c] && s.haveAt[k][c].IsZero() {
				pending = true
			}
		}
		if !pending && s.copies(c) == 0 {
			s.revealed[m][c] = true
			s.nReveal[c]++
			open++
		}
	}
}

// pick: member tự chọn chunk hiếm nhất mà nó thấy được, từ máy rảnh nhất.
func (s *swarm) pick(me int) (chunk, src int, done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reveal(me)
	now := time.Now()
	n := len(s.nReveal)
	off := int(now.UnixNano()/1000+int64(me)*7919) % n
	best, bestSrc, bestRare := -1, -1, 1<<30
	done = true
	for k := range n {
		c := (k + off) % n
		if !s.haveAt[me][c].IsZero() {
			continue
		}
		done = false
		if s.flight[me][c] {
			continue
		}
		rare, from, load := 0, -1, 1<<30
		for p := 1; p < len(s.nodes); p++ {
			at := s.haveAt[p][c]
			if p == me || at.IsZero() || !s.alive[p] || s.banned[p] || now.Before(at.Add(s.lat)) {
				continue
			}
			rare++
			if s.busy[p] < slots && s.busy[p] < load {
				from, load = p, s.busy[p]
			}
		}
		if from < 0 && s.revealed[me][c] && s.busy[0] < slots*2 {
			from = 0
		}
		if from >= 0 && rare < bestRare {
			best, bestSrc, bestRare = c, from, rare
		}
	}
	if best >= 0 {
		s.flight[me][best] = true
		s.busy[bestSrc]++
	}
	return best, bestSrc, done
}

func (s *swarm) finish(me, c, src int, ok, forged bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.flight[me], c)
	s.busy[src]--
	if ok {
		s.haveAt[me][c] = time.Now()
	} else if forged {
		s.bad++
		s.banned[src] = true
	}
}

func (s *swarm) run(me *node, hashes [][32]byte, quit func() bool) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			cs := conns{}
			for !quit() {
				c, src, done := s.pick(me.id)
				if done {
					return
				}
				if c < 0 {
					time.Sleep(2 * time.Millisecond)
					continue
				}
				b, err := cs.get(me, s.nodes[src], c)
				if err != nil && cs[src] != nil {
					cs[src].Close()
					delete(cs, src)
				}
				ok := err == nil && sha256.Sum256(b) == hashes[c]
				if ok {
					me.mu.Lock()
					me.data[c] = b
					me.mu.Unlock()
				}
				s.finish(me.id, c, src, ok, err == nil && !ok)
			}
		})
	}
	wg.Wait()
}

func main() {
	n := flag.Int("n", 10, "số người nhận")
	size := flag.Float64("mb", 20, "cỡ file (triệu byte)")
	us := flag.Float64("us", 4.194304, "upload của origin (triệu byte/s); 4.194304 = 4 MiB/s")
	ur := flag.Float64("ur", 4.194304, "upload của mỗi người nhận")
	dr := flag.Float64("dr", 1000, "download của mỗi người nhận")
	relayUp := flag.Float64("relay", 1000, "tốc độ phát ra của relay (chỉ cho -mode relay)")
	lat := flag.Duration("lat", 20*time.Millisecond, "độ trễ của tin have")
	mode := flag.String("mode", "swarm", "seq | par | p2p | relay | swarm")
	scen := flag.String("scen", "", "slow | late | evil | churn | leave | rotate (chỉ cho swarm)")
	flag.Parse()

	chunks := int(*size*1e6) / chunkSize
	raw := make([][]byte, chunks)
	hashes := make([][32]byte, chunks)
	for i := range raw {
		raw[i] = make([]byte, chunkSize)
		rand.Read(raw[i])
		hashes[i] = sha256.Sum256(raw[i])
	}
	origin := newNode(0, chunks, *us*1e6, 1e12)
	origin.data = raw
	nodes := []*node{origin}
	for i := 1; i <= *n; i++ {
		d := *dr
		if (*scen == "slow" || *scen == "leave" || *scen == "rotate") && i == 1 {
			d = 1
		}
		nd := newNode(i, chunks, *ur*1e6, d*1e6)
		nd.evil = *scen == "evil" && i == 1
		nodes = append(nodes, nd)
	}
	fin := make([]float64, *n+1)
	left := make([]bool, *n+1)
	start := time.Now()
	since := func() float64 { return time.Since(start).Seconds() }

	// pull: tải cả file từ một nguồn bằng 4 kết nối, như 4 kênh dữ liệu của croc.
	pull := func(me, src *node) {
		var next atomic.Int64
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				cs := conns{}
				for {
					i := int(next.Add(1) - 1)
					if i >= chunks {
						return
					}
					for !src.has(i) {
						time.Sleep(time.Millisecond)
					}
					b, err := cs.get(me, src, i)
					if err != nil {
						panic(err)
					}
					me.mu.Lock()
					me.data[i] = b
					me.mu.Unlock()
				}
			})
		}
		wg.Wait()
	}

	var wg sync.WaitGroup
	var relayNode *node
	bad := 0
	switch *mode {
	case "seq":
		for _, r := range nodes[1:] {
			pull(r, origin)
			fin[r.id] = since()
		}
	case "par":
		for _, r := range nodes[1:] {
			wg.Go(func() { pull(r, origin); fin[r.id] = since() })
		}
	case "relay": // đề xuất trong tài liệu gốc: relay giữ đệm và phát lại
		relayNode = newNode(99, chunks, *relayUp*1e6, 1e12)
		go pull(relayNode, origin)
		for _, r := range nodes[1:] {
			wg.Go(func() { pull(r, relayNode); fin[r.id] = since() })
		}
	case "p2p": // như croc group --mode p2p, slots 1: có đủ file mới gửi tiếp
		sources := make(chan *node, 2**n+2)
		sources <- origin
		for _, r := range nodes[1:] {
			src := <-sources
			wg.Go(func() {
				pull(r, src)
				fin[r.id] = since()
				sources <- r
				sources <- src
			})
		}
	case "swarm":
		s := &swarm{nodes: nodes, lat: *lat, busy: make([]int, *n+1), nReveal: make([]int, chunks),
			alive: make([]bool, *n+1), banned: make([]bool, *n+1)}
		for i := range nodes {
			s.alive[i] = !(*scen == "late" && i == 1)
			s.haveAt = append(s.haveAt, make([]time.Time, chunks))
			s.revealed = append(s.revealed, make([]bool, chunks))
			s.flight = append(s.flight, map[int]bool{})
		}
		if *scen == "leave" {
			// Origin thoát hẳn ngay khi có một người nhận đủ file.
			go func() {
				for {
					s.mu.Lock()
					for m := 1; m < len(s.nodes); m++ {
						full := true
						for c := range s.nReveal {
							full = full && !s.haveAt[m][c].IsZero()
						}
						if full {
							for k := range s.revealed {
								clear(s.revealed[k]) // không ai được xin origin nữa
							}
							s.originGone = true
							s.mu.Unlock()
							origin.ln.Close()
							fmt.Printf("# origin thoát lúc %.1f s, khi máy %d nhận đủ\n", since(), m)
							return
						}
					}
					s.mu.Unlock()
					time.Sleep(5 * time.Millisecond)
				}
			}()
		}
		if *scen == "rotate" {
			// Quy tắc "2 máy trực": origin thoát khi có 2 người nhận đủ. Sau đó ai
			// xong thì thoát ngay, miễn là còn 2 máy khác giữ đủ file. Ở giây 10,
			// một trong hai máy trực bị tắt đột ngột.
			go func() {
				killed := false
				for {
					s.mu.Lock()
					var full []int
					for m := 1; m < len(s.nodes); m++ {
						ok := s.alive[m]
						for c := range s.nReveal {
							ok = ok && !s.haveAt[m][c].IsZero()
						}
						if ok {
							full = append(full, m)
						}
					}
					if !s.originGone && len(full) >= 2 {
						for k := range s.revealed {
							clear(s.revealed[k])
						}
						s.originGone = true
						origin.ln.Close()
						fmt.Printf("# %.1f s: origin thoát, máy đã đủ file: %v\n", since(), full)
					}
					if s.originGone && len(full) > 2 {
						for _, m := range full[2:] {
							s.alive[m] = false
							s.nodes[m].ln.Close()
							fmt.Printf("# %.1f s: máy %d thoát, còn trực: %v\n", since(), m, full[:2])
						}
					}
					if !killed && since() > 10 && len(full) == 2 {
						killed = true
						s.alive[full[0]] = false
						s.nodes[full[0]].kill()
						fmt.Printf("# %.1f s: máy trực %d bị tắt đột ngột\n", since(), full[0])
					}
					s.mu.Unlock()
					time.Sleep(5 * time.Millisecond)
				}
			}()
		}
		for _, r := range nodes[1:] {
			wg.Go(func() {
				t0 := start
				if *scen == "late" && r.id == 1 {
					time.Sleep(8 * time.Second)
					s.mu.Lock()
					s.alive[1] = true
					s.mu.Unlock()
					t0 = time.Now()
				}
				quit := func() bool { return *scen == "churn" && r.id <= 3 && since() > 2 }
				s.run(r, hashes, quit)
				if quit() {
					s.mu.Lock()
					s.alive[r.id] = false
					s.mu.Unlock()
					r.ln.Close()
					left[r.id] = true
					return
				}
				fin[r.id] = time.Since(t0).Seconds()
			})
		}
		wg.Wait()
		bad = s.bad
	default:
		panic("mode không hợp lệ")
	}
	wg.Wait()

	okCount, last, lastOthers := 0, 0.0, 0.0
	for _, r := range nodes[1:] {
		if left[r.id] {
			continue
		}
		good := true
		for i := range raw {
			if !r.has(i) || sha256.Sum256(r.data[i]) != hashes[i] {
				good = false
				break
			}
		}
		if good {
			okCount++
		}
		last = max(last, fin[r.id])
		if r.id > 1 {
			lastOthers = max(lastOthers, fin[r.id])
		}
	}
	file := float64(chunks * chunkSize)
	var members int64
	for _, r := range nodes[1:] {
		members += r.sent.Load()
	}
	relayOut := 0.0
	if relayNode != nil {
		relayOut = float64(relayNode.sent.Load()) / file
	}
	fmt.Printf("%s,%s,%d,%g,%.1f,%.1f,%.1f,%d,%.2f,%.2f,%.2f,%d\n", *mode, *scen, *n, *ur, last, lastOthers, fin[1],
		okCount, float64(origin.sent.Load())/file, float64(members)/file, relayOut, bad)
}
