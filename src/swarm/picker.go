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
//  2. Chọn chunk HIẾM NHẤT, tức ít máy có nhất. Chunk hiếm được nhân bản trước
//     thì không bị mất khi máy giữ nó rớt mạng. Nhiều chunk hiếm như nhau thì
//     chọn ngẫu nhiên, để mọi người không cùng xin một chunk.
//  3. Lấy từ thành viên trước, từ origin sau; cùng loại thì chọn máy mình đang
//     xin ít nhất.
//
// Không dùng được từ nhiều goroutine nếu không có khoá bên ngoài.
type Picker struct {
	maxPerPeer int
	rand       *rand.Rand

	mine      *Bitfield
	requested map[int][]int // chunk → các máy đang được xin (thường là một, xem PickAgain)
	peers     map[int]*pickerPeer
	holders   []int // holders[c]: số máy đang nối có chunk c
}

type pickerPeer struct {
	origin   bool
	have     *Bitfield
	inflight int // số chunk đang xin từ máy này
}

// NewPicker tạo bộ chọn cho máy đang có các chunk trong mine. Xin mỗi máy tối đa
// maxPerPeer chunk cùng lúc.
func NewPicker(mine *Bitfield, maxPerPeer int, r *rand.Rand) *Picker {
	return &Picker{
		maxPerPeer: maxPerPeer, rand: r, mine: mine.Clone(),
		requested: map[int][]int{}, peers: map[int]*pickerPeer{}, holders: make([]int, mine.Len()),
	}
}

// AddPeer: vừa nối được với máy id. Chưa biết nó có gì.
func (p *Picker) AddPeer(id int, origin bool) {
	p.RemovePeer(id)
	p.peers[id] = &pickerPeer{origin: origin, have: NewBitfield(p.mine.Len())}
}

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

// PickAgain chọn chunk c cho lần xin THỨ HAI, từ một máy khác với máy đang được
// xin (endgame). Dùng ở cuối lần tải, khi chỉ còn chờ vài chunk từ máy chậm.
func (p *Picker) PickAgain(c int) (peer int, ok bool) {
	asked := p.requested[c]
	if len(asked) != 1 || p.mine.Has(c) {
		return 0, false
	}
	first := p.peers[asked[0]]
	full := first.inflight
	first.inflight = p.maxPerPeer // tạm coi là đã đầy, để source chọn máy khác
	id := p.source(c)
	first.inflight = full
	return id, id >= 0
}

// Inflight là tổng số chunk đang xin.
func (p *Picker) Inflight() int { return len(p.requested) }

// Pick chọn chunk và máy để xin tiếp. ok = false: hiện không có gì để xin.
func (p *Picker) Pick() (chunk, peer int, ok bool) {
	best, bestPeer, rarest, ties := -1, -1, 0, 0
	for c, holders := range p.holders {
		if holders == 0 || p.mine.Has(c) || (best >= 0 && holders > rarest) {
			continue
		}
		if _, asked := p.requested[c]; asked {
			continue
		}
		from := p.source(c)
		if from < 0 {
			continue // các máy giữ chunk này đều đang bận
		}
		if best < 0 || holders < rarest {
			ties = 0
		}
		// Giữa các chunk hiếm như nhau, chunk thứ k được chọn với xác suất 1/k;
		// kết quả là mọi chunk có cơ hội bằng nhau mà không cần lưu danh sách.
		ties++
		if p.rand.IntN(ties) == 0 {
			best, bestPeer = c, from
		}
		rarest = holders
	}
	return best, bestPeer, best >= 0
}

// source chọn máy để xin chunk c, hoặc -1 nếu không máy nào còn chỗ.
func (p *Picker) source(c int) int {
	best := -1
	for id, peer := range p.peers {
		if peer.inflight >= p.maxPerPeer || !peer.have.Has(c) {
			continue
		}
		if best < 0 || betterPeer(id, peer, best, p.peers[best]) {
			best = id
		}
	}
	return best
}

func betterPeer(aID int, a *pickerPeer, bID int, b *pickerPeer) bool {
	if a.origin != b.origin {
		return !a.origin // origin để dành cho chunk chưa ai có
	}
	if a.inflight != b.inflight {
		return a.inflight < b.inflight
	}
	return aID < bID // hoà thì theo ID, để kết quả không phụ thuộc thứ tự duyệt map
}
