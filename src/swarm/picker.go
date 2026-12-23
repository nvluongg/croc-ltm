package swarm

import (
	"math/rand/v2"
	"slices"
)

// Picker quyết định máy này xin chunk nào, từ ai. Nó không biết gì về mạng hay
// thời gian: node.go báo cho nó mọi việc xảy ra, rồi hỏi Pick.
//
// Quy tắc (docsQ/03-ke-hoach.md mục 4.6):
//
//  1. Chỉ xét chunk mình chưa có, chưa xin, và có máy đang rảnh giữ nó.
//  2. Chunk lấy được trong LAN đi trước; chỉ xin qua relay khi trong LAN không còn
//     gì để xin, và không xin qua relay chunk mà trong LAN đã có máy giữ. Vì vậy
//     máy cùng LAN với origin không kéo dữ liệu qua relay.
//  3. Chọn chunk HIẾM NHẤT, tức ít máy có nhất. Chunk hiếm được nhân bản trước
//     thì không bị mất khi máy giữ nó rớt mạng. Nhiều chunk hiếm như nhau thì
//     chọn ngẫu nhiên, để mọi người không cùng xin một chunk.
//  4. Lấy từ thành viên trước, từ origin sau; cùng loại thì chọn máy có thời gian
//     chờ ngắn nhất, tính từ tốc độ đo được và số chunk đang xin nó.
//  5. Xin mỗi máy vừa đủ lượng nó gửi được trong khoảng một giây (limit). Nếu
//     không, vài máy upload yếu sẽ giữ hết chỗ xin và cả nhóm phải chờ chúng.
//
// Không dùng được từ nhiều goroutine nếu không có khoá bên ngoài.
type Picker struct {
	maxPerPeer int
	rand       *rand.Rand

	mine      *Bitfield
	requested map[int][]int // chunk → các máy đang được xin (thường là một, xem PickAgain)
	peers     map[int]*pickerPeer
	holders   []int // holders[c]: số máy đang nối có chunk c
	// slowness[id]: máy id mất bao nhiêu GIÂY để đưa một chunk. Chưa đo thì không
	// có. Giữ lại cả khi mất kết nối: máy chậm nối lại không được coi như máy mới.
	slowness map[int]float64
}

type pickerPeer struct {
	origin   bool
	far      bool // nối qua relay, không cùng LAN
	have     *Bitfield
	inflight int // số chunk đang xin từ máy này
}

// NewPicker tạo bộ chọn cho máy đang có các chunk trong mine. Xin mỗi máy tối đa
// maxPerPeer chunk cùng lúc.
func NewPicker(mine *Bitfield, maxPerPeer int, r *rand.Rand) *Picker {
	return &Picker{
		maxPerPeer: maxPerPeer, rand: r, mine: mine.Clone(),
		requested: map[int][]int{}, peers: map[int]*pickerPeer{}, holders: make([]int, mine.Len()),
		slowness: map[int]float64{},
	}
}

// AddPeer: vừa nối được với máy id. Chưa biết nó có gì.
func (p *Picker) AddPeer(id int, origin bool) {
	p.RemovePeer(id)
	p.peers[id] = &pickerPeer{origin: origin, have: NewBitfield(p.mine.Len())}
}

// SetFar: máy id nối qua relay (far) hay nối thẳng.
func (p *Picker) SetFar(id int, far bool) { p.peers[id].far = far }

// RemovePeer: mất kết nối với máy id. Các chunk đang xin nó được xin lại từ máy
// khác.
func (p *Picker) RemovePeer(id int) {
	peer := p.peers[id]
	if peer == nil {
		return
	}
	for c := range p.holders {
		if peer.have.Has(c) {
			p.holders[c]--
		}
	}
	for c := range p.requested {
		p.unrequest(id, c)
	}
	delete(p.peers, id)
}

// PeerHas: máy id báo vừa có chunk c.
func (p *Picker) PeerHas(id, c int) {
	if peer := p.peers[id]; peer != nil && peer.have.Set(c) {
		p.holders[c]++
	}
}

// Requested ghi nhận đã xin chunk c từ máy id.
func (p *Picker) Requested(id, c int) {
	if peer := p.peers[id]; peer != nil {
		p.requested[c] = append(p.requested[c], id)
		peer.inflight++
	}
}

// unrequest bỏ yêu cầu chunk c tới máy id. Trả về false nếu không có.
func (p *Picker) unrequest(id, c int) bool {
	asked := p.requested[c]
	i := slices.Index(asked, id)
	if i < 0 {
		return false
	}
	if len(asked) == 1 {
		delete(p.requested, c)
	} else {
		p.requested[c] = slices.Delete(asked, i, i+1)
	}
	p.peers[id].inflight--
	return true
}

// RequestedFrom cho biết có đang xin chunk c từ máy id không.
func (p *Picker) RequestedFrom(id, c int) bool {
	return slices.Contains(p.requested[c], id)
}

// Finished: yêu cầu chunk c tới máy id đã kết thúc. ok = false nghĩa là máy đó
// không đưa được chunk, nên coi như nó không có.
func (p *Picker) Finished(id, c int, ok bool) {
	if !p.unrequest(id, c) {
		return
	}
	if ok {
		p.mine.Set(c)
	} else if peer := p.peers[id]; peer.have.Has(c) {
		peer.have.Clear(c)
		p.holders[c]--
	}
}

// Got: đã có chunk c, không cần biết từ đâu.
func (p *Picker) Got(c int) { p.mine.Set(c) }

