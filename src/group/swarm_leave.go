package group

// swarm_leave.go: ai được thoát, và thoát lúc nào (docsQ/03-ke-hoach.md mục 4.9).
//
// Quy tắc: không ai bị bắt ở lại theo tên, chỉ cần LUÔN CÒN HAI MÁY đủ dữ liệu
// (holdersNeeded) mà mọi máy chưa xong đang nối tới.
//
//   - Origin được thoát khi có hai member như vậy (safeHolders). Nó báo cho mọi
//     member (group-swarm-handover), chờ trả lời rồi mới thoát.
//   - Member đã xong được thoát ngay khi origin còn đó, vì origin giữ đủ dữ liệu.
//   - Không còn origin thì member muốn về phải được HAI máy đủ dữ liệu khác nhận
//     lời ở lại (canGo). Máy đã nhận lời, đến lượt nó muốn về, cũng phải hỏi như
//     vậy, nên lúc nào cũng còn ít nhất hai máy.
//
// Ctrl+C luôn thoát ngay, không hỏi ai.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/message"
	"github.com/schollz/croc/v11/src/swarm"
)

// holdersNeeded: cần hai máy chứ không phải một, để một máy tắt đột ngột thì
// những máy chưa xong vẫn nhận tiếp được.
const holdersNeeded = 2

// Các mốc thời gian. Là biến để test chạy nhanh.
var (
	handoverTimeout  = 10 * time.Second // origin chờ member trả lời bàn giao
	soloStallLimit   = 5 * time.Minute  // mất origin, không có thêm chunk nào thì dừng
	soloStuckNotice  = 10 * time.Second // kẹt chừng này thì hướng dẫn mở lại nhóm
	soloQuietLimit   = 5 * time.Second  // mọi máy đang nối đều đủ liên tục chừng này thì về
	soloIdleLimit    = 10 * time.Minute // không ai xin gì trong chừng này thì về
	stayAnswerLimit  = 5 * time.Second
	stayAskAgainWait = 3 * time.Second
)

// ---------------------------------------------------------------------------
// Phía origin
// ---------------------------------------------------------------------------

// handover là một lần bàn giao đang chờ trả lời.
type handover struct {
	holders []int
	waiting map[int]bool // member chưa trả lời
	sentAt  time.Time
}

// safeHolders chọn các member để origin giao lại nhóm. full là các máy đã đủ dữ
// liệu; unfinished là các máy chưa xong kèm danh sách máy mà nó đang nối. Trả về
// false nếu có máy chưa xong nào không nối tới đủ holdersNeeded máy đủ dữ liệu.
func safeHolders(full []int, unfinished map[int][]int) ([]int, bool) {
	var holders []int
	for id, connected := range unfinished {
		usable := slices.DeleteFunc(slices.Clone(connected), func(other int) bool {
			return other == id || !slices.Contains(full, other)
		})
		slices.Sort(usable)
		usable = slices.Compact(usable)
		if len(usable) < holdersNeeded {
			return nil, false
		}
		holders = append(holders, usable[:holdersNeeded]...)
	}
	slices.Sort(holders)
	return slices.Compact(holders), true
}

func (o *Origin) swarmHolders() ([]int, bool) {
	var full []int
	unfinished := map[int][]int{}
	for _, id := range o.order {
		switch m := o.members[id]; {
		case !m.online:
		case m.status == statusDone && !m.banned:
			full = append(full, id)
		case m.status == statusReceiving:
			unfinished[id] = m.swarm.progress.Connected
		case m.status == statusWaiting: // vừa vào, chưa bắt đầu nhận
			return nil, false
		}
	}
	return safeHolders(full, unfinished)
}

// requestLeave: người gửi nhấn Enter sau khi nhóm đã bắt đầu.
func (o *Origin) requestLeave() {
	if o.swarm.leaving {
		return
	}
	o.swarm.leaving = true
	if _, ok := o.swarmHolders(); !ok {
		o.printf("Chưa thoát an toàn được: mỗi máy chưa xong cần nối tới %d máy đã nhận đủ. Sẽ tự thoát ngay khi đủ điều kiện (Ctrl+C để thoát ngay).", holdersNeeded)
	}
}

