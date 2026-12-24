package group

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/message"
	"github.com/schollz/croc/v11/src/swarm"
	"golang.org/x/time/rate"
)

// tempDirName là thư mục tạm (nằm trong thư mục nhận) của croc group:
//
//   - luot-N: file đang nhận ở lượt N. Chỉ khi đúng kích thước và SHA-256 mới
//     được chuyển ra thư mục nhận.
//
//   - demo-sai: bản sao bị sửa 1 byte (chỉ khi chạy --corrupt-forward).
//
//   - swarm-xxxx: phần tải dở ở chế độ swarm (swarm_member.go).
//
// Khi member kết thúc, mọi thứ bị xóa trừ phần tải dở của swarm (cleanTemp).
const tempDirName = ".croc-group"

// MemberConfig là các thiết lập của thành viên (`croc group join`).
type MemberConfig struct {
	RelayAddress  string
	RelayPassword string // BÍ MẬT: không in ra màn hình
	Code          string // mã nhóm 4 từ (lấy từ CROC_SECRET)
	OutDir        string // thư mục lưu file nhận được (mặc định ".")
	Name          string // tên hiển thị (mặc định: tên máy)
	Out           io.Writer
	// CorruptForward: CHỈ ĐỂ DEMO. Khi gửi tiếp cho người khác, gửi một bản sao
	// đã bị sửa 1 byte, để thấy bên nhận phát hiện sai SHA-256 và origin cấm
	// máy này làm nguồn (mục 10 của brief). File của chính máy này vẫn đúng.
	CorruptForward bool
	// Leave: mỗi lần nhận được một giá trị là người dùng nhấn Enter để xin về
	// (chỉ chế độ swarm, xem swarm_leave.go). nil = không dùng.
	Leave <-chan struct{}
	// LeaveWhenDone: tự xin về ngay khi nhận xong (chỉ chế độ swarm).
	LeaveWhenDone bool
	// ThrottleUpload: giới hạn upload riêng của máy này, ví dụ "256k" (chỉ chế độ
	// swarm). Dùng giá trị nhỏ hơn giữa nó và giới hạn origin đặt. "" = không có.
	ThrottleUpload string
}

// MemberResult là kết quả khi nhóm đã hoàn tất.
type MemberResult struct {
	MemberID int
	FilePath string        // file đã nhận ("" nếu chưa nhận được)
	Total    time.Duration // thời gian cả nhóm hoàn tất (do origin báo)
}

// member giữ trạng thái của thành viên trong lúc chạy.
type member struct {
	out      io.Writer
	name     string // tên trong nhóm
	code     groupCode
	settings crocSettings
	ctl      *controlConn
	welcome  welcomeMsg
	outDir   string
	corrupt  bool
	probe    *probeListener // cổng probe của máy này (nil nếu không mở được)
	probeKey []byte         // BÍ MẬT: khóa probe nhận từ origin
	swarm    *memberSwarm   // chế độ swarm (swarm_member.go); nil ở chế độ khác

	// Xin về ở chế độ swarm (swarm_leave.go).
	leaveSignal   chan struct{}
	leaveWhenDone bool
	saidStay      bool

	// --throttleUpload của chính máy này; ownLimited: nó đang được áp dụng.
	ownLimiter *rate.Limiter
	ownLimited bool

	// mu bảo vệ các trường bên dưới: vòng đọc tin, goroutine nhận và các
	// goroutine gửi tiếp cùng dùng chúng.
	mu        sync.Mutex
	receiving *runningAssignment         // lượt đang nhận (tối đa 1)
	sending   map[int]context.CancelFunc // các lượt đang gửi tiếp: ID → hàm hủy
	received  string                     // đường dẫn file đã nhận đủ và đúng
	tampered  string                     // bản sao bị sửa (demo), tạo một lần

	printMu sync.Mutex  // nhiều goroutine cùng in: khóa để các dòng không lẫn vào nhau
	status  *statusLine // thanh tiến độ (statusline.go); nil nếu không phải terminal
}

// runningAssignment là lượt đang nhận.
type runningAssignment struct {
	id     int
	cancel context.CancelFunc
}

