package swarm

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func testPicker(chunks, maxPerPeer int) *Picker {
	return NewPicker(NewBitfield(chunks), maxPerPeer, rand.New(rand.NewPCG(1, 2)))
}

// give nối máy id và báo nó có các chunk cho trước.
func give(p *Picker, id int, origin bool, chunks ...int) {
	p.AddPeer(id, origin)
	for _, c := range chunks {
		p.PeerHas(id, c)
	}
}

func wantPick(t *testing.T, p *Picker, chunk, peer int) {
	t.Helper()
	gotChunk, gotPeer, ok := p.Pick()
	if !ok || gotChunk != chunk || gotPeer != peer {
		t.Fatalf("chọn chunk %d từ máy %d (%v), mong đợi chunk %d từ máy %d", gotChunk, gotPeer, ok, chunk, peer)
	}
}

func wantNone(t *testing.T, p *Picker) {
	t.Helper()
	if c, id, ok := p.Pick(); ok {
		t.Fatalf("chọn chunk %d từ máy %d, mong đợi không có gì", c, id)
	}
}

func TestPickRarestFirst(t *testing.T) {
	p := testPicker(4, 4)
	give(p, 1, false, 0, 1, 2)
	give(p, 2, false, 0, 1)
	give(p, 3, false, 0)
	wantPick(t, p, 2, 1) // chỉ máy 1 có
	p.Requested(1, 2)
	wantPick(t, p, 1, 2) // hai máy có; máy 2 rảnh hơn
	p.Requested(2, 1)
	wantPick(t, p, 0, 3) // ba máy có; máy 3 rảnh nhất
	p.Requested(3, 0)
	wantNone(t, p) // chunk 3 chưa ai có, các chunk khác đang xin
	if p.Inflight() != 3 {
		t.Errorf("Inflight = %d", p.Inflight())
	}
}

func TestPickSkipsBusyPeersAndOwnChunks(t *testing.T) {
	mine := NewBitfield(3)
	mine.Set(0)
	p := NewPicker(mine, 1, rand.New(rand.NewPCG(1, 2)))
	give(p, 1, false, 0, 1, 2)
	c, _, ok := p.Pick()
	if !ok || c == 0 {
		t.Fatalf("chọn chunk %d, %v", c, ok)
	}
	p.Requested(1, c)
	wantNone(t, p) // máy 1 đã đầy chỗ
	p.Finished(1, c, true)
	wantPick(t, p, 3-c, 1)
}

func TestPickPrefersMembersOverOrigin(t *testing.T) {
	p := testPicker(1, 4)
	give(p, 0, true, 0)
	give(p, 5, false, 0)
	p.peers[5].inflight = 3 // bận hơn origin nhưng vẫn được ưu tiên
	wantPick(t, p, 0, 5)
	p.peers[5].inflight = 4
	wantPick(t, p, 0, 0)
}

func TestPickAfterPeerFailsOrLeaves(t *testing.T) {
	p := testPicker(1, 4)
	give(p, 1, false, 0)
	give(p, 2, false, 0)
	p.Requested(1, 0)
	p.Finished(1, 0, false) // máy 1 từ chối
	wantPick(t, p, 0, 2)
	p.Requested(2, 0)
	wantNone(t, p)
	p.RemovePeer(2)
	wantNone(t, p) // không còn ai có
	if p.Inflight() != 0 || p.holders[0] != 0 {
		t.Fatalf("còn %d yêu cầu, %d máy giữ", p.Inflight(), p.holders[0])
	}
	p.PeerHas(1, 0)
	wantPick(t, p, 0, 1) // máy 1 báo lại là đã có
	p.Finished(1, 0, true)
	p.Finished(9, 0, true) // máy lạ, không được xin: bỏ qua
	if p.mine.Has(0) {
		t.Error("đánh dấu đã có chunk mà chưa từng xin")
	}
}

// Nhiều chunk hiếm như nhau thì phải chọn khác nhau, nếu không mọi máy sẽ cùng
// tải một chunk và không có gì để trao đổi.
func TestPickSpreadsTies(t *testing.T) {
	const chunks, rounds = 8, 4000
	p := testPicker(chunks, 4)
	give(p, 1, false, 0, 1, 2, 3, 4, 5, 6, 7)
	counts := make([]int, chunks)
	for range rounds {
		c, _, _ := p.Pick()
		counts[c]++
	}
	for c, n := range counts {
		if n < rounds/chunks*7/10 || n > rounds/chunks*13/10 {
			t.Errorf("chunk %d được chọn %d lần trong %d, mong đợi khoảng %d", c, n, rounds, rounds/chunks)
		}
	}
}

var t0 = time.Unix(1000, 0)

func wantReveal(t *testing.T, got []int, want ...int) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("hé lộ %v, mong đợi %v", got, want)
	}
}

