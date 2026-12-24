package group

// reopen.go: mở lại nhóm bằng CÙNG mã khi người gửi hỏng hoặc đã thoát
// (docsQ/03-ke-hoach.md, Phase 12). Chỉ có ở chế độ swarm.
//
// Phía mở lại: ai có đủ dữ liệu cũng làm được, bằng `croc group send --reuse-code`.
// Mỗi nhóm chỉ được có một người gửi. Vì vậy người gửi luôn giữ một room riêng trên
// relay (originRoom); người muốn mở lại phải vào room đó hỏi trước (claimGroup).
//
// Phía thành viên: mất người gửi thì vừa trao đổi tiếp với nhau (runSolo) vừa tìm
// người mở lại (seekOrigin). Gặp rồi thì so dữ liệu, đúng mới theo.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"net"
	"strings"
	"time"

	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/message"
	"github.com/schollz/croc/v11/src/swarm"
	"github.com/schollz/croc/v11/src/tcp"
	"golang.org/x/time/rate"
)

// Các mốc thời gian. Là biến để test chạy nhanh.
var (
	claimWait    = 3 * time.Second  // hỏi chừng này mà không ai trả lời thì nhóm chưa có người gửi
	seekFirst    = 2 * time.Second  // mất người gửi chừng này thì bắt đầu tìm
	seekMin      = 10 * time.Second // khoảng cách dài nhất giữa hai lần tìm, khi nhóm ít máy
	seekPerPeer  = 5 * time.Second  // nhóm N máy thì mỗi máy tìm thưa hơn: N lần giá trị này
	refusedRetry = 30 * time.Second // gặp người gửi có dữ liệu khác: chờ rồi mới tìm lại
)

var errGroupTaken = errors.New("nhóm này đang có người gửi (hoặc có người khác cũng đang mở lại). " +
	"Muốn nhận thì dùng `croc group join`; muốn tạo nhóm mới thì bỏ --reuse-code")

// dataCode là mã kiểm tra ngắn của dữ liệu, dạng "3f2a-91c4-0b7d-e512". Hai máy thấy
// cùng mã thì có cùng dữ liệu: đây là 64 bit đầu của SHA-256, đủ dài để không ai tạo
// được dữ liệu khác mà trùng mã. Người vào muộn so mã này với một máy tin được, vì ai
// có mã nhóm cũng mở lại nhóm được.
func dataCode(m *swarm.Manifest) string {
	id := m.ID()
	return strings.Join([]string{id[:4], id[4:8], id[8:12], id[12:16]}, "-")
}

// ---------------------------------------------------------------------------
// Phía người gửi: mỗi nhóm chỉ có một người gửi
// ---------------------------------------------------------------------------

// originRoom là room mà người gửi của nhóm giữ suốt lúc chạy.
func originRoom(roomWords string) string {
	sum := sha256.Sum256([]byte("croc-group-v1|origin|" + roomWords))
	return hex.EncodeToString(sum[:])
}

// Tin trong originRoom, không mã hóa: chỉ có vài số ngẫu nhiên. Câu trả lời luôn nhắc
// lại số của người hỏi, vì relay giữ các tin gửi lúc room mới có một người rồi mới
// chuyển, nên người vào sau có thể nhận được tin cũ.
//
//	hỏi:      ask|<số của tôi>
//	trả lời:  held|<số của bạn>               nhóm đã có người gửi
//	          rival|<số của bạn>|<số của tôi>  tôi cũng đang xin
const originTalk = "croc-group-origin"

// originSeat là chỗ của người gửi trong originRoom.
type originSeat struct {
	relay, relayPass, room string
	conn                   *comm.Comm
	heard                  <-chan []string // tin của người kia; đóng khi mất kết nối
}

func newOriginSeat(relay, relayPass string, code groupCode) *originSeat {
	return &originSeat{relay: relay, relayPass: relayPass, room: originRoom(code.roomWords)}
}