// RunMember vào nhóm, nhận file, gửi tiếp khi được giao, tới khi origin báo
// cả nhóm đã xong.
func RunMember(ctx context.Context, cfg MemberConfig) (*MemberResult, error) {
	code, err := parseGroupCode(cfg.Code)
	if err != nil {
		return nil, err
	}
	out := cfg.Out
	if out == nil {
		out = os.Stdout
	}
	ownLimiter, err := newLimiter(cfg.ThrottleUpload) // sai thì báo ngay, trước khi vào nhóm
	if err != nil {
		return nil, err
	}
	name := cfg.Name
	if name == "" {
		name = hostName()
	}
	outDir := cfg.OutDir
	if outDir == "" {
		outDir = "."
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	mem := &member{
		out:      out,
		code:     code,
		settings: crocSettings{relay: cfg.RelayAddress, relayPass: cfg.RelayPassword},
		outDir:   outDir,
		corrupt:  cfg.CorruptForward,
		sending:  map[int]context.CancelFunc{},

		leaveSignal:   make(chan struct{}, 1),
		leaveWhenDone: cfg.LeaveWhenDone,
		ownLimiter:    ownLimiter,
		status:        newStatusLine(out),
	}
	defer mem.showStatus("")
	defer mem.cleanTemp()
	if mem.corrupt {
		mem.printf("[DEMO] Máy này sẽ CỐ Ý SỬA 1 BYTE khi gửi tiếp cho người khác (--corrupt-forward).")
	}

	// 1. Tìm origin trên relay và làm PAKE.
	mem.printf("Đang tìm nhóm qua relay %s ...", cfg.RelayAddress)
	joined, err := joinWithRetry(ctx, cfg.RelayAddress, cfg.RelayPassword, code, mem.printf)
	if err != nil {
		return nil, err
	}

	// 2. Mở cổng probe, chào origin (group-hello) và chờ group-welcome.
	mem.name = name
	mem.probe, err = startProbeListener()
	if err != nil {
		mem.printf("[!] Không mở được cổng probe (%v): máy khác sẽ không nối thẳng tới máy này được.", err)
	}
	defer mem.probe.close()
	entry, err := mem.enter(ctx, joined.ctl, false)
	if err != nil {
		return nil, err
	}
	if entry.welcome.Mode != modeSwarm {
		if entry.ln != nil {
			entry.ln.Close()
		}
	} else if entry.ln == nil {
		entry.close()
		return nil, errors.New("không mở được cổng nào để trao đổi chunk")
	} else {
		mem.swarm = newMemberSwarm(entry.welcome.FileName)
	}
	defer func() { mem.swarm.close() }()
	loopCtx, stopLoop := context.WithCancel(ctx)
	defer stopLoop()
	mem.adopt(loopCtx, entry)
	defer func() { mem.ctl.close() }()
	what, hash := "File", "SHA-256"
	if mem.welcome.Folder {
		what, hash = "Thư mục", "mã nội dung"
	}
	mem.printf("Đã vào nhóm: bạn là thành viên #%d. %s: %s (%.1f MiB), %s %s…",
		mem.welcome.MemberID, what, mem.welcome.FileName, float64(mem.welcome.Size)/(1<<20), hash, mem.welcome.SHA256[:16])
	if given := mem.welcome.Name; given != "" && given != name {
		mem.printf("[!] Tên %q đã có máy khác trong nhóm dùng; origin gọi máy này là %q.", name, given)
		mem.name = given
	}
	mem.printf("IP card mạng thật: %s; cổng probe %d.", strings.Join(lanIPs(), ", "), mem.probe.port())
	switch {
	case mem.ownLimited:
		mem.printf("Máy này tự giới hạn upload ở %s/s.", cfg.ThrottleUpload)
	case cfg.ThrottleUpload != "" && mem.welcome.Mode != modeSwarm:
		mem.printf("[!] --throttleUpload của máy nhận chỉ có tác dụng ở chế độ swarm; nhóm này dùng %s.", mem.welcome.Mode)
	}
	if !mem.ownLimited && mem.welcome.Throttle != "" && (mem.welcome.Mode == modeP2P || mem.welcome.Mode == modeSwarm) {
		mem.printf("Origin đặt giới hạn %s/s cho máy này khi gửi tiếp cho người khác.", mem.welcome.Throttle)
	}
	mem.printf("Đang chờ origin bắt đầu gửi...")

	// 3. Xử lý tin của origin tới khi xong.
	go mem.forwardLeave(loopCtx, cfg.Leave)
	result, err := mem.loop(loopCtx)
	mem.cancelAll()
	if err != nil && ctx.Err() != nil {
		if result := mem.swarmResult(); mem.swarm != nil && result.FilePath != "" {
			mem.printf("Đã thoát. File đã nhận đủ từ trước.")
			return result, nil
		}
		return nil, ctx.Err()
	}
	return result, err
}

// joinWithRetry thử vào nhóm; chưa thấy origin (có thể origin chưa chạy) hoặc
// relay đang giới hạn số lần vào room thì chờ rồi thử lại, tới khi được hoặc
// người dùng nhấn Ctrl+C.
func joinWithRetry(ctx context.Context, relay, relayPass string, code groupCode, printf func(string, ...any)) (*joinedControl, error) {
	announced := false
	interrupted := 0 // số lần liên tiếp bị lỗi mạng khi nối tới relay
	for {
		joined, err := joinControl(ctx, relay, relayPass, code)
		if err == nil {
			return joined, nil
		}
		if errors.Is(err, errRelayTemporary) {
			interrupted++
		} else {
			interrupted = 0
		}
		wait := joinRetryEvery
		switch {
		case interrupted > maxRelayInterruptions:
			return nil, err
		case interrupted > 0:
			wait = relayInterruptionWait()
			printf("[!] Kết nối tới relay bị gián đoạn, thử lại sau %.1f s (lần %d/%d).", wait.Seconds(), interrupted, maxRelayInterruptions)
		case errors.Is(err, errRelayRateLimited):
			printf("[!] %v", err)
			wait = rateLimitBackoff
		case !errors.Is(err, errNoOrigin):
			return nil, err
		case !announced:
			printf("Chưa thấy origin (có thể origin chưa chạy hoặc sai 2 từ đầu của mã). Vẫn đang thử lại...")
			announced = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// joinRetryEvery: chưa thấy origin thì chờ chừng này rồi dò lại. Mỗi lần dò là
// ít nhất một lần vào room trên relay, mà relay giới hạn 30 lần/phút cho mỗi
// IP (F7), nên không dò quá dày.
const joinRetryEvery = 5 * time.Second

// maxRelayInterruptions: lỗi mạng liên tiếp quá chừng này lần thì báo lỗi và
// dừng, vì có lẽ relay chưa chạy hoặc sai địa chỉ.
const maxRelayInterruptions = 5

// relayInterruptionWait: chờ ngẫu nhiên 1–3 s, để các máy bị ngắt cùng lúc không
// quay lại cùng lúc. Là biến để test chạy nhanh.
var relayInterruptionWait = func() time.Duration {
	return time.Second + rand.N(2*time.Second)
}

// memberWelcomeHook: CHỈ DÙNG TRONG TEST, để giả lập máy xử lý group-welcome chậm.
// nil khi chạy thật.
var memberWelcomeHook func()

// enter chào người gửi qua ctl và chờ group-welcome. Hỏng thì đóng ctl. again: máy
// này đang quay lại sau khi mất người gửi. Chưa đổi gì trong mem: xem adopt.
func (mem *member) enter(ctx context.Context, ctl *controlConn, again bool) (*groupEntry, error) {
	entry := &groupEntry{ctl: ctl}
	stopClose := context.AfterFunc(ctx, ctl.close)
	defer stopClose()
	swarmPort := 0
	if ln, err := swarm.Listen(); err != nil {
		mem.printf("[!] Không mở được cổng để trao đổi chunk: %v", err)
	} else {
		entry.ln, swarmPort = ln, ln.Addr().(*net.TCPAddr).Port
	}
	err := ctl.send(message.TypeGroupHello, helloMsg{
		Name: mem.name, ObservedIP: ctl.observedIP, RouteIP: ctl.localIP, LANIPs: lanIPs(),
		ProbePort: mem.probe.port(), SwarmPort: swarmPort, Again: again,
	})
	if err == nil {
		err = mem.readWelcome(entry)
	}
	if err != nil {
		entry.close()
		return nil, err
	}
	return entry, nil
}

// adopt bắt đầu theo người gửi vừa gặp. Gọi trong goroutine của RunMember.
func (mem *member) adopt(ctx context.Context, entry *groupEntry) {
	mem.ctl, mem.welcome, mem.probeKey = entry.ctl, entry.welcome, entry.probeKey
	mem.settings.limiter, mem.ownLimited = entry.limiter, entry.ownLimited
	context.AfterFunc(ctx, entry.ctl.close) // Ctrl+C → đóng kênh để vòng đọc thoát
	if mem.swarm != nil {
		mem.swarm.attach(&swarmSession{id: entry.welcome.MemberID, ctl: entry.ctl, ln: entry.ln, settings: mem.settings})
	}
	// Từ giờ cổng probe của máy này trả lời với memberID của nó.
	mem.probe.setIdentity(entry.welcome.MemberID, entry.probeKey)
	go mem.heartbeat(ctx, entry.ctl)
}

func (mem *member) readWelcome(entry *groupEntry) error {
	m, err := entry.ctl.receive(30 * time.Second)
	if memberWelcomeHook != nil {
		memberWelcomeHook()
	}
	if err != nil {
		return fmt.Errorf("không nhận được group-welcome: %w", err)
	}
	if m.Type != message.TypeGroupWelcome {
		return fmt.Errorf("tin đầu tiên của origin là %s, mong đợi group-welcome", m.Type)
	}
	if err := decode(m, &entry.welcome); err != nil {
		return err
	}
	// Tên file do origin gửi phải là tên file trơn: không được chứa thư mục
	// hay "..", nếu không một origin xấu có thể ghi file ra ngoài thư mục nhận.
	name := entry.welcome.FileName
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, `/\:`) {
		return fmt.Errorf("tên file %q từ origin không hợp lệ", name)
	}
	if len(entry.welcome.SHA256) != 64 {
		return fmt.Errorf("SHA-256 từ origin không hợp lệ")
	}
	// Giới hạn tốc độ gửi tiếp do origin quyết định: mặc định giống origin
	// (--throttle-scope all), hoặc không giới hạn (--throttle-scope origin).
	limiter, err := newLimiter(entry.welcome.Throttle)
	if err != nil {
		return err
	}
	// Giới hạn riêng của máy này. Các chế độ khác không dùng, vì ở đó origin tính
	// hạn chờ mỗi lượt theo giới hạn chung và sẽ hủy lượt của máy chậm hơn.
	if own := limiterRate(mem.ownLimiter); own > 0 && entry.welcome.Mode == modeSwarm {
		if given := limiterRate(limiter); given == 0 || own < given {
			limiter, entry.ownLimited = mem.ownLimiter, true
		}
	}
	entry.limiter = limiter
	key, err := hex.DecodeString(entry.welcome.ProbeKey)
	if err != nil || len(key) != 32 {
		return fmt.Errorf("khóa probe từ origin không hợp lệ")
	}
	entry.probeKey = key
	return nil
}

// answerProbe: origin nhờ máy này thử nối thẳng tới vài máy khác (probe.go).
func (mem *member) answerProbe(ctx context.Context, ctl *controlConn, key []byte, p probeMsg) {
	results := runProbes(ctx, mem.name, p.Targets, key)
	if err := ctl.send(message.TypeGroupProbeResult, probeResultMsg{ProbeID: p.ProbeID, Results: results}); err != nil {
		mem.printf("[!] Không báo được kết quả probe cho origin: %v", err)
	}
}

// forwardLeave chuyển phím Enter của người dùng vào leaveSignal.
func (mem *member) forwardLeave(ctx context.Context, enter <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-enter:
			if !ok {
				return
			}
			mem.wantLeave()
		}
	}
}

// loop theo người gửi tới khi xong. Ở chế độ swarm, mất người gửi thì tiếp tục với
// các member khác (runSolo), và gặp người mở lại nhóm thì theo người đó.
func (mem *member) loop(ctx context.Context) (*MemberResult, error) {
	for {
		result, lost, err := mem.follow(ctx)
		if lost == nil {
			return result, err
		}
		entry, result, err := mem.runSolo(ctx, lost)
		if entry == nil {
			return result, err
		}
		mem.adopt(ctx, entry)
		mem.printf("[↻] Đã nối lại với người gửi (giờ là thành viên #%d). Đang chờ bắt đầu lại; phần đã tải được giữ nguyên.", entry.welcome.MemberID)
		if mem.swarm.isLeaving() {
			mem.wantLeave() // người dùng đã xin về từ trước
		}
	}
}

// originSilenceLimit: người gửi báo "còn sống" mỗi 5 s (Origin.beat). Không nghe gì
// lâu chừng này thì coi như đã mất, ví dụ máy đó tắt nguồn hoặc rút mạng.
var originSilenceLimit = 20 * time.Second

// follow đọc tin của origin tới khi nhận group-finished hoặc được về. lost khác nil
// nếu mất kết nối ở chế độ swarm.
func (mem *member) follow(ctx context.Context) (result *MemberResult, lost, err error) {
	type received struct {
		m   message.Message
		err error
	}
	messages := make(chan received)
	ctl := mem.ctl
	go func() {
		limit := time.Duration(0) // bản cũ không báo "còn sống": chờ bao lâu cũng được
		for {
			m, err := ctl.receive(limit)
			if err == nil && m.Type == message.TypeGroupHeartbeat {
				limit = originSilenceLimit
				continue
			}
			select {
			case messages <- received{m, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		var m message.Message
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-mem.leaveSignal:
			if mem.userLeaves() {
				mem.printf("Máy này đã nhận đủ và thoát. Người gửi vẫn đang phục vụ các máy khác.")
				return mem.swarmResult(), nil, nil
			}
			if mem.swarm != nil && mem.swarm.isFinished() {
				mem.printf("Người gửi đang bàn giao để thoát; máy này sẽ xin về ngay sau đó.")
			}
			continue
		case got := <-messages:
			if got.err != nil && mem.swarm != nil && ctx.Err() == nil {
				return nil, got.err, nil
			}
			if got.err != nil {
				return nil, nil, fmt.Errorf("mất kết nối với origin: %w", got.err)
			}
			m = got.m
		}
		switch m.Type {
		case message.TypeGroupAssign:
			var a assignMsg
			if err := decode(m, &a); err != nil {
				mem.printf("[?] group-assign hỏng: %v", err)
				continue
			}
			switch a.Role {
			case roleRecv:
				mem.startReceive(ctx, a)
			case roleSend:
				mem.startSend(ctx, a)
			default:
				mem.reportFailed(a.AssignmentID, reasonCrocError, "vai không hợp lệ: "+a.Role)
			}
		case message.TypeGroupProbe:
			var p probeMsg
			if err := decode(m, &p); err != nil {
				mem.printf("[?] group-probe hỏng: %v", err)
				continue
			}
			go mem.answerProbe(ctx, mem.ctl, mem.probeKey, p)
		case message.TypeGroupCancel:
			var c cancelMsg
			if err := decode(m, &c); err == nil {
				mem.cancelAssignment(c.AssignmentID)
			}
		case message.TypeGroupSwarmManifest, message.TypeGroupSwarmPeers, message.TypeGroupSwarmHandover:
			switch {
			case mem.swarm == nil:
				mem.printf("[?] origin gửi %s ngoài chế độ swarm, bỏ qua", m.Type)
			case m.Type == message.TypeGroupSwarmManifest:
				mem.onSwarmManifest(ctx, m)
			case m.Type == message.TypeGroupSwarmHandover:
				mem.onSwarmHandover(m)
			default:
				mem.onSwarmPeers(ctx, m)
			}
		case message.TypeGroupFinished:
			var f finishedMsg
			_ = decode(m, &f)
			total := time.Duration(f.TotalMs) * time.Millisecond
			mem.printf("=== Cả nhóm đã nhận xong sau %.1f s ===", total.Seconds())
			mem.mu.Lock()
			received := mem.received
			mem.mu.Unlock()
			return &MemberResult{MemberID: mem.welcome.MemberID, FilePath: received, Total: total}, nil, nil
		default:
			mem.printf("[?] origin gửi tin %s, bỏ qua", m.Type)
		}
	}
}

// ---------------------------------------------------------------------------
// Nhận
// ---------------------------------------------------------------------------

func (mem *member) startReceive(ctx context.Context, a assignMsg) {
	mem.mu.Lock()
	busy := mem.receiving != nil
	var assignCtx context.Context
	var cancel context.CancelFunc
	if !busy {
		assignCtx, cancel = context.WithTimeout(ctx, time.Duration(a.DeadlineMs)*time.Millisecond)
		mem.receiving = &runningAssignment{id: a.AssignmentID, cancel: cancel}
	}
	mem.mu.Unlock()
	if busy {
		mem.reportFailed(a.AssignmentID, reasonCrocError, "đang nhận một lượt khác")
		return
	}
	go mem.receiveAssignment(assignCtx, cancel, a)
}

// receiveAssignment nhận file của một lượt vào thư mục tạm, kiểm tra kích thước
// và SHA-256, rồi mới chuyển vào thư mục nhận và báo group-done.
func (mem *member) receiveAssignment(ctx context.Context, cancel context.CancelFunc, a assignMsg) {
	defer cancel()
	defer mem.clearReceiving(a.AssignmentID)

	senderAddr := ""
	via := "qua relay chung"
	if a.Route == routeLAN {
		senderAddr = a.SenderAddr
		via = "đi thẳng LAN tới " + a.SenderAddr
	}
	mem.printf("[↓] Lượt #%d: nhận từ %s (lần %d, %s)...", a.AssignmentID, a.PeerName, a.Attempt, via)

	tempDir := filepath.Join(mem.outDir, tempDirName, fmt.Sprintf("luot-%d", a.AssignmentID))
	_ = os.RemoveAll(tempDir)
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		mem.reportFailed(a.AssignmentID, reasonIOError, err.Error())
		return
	}
	defer os.RemoveAll(tempDir)

	started := time.Now()
	stopWatching := watchFirstData(tempDir, started)
	err := runReceive(ctx, mem.settings, a.Code, tempDir, senderAddr)
	wait := stopWatching()
	if err != nil {
		reason := reasonCrocError
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = reasonDeadline
		}
		mem.reportFailed(a.AssignmentID, reason, err.Error())
		return
	}
	duration := time.Since(started)

	// Kiểm tra với SHA-256 GỐC mà origin gửi trong group-welcome (qua kênh mã
	// hóa), KHÔNG phải giá trị do bên gửi tiếp tự khai. Nhờ vậy một máy chuyển
	// tiếp gian lận không thể làm giả giá trị để so sánh.
	got := filepath.Join(tempDir, mem.welcome.FileName)
	if reason, err := verifyFile(got, mem.welcome.Size, mem.welcome.SHA256); reason != "" {
		mem.reportFailed(a.AssignmentID, reason, fmt.Sprintf("file nhận từ %s sai: %v", a.PeerName, err))
		return
	}
	dest := filepath.Join(mem.outDir, mem.welcome.FileName)
	_ = os.Remove(dest) // ghi đè file cùng tên của lần chạy trước (nếu có)
	if err := os.Rename(got, dest); err != nil {
		mem.reportFailed(a.AssignmentID, reasonIOError, err.Error())
		return
	}
	mem.mu.Lock()
	mem.received = dest
	mem.mu.Unlock()

	err = mem.ctl.send(message.TypeGroupDone, doneMsg{
		AssignmentID: a.AssignmentID, SHA256: mem.welcome.SHA256, Bytes: mem.welcome.Size,
		DurationMs: duration.Milliseconds(), Route: a.Route, WaitMs: wait.Milliseconds(),
	})
	if err != nil {
		mem.printf("[!] Không báo được cho origin: %v", err)
	}
	mem.printf("[✓] Đã nhận đủ từ %s, SHA-256 khớp (%s). Lưu tại %s",
		a.PeerName, describeTiming(mem.welcome.Size, duration, wait), dest)
	mem.printf("    Từ giờ máy này có thể gửi tiếp cho người khác.")
}

// watchFirstData kiểm tra thư mục tạm mỗi 100 ms. Lần đầu thấy có byte dữ liệu
// thì ghi lại đã chờ bao lâu (tính từ started). Hàm trả về stop: gọi stop()
// để dừng theo dõi và lấy thời gian chờ đó (bằng toàn bộ thời gian nếu không
// có byte nào). Dùng để phân biệt "truyền chậm đều" với "đứng chờ rồi mới
// truyền" (báo cáo thử thật, mục 3.1).
func watchFirstData(dir string, started time.Time) (stop func() time.Duration) {
	done := make(chan struct{})
	result := make(chan time.Duration, 1)
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				result <- time.Since(started)
				return
			case <-ticker.C:
				if bytesIn(dir) > 0 {
					result <- time.Since(started)
					return
				}
			}
		}
	}()
	var once sync.Once
	var wait time.Duration
	return func() time.Duration {
		once.Do(func() {
			close(done)
			wait = <-result
		})
		return wait
	}
}