func TestSeederRevealsEachChunkOnce(t *testing.T) {
	s := NewSeeder(5, 2, time.Minute)
	s.PeerJoined(1, 0)
	s.PeerJoined(2, 0)
	wantReveal(t, s.Reveal(1, t0, false), 0, 1)
	wantReveal(t, s.Reveal(1, t0, false)) // cửa sổ đã đầy
	wantReveal(t, s.Reveal(2, t0, false), 2, 3)
	s.PeerHas(1, 0)
	s.PeerHas(1, 0) // báo trùng không được tính hai lần
	wantReveal(t, s.Reveal(1, t0, false), 4)
	s.PeerHas(2, 0) // máy 2 lấy chunk 0 từ máy 1: không mở thêm chỗ
	wantReveal(t, s.Reveal(2, t0, false))
}

func TestSeederRevealsAgainAfterLoss(t *testing.T) {
	s := NewSeeder(3, 3, time.Minute)
	s.PeerJoined(1, 0)
	s.PeerJoined(2, 0)
	wantReveal(t, s.Reveal(1, t0, false), 0, 1, 2)
	s.PeerHas(1, 0)
	s.PeerHas(2, 0) // chunk 0 có hai máy giữ
	s.PeerHas(1, 1) // chunk 1 chỉ máy 1 giữ; chunk 2 máy 1 đang tải
	s.PeerLeft(1)
	s.PeerLeft(1)
	wantReveal(t, s.Reveal(2, t0, false), 1, 2)
	wantReveal(t, s.Reveal(1, t0, false)) // đã rớt
}

// Hai cụm mạng không nối được với nhau: mỗi cụm được hé lộ đủ mọi chunk một lần.
func TestSeederServesEachGroup(t *testing.T) {
	s := NewSeeder(3, 3, time.Minute)
	s.PeerJoined(1, 0)
	s.PeerJoined(2, 1)
	wantReveal(t, s.Reveal(1, t0, false), 0, 1, 2)
	for c := range 3 {
		s.PeerHas(1, c)
	}
	wantReveal(t, s.Reveal(2, t0, false), 0, 1, 2)
	s.PeerHas(2, 0)
	// Biết thêm là hai máy nối được với nhau: gộp thành một nhóm, máy 3 mới vào
	// không được hé lộ gì vì trong nhóm đã có người giữ.
	s.SetGroup(2, 0)
	s.PeerJoined(3, 0)
	wantReveal(t, s.Reveal(3, t0, false))
	// Tách ra lại thì nhóm của máy 2 còn thiếu chunk 1 và 2, nhưng máy 2 đang tải.
	s.SetGroup(2, 1)
	s.SetGroup(3, 1)
	wantReveal(t, s.Reveal(3, t0, false))
	s.PeerLeft(2)
	wantReveal(t, s.Reveal(3, t0, false), 0, 1, 2)
	s.SetGroup(9, 1) // máy lạ: bỏ qua
}

func TestSeederHelpsStuckPeer(t *testing.T) {
	s := NewSeeder(4, 2, 10*time.Second)
	s.PeerJoined(1, 0)
	s.PeerJoined(2, 0)
	wantReveal(t, s.Reveal(1, t0, false), 0, 1)
	wantReveal(t, s.Reveal(2, t0, true), 2, 3) // còn chunk mới thì ưu tiên chunk mới
	s.PeerHas(1, 0)
	s.PeerHas(2, 2)
	s.PeerHas(2, 3)
	wantReveal(t, s.Reveal(2, t0, false))
	// Máy 2 kẹt: chunk 0 đã có máy 1 giữ (nhưng máy 2 không nối được tới máy 1)
	// thì hé lộ ngay; chunk 1 máy 1 mới bắt đầu tải thì chưa.
	wantReveal(t, s.Reveal(2, t0.Add(time.Second), true), 0)
	wantReveal(t, s.Reveal(2, t0.Add(10500*time.Millisecond), true), 1)
	wantReveal(t, s.Reveal(2, t0.Add(10600*time.Millisecond), true)) // không lặp lại
	// Máy 3 cũng kẹt: chunk 0 và 1 máy 2 đang tải thì chờ, lấy chunk khác trước.
	s.PeerJoined(3, 0)
	wantReveal(t, s.Reveal(3, t0.Add(10600*time.Millisecond), true), 2, 3)
}