// checkHandover tiến hành việc bàn giao, gọi trong swarmTick. Khi xong thì đặt
// o.swarm.left để Run kết thúc.
func (o *Origin) checkHandover(now time.Time) {
	s := o.swarm
	holders, safe := o.swarmHolders()
	if h := s.handover; h != nil {
		stillFull := !slices.ContainsFunc(h.holders, func(id int) bool {
			return !o.members[id].online || o.members[id].banned
		})
		for id := range h.waiting {
			if !o.members[id].online {
				delete(h.waiting, id)
			}
		}
		switch {
		case !safe || !stillFull:
			o.printf("[!] Hủy bàn giao vì vừa có máy rớt hoặc vào thêm. Sẽ thử lại.")
			s.handover = nil
		case len(h.waiting) == 0:
			s.left = true
		case now.Sub(h.sentAt) >= handoverTimeout:
			o.printf("[!] %d máy không trả lời bàn giao. Sẽ thử lại.", len(h.waiting))
			s.handover = nil
		}
		return
	}
	if !safe {
		return
	}
	if !s.leaving {
		if !s.saidSafe {
			s.saidSafe = true
			o.printf("Đã có %d máy khác giữ đủ dữ liệu: %s. Có thể thoát an toàn, nhấn Enter.", len(holders), o.memberNames(holders))
		}
		return
	}
	h := &handover{holders: holders, waiting: map[int]bool{}, sentAt: now}
	for _, id := range o.order {
		m := o.members[id]
		if m.online && m.ctl.send(message.TypeGroupSwarmHandover, swarmHandoverMsg{Holders: holders}) == nil {
			h.waiting[id] = true
		}
	}
	s.handover = h
}

func (o *Origin) memberNames(ids []int) string {
	var text strings.Builder
	for i, id := range ids {
		if i > 0 {
			text.WriteString(", ")
		}
		text.WriteString(fmt.Sprintf("#%d %s", id, o.members[id].name))
	}
	return text.String()
}

// ---------------------------------------------------------------------------
// Phía member
// ---------------------------------------------------------------------------

// leaveState: máy này đang xin về hay đã hứa ở lại. Có khóa riêng vì câu hỏi của
// máy khác tới từ goroutine của Node.
type leaveState struct {
	mu       sync.Mutex
	full     bool // đã lưu xong file
	leaving  bool // người dùng muốn về
	promises int  // số lần đã hứa ở lại; đổi trong lúc đang xin thì phải xin lại
	gone     bool // đã quyết định về, không hứa gì nữa
}

// answer: máy peer muốn về và hỏi máy self có ở lại không. Hai máy cùng xin về
// một lúc thì máy có ID nhỏ hơn được về trước.
func (l *leaveState) answer(self, peer int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.full || l.gone || (l.leaving && self < peer) {
		return false
	}
	l.promises++
	return true
}