// bytesIn: tổng kích thước các file nằm ngay trong thư mục dir.
func bytesIn(dir string) int64 {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var total int64
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return total
}

// slowStartThreshold: chỉ in phần "chờ … s mới có byte đầu tiên" khi chờ từ
// chừng này trở lên. Lập kết nối croc bình thường (relay, PAKE, mở 4 kênh dữ
// liệu) mất khoảng 0,5–1,5 s; dưới 3 s thì không có gì bất thường để báo.
const slowStartThreshold = 3 * time.Second

// describeTiming: "24.6 s, 2.0 MiB/s" kèm phần chờ nếu đáng kể, ví dụ
// "75.2 s, 0.7 MiB/s; chờ 50.1 s mới có byte đầu tiên, khi đang truyền 2.0 MiB/s".
func describeTiming(size int64, duration, wait time.Duration) string {
	mib := float64(size) / (1 << 20)
	text := fmt.Sprintf("%.1f s, %.1f MiB/s", duration.Seconds(), mib/max(duration.Seconds(), 0.001))
	if wait >= slowStartThreshold {
		active := max((duration - wait).Seconds(), 0.001)
		text += fmt.Sprintf("; chờ %.1f s mới có byte đầu tiên, khi đang truyền %.1f MiB/s", wait.Seconds(), mib/active)
	}
	return text
}