func (s *originSeat) connect(ctx context.Context) error {
	conn, _, _, _, err := tcp.ConnectToTCPServerControlContext(ctx, s.relay, s.relayPass, s.room, relayDialTimeout)
	if err != nil {
		return err
	}
	heard := make(chan []string)
	s.conn, s.heard = conn, heard
	stop := context.AfterFunc(ctx, conn.Close)
	go func() {
		defer close(heard)
		defer stop()
		for {
			data, err := conn.ReceiveWithDeadlineLimit(time.Now().Add(24*time.Hour), 1024)
			if err != nil {
				return
			}
			words := strings.Split(string(data), "|")
			if len(words) < 3 || words[0] != originTalk {
				continue // ping của relay, hoặc tin lạ
			}
			select {
			case heard <- words[1:]:
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}

// say gửi một tin. Lỗi thì bỏ qua: goroutine đọc sẽ thấy mất kết nối.
func (s *originSeat) say(words ...string) {
	_ = s.conn.Connection().SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = s.conn.Send([]byte(originTalk + "|" + strings.Join(words, "|")))
}

// claim xin làm người gửi của nhóm; trả về errGroupTaken nếu đã có người gửi. Hai
// người cùng xin một lúc thì ai có số ngẫu nhiên lớn hơn được.
func (s *originSeat) claim(ctx context.Context) error {
	mine := rand.Text()
	deadline := time.After(claimWait)
	for {
		if err := s.connect(ctx); err != nil {
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case isRoomFull(err):
				return errGroupTaken
			case isRateLimited(err):
				return errRelayRateLimited
			}
			return fmt.Errorf("không vào được relay %s: %w", s.relay, err)
		}
		s.say("ask", mine)
		for connected := true; connected; {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline:
				return nil
			case words, ok := <-s.heard:
				switch {
				case !ok:
					connected = false // người kia vừa bỏ cuộc: relay đóng cả room
				case words[0] == "ask":
					s.say("rival", words[1], mine)
				case words[1] != mine:
				case words[0] == "held", words[0] == "rival" && len(words) == 3 && words[2] > mine:
					s.conn.Close()
					return errGroupTaken
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// hold giữ chỗ tới khi ctx bị hủy, và trả lời những ai tới hỏi.
func (s *originSeat) hold(ctx context.Context) {
	for {
		if s.heard != nil {
			for words := range s.heard {
				if words[0] == "ask" {
					s.say("held", words[1])
				}
			}
		}
		// Người hỏi đi thì relay đóng cả room: vào lại.
		wait := time.Second
		if err := s.connect(ctx); err == nil {
			continue
		} else if isRateLimited(err) {
			wait = rateLimitBackoff
		} else if isRoomFull(err) {
			wait = fullRoomRetry
		}
		s.heard = nil
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// ---------------------------------------------------------------------------
// Phía thành viên
// ---------------------------------------------------------------------------

// groupEntry là kết quả một lần vào nhóm: đã làm xong PAKE, chào và nhận welcome.
type groupEntry struct {
	ctl        *controlConn
	ln         net.Listener // cổng nhận chunk; nil nếu không mở được
	welcome    welcomeMsg
	probeKey   []byte // BÍ MẬT
	limiter    *rate.Limiter
	ownLimited bool // đang dùng giới hạn riêng của máy này
}

func (e *groupEntry) close() {
	e.ctl.close()
	if e.ln != nil {
		e.ln.Close()
	}
}

// reopenHint: cách mở lại nhóm, in ra khi không còn máy nào gửi tiếp được.
const reopenHint = "ai có đủ dữ liệu thì đặt CROC_SECRET bằng mã nhóm cũ rồi chạy `croc group send --mode swarm --reuse-code` với đúng file (hoặc thư mục) đó"

// seekOrigin tìm người mở lại nhóm, tới khi gặp (gửi vào found) hoặc ctx bị hủy.
// have là welcome của người gửi cũ: người mới phải có đúng dữ liệu đó. peers là số
// thành viên khác đang biết.
func (mem *member) seekOrigin(ctx context.Context, have welcomeMsg, peers int, wait time.Duration, found chan<- *groupEntry) {
	// Relay cho mỗi IP 30 lượt vào room mỗi phút, mà cả nhóm có thể chung một IP: nhóm
	// càng đông thì mỗi máy tìm càng thưa.
	most := max(seekMin, time.Duration(peers+1)*seekPerPeer)
	saidLimited := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait/2 + mathrand.N(wait)): // ngẫu nhiên, để các máy không tìm cùng lúc
		}
		wait = min(2*wait, most)
		joined, err := joinControl(ctx, mem.settings.relay, mem.settings.relayPass, mem.code)
		if errors.Is(err, errRelayRateLimited) {
			wait = rateLimitBackoff
			if !saidLimited {
				saidLimited = true
				mem.printf("[!] Relay đang giới hạn số lần vào room, nên có thể mất thêm khoảng 1 phút mới nối lại được với người mở lại nhóm.")
			}
		}
		if err != nil {
			continue
		}
		entry, err := mem.enter(ctx, joined.ctl, true)
		if err != nil {
			continue
		}
		if problem := differentData(have, entry.welcome); problem != "" {
			mem.printf("[!] Có người mở lại nhóm nhưng %s. Không nhận từ người đó.", problem)
			_ = entry.ctl.send(message.TypeGroupSwarmFailed, failedMsg{Reason: reasonOtherData, Detail: problem})
			entry.close()
			wait = refusedRetry
			continue
		}
		select {
		case found <- entry:
		case <-ctx.Done():
			entry.close()
		}
		return
	}
}

// differentData so welcome của người mở lại với người gửi cũ; "" nếu giống.
func differentData(old, fresh welcomeMsg) string {
	switch {
	case fresh.Mode != modeSwarm:
		return fmt.Sprintf("dùng chế độ %s thay vì swarm", fresh.Mode)
	case fresh.FileName != old.FileName:
		return fmt.Sprintf("gửi %q thay vì %q", fresh.FileName, old.FileName)
	case fresh.SHA256 != old.SHA256 || fresh.Size != old.Size || fresh.Folder != old.Folder:
		return "nội dung khác với dữ liệu ban đầu"
	}
	return ""
}
