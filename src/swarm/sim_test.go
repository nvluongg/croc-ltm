package swarm

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// Mô phỏng cả nhóm không dùng mạng: thời gian trôi theo "nhịp", mỗi nhịp mỗi máy
// upload được tối đa perTick chunk. Kiểm tra Picker và Seeder phối hợp với nhau.
type sim struct {
	t         *testing.T
	chunks    int
	pickers   []*Picker // pickers[0] không dùng (origin)
	seeder    *Seeder
	online    []bool
	connected func(a, b int) bool
	speed     func(id int) int // số chunk tải được mỗi nhịp
	// upload: số chunk máy id gửi được mỗi nhịp (0 = nhận yêu cầu mà không gửi gì).
	upload   func(id int) float64
	credit   []float64            // phần upload chưa dùng hết của mỗi máy
	last     map[[2]int]time.Time // {từ, tới} → lúc giao chunk gần nhất
	slots    int                  // xin tối đa bao nhiêu chunk cùng lúc; 0 = hai lần tốc độ tải
	sent     []int                // số chunk mỗi máy đã upload
	now      time.Time
	starving []int // số nhịp liên tiếp không có gì để xin
	queue    [][]transfer
}

const (
	simWindow  = 4
	simPerTick = 8
	simNeed    = 4 // kẹt chừng này nhịp thì gửi NEED
	// simTick: một nhịp bằng bao nhiêu giây, để tính tốc độ. 8 chunk 256 KiB mỗi
	// nhịp ứng với 4 MiB/s.
	simTick = 0.5
)

func newSim(t *testing.T, members, chunks int) *sim {
	s := &sim{
		t: t, chunks: chunks, seeder: NewSeeder(chunks, simWindow, 10*time.Second), now: t0,
		connected: func(a, b int) bool { return true }, speed: func(int) int { return simPerTick },
		upload: func(int) float64 { return simPerTick }, credit: make([]float64, members+1), last: map[[2]int]time.Time{},
		online: make([]bool, members+1), sent: make([]int, members+1), starving: make([]int, members+1),
		pickers: make([]*Picker, members+1), queue: make([][]transfer, members+1),
	}
	for id := 1; id <= members; id++ {
		s.pickers[id] = NewPicker(NewBitfield(chunks), 4, rand.New(rand.NewPCG(uint64(id), 9)))
	}
	return s
}

func (s *sim) join(id int) {
	s.online[id] = true
	s.pickers[id].AddPeer(0, true)
	s.seeder.PeerJoined(id, 0)
	for other := 1; other < len(s.online); other++ {
		if other == id || !s.online[other] || !s.connected(id, other) {
			continue
		}
		for _, pair := range [][2]int{{id, other}, {other, id}} {
			me, peer := s.pickers[pair[0]], s.pickers[pair[1]]
			me.AddPeer(pair[1], false)
			for c := range s.chunks {
				if peer.mine.Has(c) {
					me.PeerHas(pair[1], c)
				}
			}
		}
	}
}

func (s *sim) leave(id int) {
	s.online[id] = false
	s.queue[id] = nil
	s.seeder.PeerLeft(id)
	for other := 1; other < len(s.online); other++ {
		if s.online[other] {
			s.pickers[other].RemovePeer(id)
		}
	}
}

func (s *sim) reveal(id int, need bool) {
	for _, c := range s.seeder.Reveal(id, s.now, need) {
		s.pickers[id].PeerHas(0, c)
	}
}

// transfer là một yêu cầu đang xếp hàng ở máy gửi.
type transfer struct {
	to, chunk int
	at        time.Time // lúc xin
}

func (s *sim) tick() {
	s.now = s.now.Add(time.Second)
	for id := 1; id < len(s.online); id++ {
		if !s.online[id] || s.pickers[id].mine.Full() {
			continue
		}
		s.reveal(id, s.starving[id] >= simNeed)
		slots := 2 * s.speed(id)
		if s.slots > 0 {
			slots = s.slots
		}
		for s.pickers[id].Inflight() < slots {
			c, from, ok := s.pickers[id].Pick()
			if !ok {
				break
			}
			s.pickers[id].Requested(from, c)
			s.queue[from] = append(s.queue[from], transfer{id, c, s.now})
		}
		s.starving[id]++
		if s.pickers[id].Inflight() > 0 {
			s.starving[id] = 0
		}
	}
	for from := range s.queue {
		// Phần upload không dùng tới thì không để dành quá một nhịp.
		s.credit[from] = min(s.credit[from]+s.upload(from), max(1, s.upload(from)))
		got := map[int][]transfer{} // máy nhận → các chunk nhận được trong nhịp này
		for s.credit[from] >= 1 && len(s.queue[from]) > 0 {
			d := s.queue[from][0]
			s.queue[from] = s.queue[from][1:]
			if !s.online[d.to] || !s.pickers[d.to].RequestedFrom(from, d.chunk) {
				continue // người xin đã rớt
			}
			s.credit[from]--
			s.deliver(from, d)
			got[d.to] = append(got[d.to], d)
		}
		// Đo như Node: tính từ lúc xin, hoặc từ lúc máy này đưa xong chunk trước.
		for to, list := range got {
			since := list[0].at.Add(-time.Second)
			if last := s.last[[2]int{from, to}]; last.After(since) {
				since = last
			}
			for range list {
				s.pickers[to].Measured(from, s.now.Sub(since).Seconds()*simTick/float64(len(list)))
			}
			s.last[[2]int{from, to}] = s.now
		}
	}
}