// ---------------------------------------------------------------------------
// Gửi tiếp
// ---------------------------------------------------------------------------

func (mem *member) startSend(ctx context.Context, a assignMsg) {
	mem.mu.Lock()
	path := mem.received
	mem.mu.Unlock()
	if path == "" {
		mem.reportFailed(a.AssignmentID, reasonIOError, "máy này chưa có file đầy đủ để gửi tiếp")
		return
	}
	if mem.corrupt {
		tampered, err := mem.tamperedCopy(path)
		if err != nil {
			mem.reportFailed(a.AssignmentID, reasonIOError, err.Error())
			return
		}
		path = tampered
	}
	sendCtx, cancel := context.WithTimeout(ctx, time.Duration(a.DeadlineMs)*time.Millisecond)
	mem.mu.Lock()
	mem.sending[a.AssignmentID] = cancel
	mem.mu.Unlock()
	go mem.sendAssignment(sendCtx, cancel, a, path)
}

// memberSendHook: CHỈ DÙNG TRONG TEST (ví dụ giả lập máy rớt mạng đúng lúc
// đang gửi tiếp). nil khi chạy thật.
var memberSendHook func(name string)

// sendAssignment chạy croc Send để gửi tiếp file cho người khác. Khi croc đã
// vào relay thì báo origin (group-ready) kèm cổng local relay, để origin báo
// bên nhận nối thẳng tới máy này (D8).
func (mem *member) sendAssignment(ctx context.Context, cancel context.CancelFunc, a assignMsg, path string) {
	defer cancel()
	defer mem.clearSending(a.AssignmentID)
	mem.printf("[↑] Lượt #%d: gửi tiếp cho #%d %s (lần %d)...", a.AssignmentID, a.PeerID, a.PeerName, a.Attempt)
	if memberSendHook != nil {
		memberSendHook(mem.name)
	}
	started := time.Now()
	err := runSend(ctx, mem.settings, a.Code, path, func(port string) {
		if err := mem.ctl.send(message.TypeGroupReady, readyMsg{AssignmentID: a.AssignmentID, LocalRelayPort: port}); err != nil {
			mem.printf("[!] Không báo được cho origin: %v", err)
		}
	})
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		mem.printf("[↑] Lượt #%d: origin đã hủy.", a.AssignmentID)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		mem.reportFailed(a.AssignmentID, reasonDeadline, "phía gửi tiếp quá hạn")
	case err != nil:
		mem.reportFailed(a.AssignmentID, reasonCrocError, err.Error())
	default:
		mem.printf("[↑] Lượt #%d: đã gửi xong cho %s (%.1f s).", a.AssignmentID, a.PeerName, time.Since(started).Seconds())
	}
}