// Máy chậm chỉ được xin ít chunk một lúc, và lúc cần gấp thì chọn máy nhanh nhất.
func TestPickFollowsSpeed(t *testing.T) {
	p := testPicker(10, 4)
	give(p, 0, true, 9)
	give(p, 1, false, 0, 1, 2, 3, 4, 9)
	give(p, 2, false, 0, 1, 2, 3, 4, 9)
	p.Measured(1, 2)    // 2 s một chunk
	p.Measured(2, 0.05) // rất nhanh
	for i, want := range []int{2, 2, 2, 2, 1} {
		c, from, ok := p.Pick()
		if !ok || from != want {
			t.Fatalf("lần %d: chọn máy %d (%v), mong đợi máy %d", i, from, ok, want)
		}
		p.Requested(from, c)
	}
	// Máy 2 đã đủ 4 chunk, máy 1 chậm nên chỉ được 1: chunk 9 phải lấy từ origin.
	for p.Inflight() < 6 {
		c, from, ok := p.Pick()
		if !ok || from != 0 || c != 9 {
			t.Fatalf("chọn chunk %d từ máy %d (%v), mong đợi chunk 9 từ origin", c, from, ok)
		}
		p.Requested(from, c)
	}
	if p.OnlySlow() {
		t.Error("còn đang tải từ máy nhanh mà coi như kẹt")
	}
	p.RemovePeer(2)
	p.Finished(0, 9, true)
	if !p.OnlySlow() {
		t.Error("chỉ còn chờ máy chậm mà không coi là kẹt")
	}
	// Máy chậm nối lại thì vẫn bị coi là chậm; đo lại vài lần thì được tin trở lại.
	p.RemovePeer(1)
	give(p, 1, false, 5, 6, 7, 8)
	if p.limit(1) != 1 {
		t.Errorf("máy chậm nối lại được xin %d chunk", p.limit(1))
	}
	for range 6 {
		p.Measured(1, 0.05)
	}
	if p.limit(1) != 4 {
		t.Errorf("máy đã nhanh trở lại mà chỉ được xin %d chunk", p.limit(1))
	}
	p.StillWaiting(1, 3)
	if p.limit(1) != 1 {
		t.Error("đang nợ chunk 3 s mà vẫn được xin nhiều")
	}
}

// Máy ôm nhiều chunk chưa chia được thì phải nhường máy đang tải đều.
func TestSeederPrefersPeersThatShare(t *testing.T) {
	s := NewSeeder(100, 2, time.Minute)
	for id := 1; id <= 3; id++ {
		s.PeerJoined(id, 0)
	}
	wantReveal(t, s.Reveal(1, t0, false), 0, 1)
	wantReveal(t, s.Reveal(2, t0, false), 2, 3)
	wantReveal(t, s.Reveal(3, t0, false), 4, 5)
	s.PeerHas(1, 0)
	s.PeerHas(1, 1)
	s.PeerHas(2, 2)
	s.PeerHas(3, 2)                       // máy 2 đã chia được chunk 2
	wantReveal(t, s.Reveal(1, t0, false)) // ôm chunk 0 và 1, chưa chia được: nhường
	wantReveal(t, s.Reveal(2, t0, false), 6)
	s.PeerHas(2, 0)
	wantReveal(t, s.Reveal(1, t0, false), 7, 8) // vừa có người lấy chunk 0
	s.PeerHas(1, 7)
	s.PeerHas(1, 8)
	wantReveal(t, s.Reveal(1, t0, false))
	wantReveal(t, s.Reveal(1, t0, true), 9, 10) // báo kẹt thì không bắt chờ nữa
	s.PeerHas(1, 9)
	wantReveal(t, s.Reveal(1, t0, false), 11)
}

// Máy qua relay chỉ được dùng cho chunk mà trong LAN không ai có.
func TestPickLANBeforeRelay(t *testing.T) {
	p := testPicker(3, 1)
	give(p, 0, true, 0, 1, 2) // origin ở mạng khác
	give(p, 7, false, 0, 1)   // người nhận ở mạng khác
	give(p, 8, false, 0)      // cùng LAN
	p.SetFar(0, true)
	p.SetFar(7, true)
	wantPick(t, p, 0, 8) // có sẵn trong LAN, dù chunk 2 hiếm hơn
	p.Requested(8, 0)
	wantPick(t, p, 2, 0) // trong LAN hết việc: chunk hiếm nhất, chỉ origin có
	p.Requested(0, 2)
	wantPick(t, p, 1, 7)
	p.Requested(7, 1)
	p.Finished(7, 1, true)
	wantNone(t, p)

	// Máy LAN bận thì chờ nó, không kéo thêm một bản qua relay.
	p = testPicker(2, 1)
	give(p, 7, false, 0)
	give(p, 8, false, 0, 1)
	p.SetFar(7, true)
	p.Requested(8, 1)
	wantNone(t, p)
	p.RemovePeer(8) // máy LAN rớt thì lấy qua relay
	wantPick(t, p, 0, 7)

	// Origin cùng LAN chưa hé lộ chunk 0: vẫn chờ nó. Nó thoát thì lấy qua relay.
	p.AddPeer(0, true)
	wantNone(t, p)
	p.RemovePeer(0)
	wantPick(t, p, 0, 7)
}