// CancelOthers bỏ mọi yêu cầu còn lại cho chunk c (đã nhận được rồi) và trả về
// các máy đang được xin, để báo chúng khỏi gửi.
func (p *Picker) CancelOthers(c int) []int {
	others := slices.Clone(p.requested[c])
	for _, id := range others {
		p.unrequest(id, c)
	}
	return others
}

// maxAsked: một chunk được xin tối đa từ chừng này máy cùng lúc.
const maxAsked = 3

// PickAgain chọn máy NHANH NHẤT để xin thêm chunk c, ngoài các máy đang được xin.
// Dùng khi chunk đang chờ máy chậm, và ở cuối lần tải (endgame).
func (p *Picker) PickAgain(c int) (peer int, ok bool) {
	asked := p.requested[c]
	if len(asked) == 0 || len(asked) >= maxAsked || p.mine.Has(c) {
		return 0, false
	}
	best := -1
	for id, peer := range p.peers {
		if slices.Contains(asked, id) || peer.inflight >= p.limit(id) || !peer.have.Has(c) {
			continue
		}
		// Lúc này cần nhanh nhất, không ưu tiên thành viên hơn origin nữa.
		if best < 0 || p.waitFor(id) < p.waitFor(best) || (p.waitFor(id) == p.waitFor(best) && p.better(id, best)) {
			best = id
		}
	}
	return best, best >= 0
}

// Measured ghi nhận máy id vừa đưa xong một chunk sau seconds giây.
func (p *Picker) Measured(id int, seconds float64) {
	old, known := p.slowness[id]
	if !known {
		old = seconds
	}
	p.slowness[id] = (old + seconds) / 2
}

// StillWaiting: máy id đang nợ một chunk đã seconds giây mà chưa đưa xong, nên nó
// chậm ít nhất chừng đó. Nhờ vậy không phải đợi xong chunk mới biết là chậm.
func (p *Picker) StillWaiting(id int, seconds float64) {
	if seconds > p.slowness[id] {
		p.slowness[id] = seconds
	}
}

// limit: được xin máy id tối đa bao nhiêu chunk cùng lúc.
func (p *Picker) limit(id int) int {
	slow, known := p.slowness[id]
	if !known || slow*float64(p.maxPerPeer) <= 1 {
		return p.maxPerPeer
	}
	return max(1, int(1/slow))
}

// slow: máy id không đưa nổi một chunk trong một giây.
func (p *Picker) slow(id int) bool { return p.slowness[id] > 1 }

// OnlySlow: mọi chunk đang xin đều nằm ở các máy chậm (hoặc không xin được gì).
func (p *Picker) OnlySlow() bool {
	for _, asked := range p.requested {
		for _, id := range asked {
			if !p.slow(id) {
				return false
			}
		}
	}
	return true
}

// waitFor ước tính bao lâu thì máy id đưa xong một chunk xin bây giờ.
func (p *Picker) waitFor(id int) float64 {
	return float64(p.peers[id].inflight+1) * p.slowness[id]
}

// Inflight là tổng số chunk đang xin.
func (p *Picker) Inflight() int { return len(p.requested) }

// Pick chọn chunk và máy để xin tiếp. ok = false: hiện không có gì để xin.
func (p *Picker) Pick() (chunk, peer int, ok bool) {
	best, bestPeer, rarest, ties, far := -1, -1, 0, 0, false
	for c, holders := range p.holders {
		if holders == 0 || p.mine.Has(c) || (best >= 0 && !far && holders > rarest) {
			continue
		}
		if _, asked := p.requested[c]; asked {
			continue
		}
		from := p.source(c)
		if from < 0 {
			continue // các máy giữ chunk này đều đang bận
		}
		fromFar := p.peers[from].far
		switch {
		case best < 0 || (far && !fromFar) || (far == fromFar && holders < rarest):
			ties = 0 // hơn hẳn chunk đang chọn
		case far != fromFar || holders > rarest:
			continue
		}
		// Giữa các chunk hiếm như nhau, chunk thứ k được chọn với xác suất 1/k;
		// kết quả là mọi chunk có cơ hội bằng nhau mà không cần lưu danh sách.
		ties++
		if p.rand.IntN(ties) == 0 {
			best, bestPeer = c, from
		}
		rarest, far = holders, fromFar
	}
	return best, bestPeer, best >= 0
}

// source chọn máy để xin chunk c, hoặc -1 nếu không máy nào còn chỗ.
func (p *Picker) source(c int) int {
	best, inLAN := -1, false
	for id, peer := range p.peers {
		// Origin cùng LAN thì có đủ mọi chunk, chỉ là chưa hé lộ hết.
		if !peer.far && (peer.origin || peer.have.Has(c)) && !p.slow(id) {
			inLAN = true
		}
		if !peer.have.Has(c) {
			continue
		}
		if peer.inflight >= p.limit(id) {
			continue
		}
		if best < 0 || p.better(id, best) {
			best = id
		}
	}
	if best >= 0 && inLAN && p.peers[best].far {
		return -1 // đợi máy trong LAN rảnh, khỏi kéo thêm một bản qua relay
	}
	return best
}

func (p *Picker) better(aID, bID int) bool {
	a, b := p.peers[aID], p.peers[bID]
	if a.far != b.far {
		return !a.far
	}
	if a.origin != b.origin {
		return !a.origin // origin để dành cho chunk chưa ai có
	}
	if x, y := p.waitFor(aID), p.waitFor(bID); x != y {
		return x < y
	}
	if a.inflight != b.inflight {
		return a.inflight < b.inflight
	}
	return aID < bID // hoà thì theo ID, để kết quả không phụ thuộc thứ tự duyệt map
}
