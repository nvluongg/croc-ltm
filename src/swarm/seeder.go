package swarm

import "time"

// Seeder giúp origin chỉ phải gửi mỗi chunk khoảng MỘT lần (super-seeding,
// docsQ/03-ke-hoach.md mục 4.7).
//
// Nếu origin nói thật là "tôi có đủ mọi chunk" thì ai cũng xin origin. Vì vậy
// origin chỉ HÉ LỘ cho mỗi máy vài chunk mà chưa ai có. Máy đó tải xong, báo
// HAVE, rồi các máy khác lấy chunk từ nó; còn origin hé lộ tiếp chunk mới.
//
// Có những trường hợp cách này làm một máy bị kẹt: nó không nối được tới máy giữ
// chunk, hoặc chunk đã hé lộ cho một máy quá chậm. Khi đó máy bị kẹt gửi tin
// NEED và origin hé lộ thêm cho nó (tham số need của Reveal).
//
// Không dùng được từ nhiều goroutine nếu không có khoá bên ngoài.
type Seeder struct {
	window int           // số chunk đã hé lộ mà một máy chưa tải xong
	stale  time.Duration // hé lộ quá lâu mà chưa tải xong thì được hé lộ cho máy khác

	peers   map[int]*seedPeer
	holders []int // holders[c]: số máy đang nối đã có chunk c
	pending []int // pending[c]: số máy đang nối được hé lộ c mà chưa tải xong
	// next: mọi chunk trước vị trí này đều đã có người giữ hoặc đang được tải,
	// nên không phải duyệt lại từ đầu mỗi lần.
	next int
}

type seedPeer struct {
	have     *Bitfield
	revealed map[int]time.Time // chunk đã hé lộ mà chưa tải xong → lúc hé lộ
}

// NewSeeder tạo bộ hé lộ cho chunks chunk.
func NewSeeder(chunks, window int, stale time.Duration) *Seeder {
	return &Seeder{
		window: window, stale: stale, peers: map[int]*seedPeer{},
		holders: make([]int, chunks), pending: make([]int, chunks),
	}
}

// PeerJoined: vừa nối được với máy id.
func (s *Seeder) PeerJoined(id int) {
	s.PeerLeft(id)
	s.peers[id] = &seedPeer{have: NewBitfield(len(s.holders)), revealed: map[int]time.Time{}}
}

// PeerLeft: mất kết nối với máy id. Chunk mà chỉ nó giữ, hoặc chỉ nó đang tải,
// sẽ được hé lộ lại cho máy khác.
func (s *Seeder) PeerLeft(id int) {
	peer := s.peers[id]
	if peer == nil {
		return
	}
	delete(s.peers, id)
	for c := range peer.revealed {
		s.pending[c]--
		s.checkFresh(c)
	}
	for c := range s.holders {
		if peer.have.Has(c) {
			s.holders[c]--
			s.checkFresh(c)
		}
	}
}

// fresh: chưa máy nào có chunk c và chưa máy nào đang tải nó.
func (s *Seeder) fresh(c int) bool { return s.holders[c] == 0 && s.pending[c] == 0 }

func (s *Seeder) checkFresh(c int) {
	if s.fresh(c) {
		s.next = min(s.next, c)
	}
}

// PeerHas: máy id báo đã có chunk c.
func (s *Seeder) PeerHas(id, c int) {
	peer := s.peers[id]
	if peer == nil || !peer.have.Set(c) {
		return
	}
	s.holders[c]++
	if _, ok := peer.revealed[c]; ok {
		delete(peer.revealed, c)
		s.pending[c]--
	}
}

// Reveal trả về các chunk mới được hé lộ cho máy id. Gọi sau mỗi lần PeerJoined,
// PeerHas, PeerLeft.
//
// need = true khi máy đó báo đang kẹt (NEED). Lúc này, nếu không còn chunk mới
// thì origin hé lộ cả chunk đã có người khác giữ mà không ai đang tải, hoặc chunk
// hé lộ quá lâu mà chưa ai tải xong. Origin phải gửi lại vài chunk, đổi lại máy đó không bị kẹt.
func (s *Seeder) Reveal(id int, now time.Time, need bool) []int {
	peer := s.peers[id]
	if peer == nil {
		return nil
	}
	var chunks []int
	reveal := func(c int) {
		peer.revealed[c] = now
		s.pending[c]++
		chunks = append(chunks, c)
	}
	for ; s.next < len(s.holders) && len(peer.revealed) < s.window; s.next++ {
		if s.fresh(s.next) {
			reveal(s.next)
		}
	}
	if !need {
		return chunks
	}
	for c := 0; c < len(s.holders) && len(peer.revealed) < s.window; c++ {
		if _, already := peer.revealed[c]; already || peer.have.Has(c) {
			continue
		}
		// Có máy khác đang tải c thì chờ: rất có thể sắp lấy được từ máy đó. Nếu
		// không, hai máy cùng kẹt sẽ cùng tải một chunk từ origin.
		if s.pending[c] == 0 && s.holders[c] > 0 || s.stuck(c, now) {
			reveal(c)
		}
	}
	return chunks
}

// stuck: chunk c đã hé lộ từ lâu cho mọi máy đang giữ lời hứa mà chưa ai xong.
func (s *Seeder) stuck(c int, now time.Time) bool {
	var newest time.Time
	for _, peer := range s.peers {
		if at, ok := peer.revealed[c]; ok && at.After(newest) {
			newest = at
		}
	}
	return !newest.IsZero() && now.Sub(newest) >= s.stale
}