// tamperedCopy (CHỈ DEMO) tạo một bản sao của file với 1 byte ở giữa bị đảo
// bit, trong thư mục tạm, cùng tên file. Bản gốc của máy này không bị đụng tới.
func (mem *member) tamperedCopy(path string) (string, error) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	if mem.tampered != "" {
		return mem.tampered, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("file rỗng, không sửa được byte nào")
	}
	position := len(data) / 2
	data[position] ^= 0xff
	dir := filepath.Join(mem.outDir, tempDirName, "demo-sai")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tampered := filepath.Join(dir, filepath.Base(path))
	if err := os.WriteFile(tampered, data, 0o644); err != nil {
		return "", err
	}
	mem.tampered = tampered
	mem.printf("[DEMO] Đã tạo bản sao sửa byte thứ %d để gửi tiếp.", position)
	return tampered, nil
}

// ---------------------------------------------------------------------------
// Báo cáo, heartbeat, hủy
// ---------------------------------------------------------------------------

func (mem *member) reportFailed(assignmentID int, reason, detail string) {
	mem.printf("[✗] Lượt #%d hỏng (%s): %s", assignmentID, reason, detail)
	if err := mem.ctl.send(message.TypeGroupFailed, failedMsg{AssignmentID: assignmentID, Reason: reason, Detail: detail}); err != nil {
		mem.printf("[!] Không báo được cho origin: %v", err)
	}
}