// canGo hỏi các máy đủ dữ liệu khác; đủ holdersNeeded máy nhận lời thì trả về
// true, và từ lúc đó máy này không hứa ở lại với ai nữa.
func (l *leaveState) canGo(holders []int, ask func(peer int) bool) bool {
	l.mu.Lock()
	l.leaving = true
	before := l.promises
	l.mu.Unlock()
	staying := 0
	for _, id := range holders {
		if staying < holdersNeeded && ask(id) {
			staying++
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// Trong lúc hỏi mà máy này lại hứa ở lại cho máy khác về thì các câu trả lời
	// trên có thể không còn đủ: hỏi lại từ đầu ở lần sau.
	if staying < holdersNeeded || l.promises != before {
		return false
	}
	l.gone = true
	return true
}

func (s *memberSwarm) isFinished() bool {
	s.leave.mu.Lock()
	defer s.leave.mu.Unlock()
	return s.leave.full
}

// isLeaving: người dùng đã xin về nhưng chưa về được.
func (s *memberSwarm) isLeaving() bool {
	s.leave.mu.Lock()
	defer s.leave.mu.Unlock()
	return s.leave.leaving
}

// onSwarmHandover: origin sắp thoát. Từ giờ máy này coi như không còn origin.
func (mem *member) onSwarmHandover(m message.Message) {
	var h swarmHandoverMsg
	if err := decode(m, &h); err != nil {
		mem.printf("[?] %s hỏng: %v", m.Type, err)
		return
	}
	mem.swarm.mu.Lock()
	mem.swarm.handedOver = true
	mem.swarm.mu.Unlock()
	if err := mem.ctl.send(message.TypeGroupSwarmHandoverOK, struct{}{}); err != nil {
		return // origin đã đi: loop sẽ thấy
	}
	if slices.Contains(h.Holders, mem.welcome.MemberID) {
		mem.printf("Người gửi sắp thoát và nhờ máy này giữ dữ liệu cho các máy chưa xong.")
	}
}

// userLeaves: người dùng nhấn Enter (hoặc chạy với --leave-when-done và vừa xong).
// Trả về true nếu được về ngay.
func (mem *member) userLeaves() bool {
	s := mem.swarm
	if s == nil {
		return false
	}
	if !s.isFinished() {
		mem.printf("Máy này chưa nhận đủ. Muốn dừng thì nhấn Ctrl+C; phần đã tải được giữ lại để lần sau tải tiếp.")
		return false
	}
	s.mu.Lock()
	handedOver := s.handedOver
	s.mu.Unlock()
	s.leave.mu.Lock()
	defer s.leave.mu.Unlock()
	s.leave.leaving = true
	if handedOver {
		return false // runSolo sẽ hỏi các máy khác
	}
	s.leave.gone = true
	return true
}

// runSolo tiếp tục khi không còn origin: chưa đủ thì tải tiếp từ các member khác,
// đủ rồi thì ở lại giúp cho tới khi được về. Trong lúc đó vẫn tìm người mở lại nhóm;
// gặp thì trả về entry để theo người đó.
func (mem *member) runSolo(ctx context.Context, lost error) (*groupEntry, *MemberResult, error) {
	s := mem.swarm
	mem.ctl.close() // để relay bỏ room cũ, người mở lại mới dùng được room đó
	s.mu.Lock()
	s.latest.lost = true
	handedOver, refused, others := s.handedOver, s.refused, len(s.latest.peers)
	s.mu.Unlock()
	node, _ := s.stats()
	switch {
	case handedOver:
		mem.printf("Người gửi đã thoát. Các thành viên tự trao đổi phần còn lại.")
	case node == nil:
		mem.printf("[!] Mất kết nối với người gửi (%v). Đang chờ nhóm được mở lại, tối đa %.0f phút.", lost, soloStallLimit.Minutes())
	default:
		mem.printf("[!] Mất kết nối với người gửi (%v). Tiếp tục trao đổi với các thành viên khác.", lost)
	}
	s.work.Go(func() { _ = mem.applySwarmPeers(ctx) }) // bỏ origin khỏi danh sách, để không thử nối lại mãi

	seekCtx, stopSeeking := context.WithCancel(ctx)
	defer stopSeeking()
	found := make(chan *groupEntry)
	wait := seekFirst
	if refused {
		wait = refusedRetry
	}
	go mem.seekOrigin(seekCtx, mem.welcome, others, wait, found)

	ticker := time.NewTicker(min(time.Second, soloQuietLimit/4))
	defer ticker.Stop()
	now := time.Now()
	lastHave, haveAt := -1, now       // lần cuối máy này có thêm chunk
	lastSent, sentAt := int64(0), now // lần cuối máy này gửi được gì cho máy khác
	quietSince := now                 // từ lúc nào mọi máy đang nối đều đủ
	var askedAt time.Time
	saidWaiting, saidStuck := false, false
	for {
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case entry := <-found:
			return entry, nil, nil
		case err := <-s.failed:
			return nil, nil, err
		case <-mem.leaveSignal:
			if mem.userLeaves() {
				return nil, mem.swarmResult(), nil
			}
		case <-ticker.C:
		}
		now = time.Now()
		node, stats := s.stats()
		if stats.Have != lastHave {
			lastHave, haveAt = stats.Have, now
		}
		if progress := swarmProgressOf(stats); progress.Sent != lastSent {
			lastSent, sentAt = progress.Sent, now
		}
		if !s.isFinished() {
			stuck := now.Sub(haveAt)
			if node != nil && stats.Have == stats.Total {
				stuck = 0 // đủ rồi, đang lưu file
			}
			if stuck >= soloStuckNotice && !saidStuck {
				saidStuck = true
				mem.printf("[!] Không còn máy nào gửi tiếp được. Chờ thêm tối đa %.0f phút: %s.", (soloStallLimit - stuck).Minutes(), reopenHint)
			}
			if stuck >= soloStallLimit {
				return nil, nil, fmt.Errorf("không còn máy nào gửi tiếp được (đã có %d/%d chunk). %s", stats.Have, stats.Total, resumeHint)
			}
			quietSince = now
			continue
		}
		holders, needy := splitPeers(stats)
		if len(needy) > 0 {
			quietSince = now
		}
		s.leave.mu.Lock()
		leaving := s.leave.leaving
		s.leave.mu.Unlock()
		switch {
		case now.Sub(quietSince) >= soloQuietLimit:
			mem.printf("Mọi máy đang nối đều đã nhận đủ. Kết thúc.")
			return nil, mem.swarmResult(), nil
		case now.Sub(sentAt) >= soloIdleLimit:
			mem.printf("Không máy nào cần gì nữa. Kết thúc.")
			return nil, mem.swarmResult(), nil
		case !leaving:
			if !saidWaiting && len(needy) > 0 {
				saidWaiting = true
				mem.printf("Đang giúp %d máy chưa xong. Nhấn Enter để xin về, Ctrl+C để thoát ngay.", len(needy))
			}
		case now.Sub(askedAt) >= min(stayAskAgainWait, soloQuietLimit):
			askedAt = now
			if len(needy) == 0 {
				return nil, mem.swarmResult(), nil
			}
			ok := s.leave.canGo(holders, func(peer int) bool {
				askCtx, cancel := context.WithTimeout(ctx, stayAnswerLimit)
				defer cancel()
				return node.AskStay(askCtx, peer)
			})
			if ok {
				mem.printf("Đã có %d máy khác ở lại thay. Cảm ơn bạn đã giúp.", holdersNeeded)
				return nil, mem.swarmResult(), nil
			}
			if !mem.saidStay {
				mem.saidStay = true
				mem.printf("Còn %d máy chưa xong và chưa đủ %d máy khác ở lại. Máy này sẽ tự thoát ngay khi được (Ctrl+C để thoát ngay).", len(needy), holdersNeeded)
			}
		}
	}
}

// splitPeers chia các máy đang nối (trừ origin) thành máy đủ dữ liệu và máy còn thiếu.
func splitPeers(stats swarm.Stats) (full, needy []int) {
	for _, id := range stats.Connected {
		switch {
		case id == originID:
		case stats.PeerHave[id] == stats.Total:
			full = append(full, id)
		default:
			needy = append(needy, id)
		}
	}
	return full, needy
}

// swarmResult: kết quả khi member tự kết thúc, không chờ group-finished.
func (mem *member) swarmResult() *MemberResult {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	return &MemberResult{MemberID: mem.welcome.MemberID, FilePath: mem.received}
}

// resumeHint in ra khi member phải dừng mà chưa nhận đủ.
const resumeHint = "Phần đã tải được giữ lại: " + reopenHint +
	", rồi máy này chạy lại `croc group join` với mã đó và cùng thư mục nhận."

var errSwarmFailed = errors.New("không lưu được dữ liệu")