func (s *sim) deliver(from int, d transfer) {
	s.sent[from]++
	s.pickers[d.to].Finished(from, d.chunk, true)
	s.seeder.PeerHas(d.to, d.chunk)
	for other := 1; other < len(s.online); other++ {
		if other != d.to && s.online[other] && s.connected(d.to, other) {
			s.pickers[other].PeerHas(d.to, d.chunk)
		}
	}
}

// run chạy tới khi mọi máy còn online đều đủ chunk. events[k] chạy trước nhịp k.
func (s *sim) run(limit int, events map[int]func()) int {
	s.t.Helper()
	for k := range limit {
		if event := events[k]; event != nil {
			event()
		}
		finished := true
		for id := 1; id < len(s.online); id++ {
			finished = finished && (!s.online[id] || s.pickers[id].mine.Full())
		}
		if finished && k > 0 {
			return k
		}
		s.tick()
	}
	for id := 1; id < len(s.online); id++ {
		s.t.Logf("máy %d: online %v, có %d/%d chunk", id, s.online[id], s.pickers[id].mine.Count(), s.chunks)
	}
	s.t.Fatalf("chưa xong sau %d nhịp", limit)
	return 0
}

func TestSimEveryoneFinishes(t *testing.T) {
	const chunks = 200
	for _, members := range []int{1, 2, 4, 10, 30} {
		t.Run(fmt.Sprintf("%d máy", members), func(t *testing.T) {
			s := newSim(t, members, chunks)
			for id := 1; id <= members; id++ {
				s.join(id)
			}
			ticks := s.run(400, nil)
			// Cách gửi lần lượt cần ít nhất members*chunks/simPerTick nhịp.
			t.Logf("xong sau %d nhịp (gửi lần lượt: %d), origin gửi %d/%d chunk", ticks, members*chunks/simPerTick, s.sent[0], chunks)
			if s.sent[0] != chunks {
				t.Errorf("origin gửi %d chunk, mong đợi đúng %d", s.sent[0], chunks)
			}
			if members >= 4 && ticks > 3*chunks/simPerTick {
				t.Errorf("mất %d nhịp, quá chậm", ticks)
			}
		})
	}
}

// Máy 1 không nối được tới thành viên nào, chỉ nối được tới origin.
func TestSimIsolatedMember(t *testing.T) {
	s := newSim(t, 5, 100)
	s.connected = func(a, b int) bool { return a != 1 && b != 1 }
	for id := 1; id <= 5; id++ {
		s.join(id)
	}
	s.run(400, nil)
	if s.sent[0] > 2*100 {
		t.Errorf("origin gửi %d chunk, mong đợi không quá 200", s.sent[0])
	}
}

// Các máy nối thành một hàng 1-2-3-4-5-6: dữ liệu phải đi qua từng máy.
func TestSimChainOfMembers(t *testing.T) {
	s := newSim(t, 6, 60)
	s.connected = func(a, b int) bool { return a-b == 1 || b-a == 1 }
	for id := 1; id <= 6; id++ {
		s.join(id)
	}
	s.run(600, nil)
}

func TestSimMembersLeaveAndJoin(t *testing.T) {
	s := newSim(t, 10, 200)
	for id := 1; id <= 9; id++ {
		s.join(id)
	}
	s.run(600, map[int]func(){
		5:  func() { s.leave(1); s.leave(2) },
		9:  func() { s.leave(3) },
		12: func() { s.join(10) }, // vào muộn
	})
	if s.sent[0] > 260 {
		t.Errorf("origin gửi %d chunk cho file 200 chunk", s.sent[0])
	}
}

// Một máy rất chậm giữ lời hứa tải vài chunk: những máy khác không được chờ mãi.
func TestSimSlowMemberDoesNotBlockOthers(t *testing.T) {
	const chunks = 100
	s := newSim(t, 5, chunks)
	stopped := true
	s.speed = func(id int) int {
		if id == 1 && stopped {
			return 0 // vẫn online nhưng không tải được gì
		}
		return simPerTick
	}
	for id := 1; id <= 5; id++ {
		s.join(id)
	}
	for range 80 {
		s.tick()
	}
	for id := 2; id <= 5; id++ {
		if !s.pickers[id].mine.Full() {
			t.Errorf("máy %d mới có %d/%d chunk", id, s.pickers[id].mine.Count(), chunks)
		}
	}
	stopped = false
	s.run(400, nil)
}

// Vài máy tải nhanh nhưng upload rất yếu: những máy còn lại không được chờ theo.
// Máy nào cũng chỉ xin 8 chunk cùng lúc như Node, nên hai máy yếu có thể giữ hết
// chỗ nếu bộ chọn không để ý tốc độ.
func TestSimWeakUploadersDoNotSlowEveryone(t *testing.T) {
	const members, chunks = 6, 160
	run := func(t *testing.T, weak int, upload float64) int {
		s := newSim(t, members, chunks)
		s.slots = maxInflight
		s.upload = func(id int) float64 {
			if id >= 1 && id <= weak {
				return upload
			}
			return simPerTick
		}
		for id := 1; id <= members; id++ {
			s.join(id)
		}
		ticks := s.run(3000, nil)
		t.Logf("%d máy yếu: xong sau %d nhịp, origin gửi %.2f lần", weak, ticks, float64(s.sent[0])/chunks)
		return ticks
	}
	all := run(t, 0, 0)
	for _, weak := range []int{2, 3} {
		// Lý tưởng: tổng dữ liệu chia cho tổng upload cả nhóm.
		total := float64(members-weak+1)*simPerTick + float64(weak)*0.5
		ideal := max(float64(all), members*chunks/total)
		if ticks := run(t, weak, 0.5); float64(ticks) > 3*ideal {
			t.Errorf("%d máy yếu: %d nhịp, lý tưởng %.0f", weak, ticks, ideal)
		}
	}
}