// heartbeat báo origin "còn sống" mỗi 5 s, kèm các lượt đang chạy.
func (mem *member) heartbeat(ctx context.Context, ctl *controlConn) {
	ticker := time.NewTicker(heartbeatEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := ctl.send(message.TypeGroupHeartbeat, heartbeatMsg{Active: mem.activeIDs()}); err != nil {
				return
			}
		}
	}
}

func (mem *member) activeIDs() []int {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	var ids []int
	if mem.receiving != nil {
		ids = append(ids, mem.receiving.id)
	}
	for id := range mem.sending {
		ids = append(ids, id)
	}
	return ids
}

// cancelAssignment hủy lượt id (dù máy này đang nhận hay đang gửi tiếp lượt đó).
func (mem *member) cancelAssignment(id int) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	if mem.receiving != nil && mem.receiving.id == id {
		mem.receiving.cancel()
	}
	if cancel, ok := mem.sending[id]; ok {
		cancel()
	}
}

func (mem *member) cancelAll() {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	if mem.receiving != nil {
		mem.receiving.cancel()
	}
	for _, cancel := range mem.sending {
		cancel()
	}
}

func (mem *member) clearReceiving(id int) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	if mem.receiving != nil && mem.receiving.id == id {
		mem.receiving = nil
	}
}

func (mem *member) clearSending(id int) {
	mem.mu.Lock()
	defer mem.mu.Unlock()
	delete(mem.sending, id)
}

func (mem *member) printf(format string, args ...any) {
	mem.printMu.Lock()
	defer mem.printMu.Unlock()
	mem.status.clear()
	fmt.Fprintf(mem.out, "%s  %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
}

// showStatus vẽ lại thanh tiến độ; "" = xóa.
func (mem *member) showStatus(text string) {
	mem.printMu.Lock()
	defer mem.printMu.Unlock()
	if mem.status == nil {
		return
	}
	if text == "" {
		mem.status.clear()
	} else {
		mem.status.draw(text)
	}
}
