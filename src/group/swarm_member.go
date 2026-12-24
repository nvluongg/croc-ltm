package group

// swarm_member.go: phía member của chế độ swarm.
//
// Trình tự: mở cổng swarm trước khi chào origin → nhận manifest → mở lại phần
// tải dở hoặc tạo mới → nhận danh sách máy (cũng là lệnh bắt đầu) → trao đổi
// chunk → kiểm tra và lưu file → tiếp tục phục vụ cho tới khi cả nhóm xong.
//
// Người gửi có thể hỏng rồi có người khác mở lại nhóm (reopen.go). Mỗi lần nối với
// một người gửi là một swarmSession, có ID, khóa và Node riêng; dữ liệu đã tải
// (Store) thì dùng chung cho mọi phiên. Phiên cũ vẫn chạy tới khi phiên mới bắt đầu.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/diskusage"
	"github.com/schollz/croc/v11/src/message"
	"github.com/schollz/croc/v11/src/receivefs"
	"github.com/schollz/croc/v11/src/swarm"
)

// swarmTempPrefix: tên thư mục tạm của swarm là <tiền tố><đầu mã manifest>. Phần
// tải dở được giữ lại để lần sau tải tiếp.
const swarmTempPrefix = "swarm-"

// swarmKeepPartial: phần tải dở lâu hơn chừng này thì xóa.
const swarmKeepPartial = 7 * 24 * time.Hour

type memberSwarm struct {
	fileName string     // tên file hoặc thư mục trong thư mục nhận
	failed   chan error // lỗi không đi tiếp được, để runSolo dừng
	leave    leaveState
	work     sync.WaitGroup

	prepareMu sync.Mutex // mỗi lúc chỉ một phiên chuẩn bị nơi lưu
	applyMu   sync.Mutex // mỗi lúc chỉ một nơi đổi danh sách máy hoặc đổi phiên

	mu       sync.Mutex
	manifest *swarm.Manifest
	root     *receivefs.Root
	store    *swarm.Store
	latest   *swarmSession // phiên với người gửi gần nhất
	active   *swarmSession // phiên đang trao đổi chunk; nil = chưa bắt đầu
	closed   bool
	// handedOver: origin đã báo sắp thoát (swarm_leave.go).
	handedOver bool
	refused    bool // vừa gặp người mở lại nhóm bằng dữ liệu khác
}

// swarmSession là những gì gắn với MỘT người gửi.
type swarmSession struct {
	id       int // ID của máy này trong phiên
	ctl      *controlConn
	ln       net.Listener
	settings crocSettings
	parts    swarmParts // chỉ vòng đọc tin dùng

	// memberSwarm.mu bảo vệ các trường này.
	verified bool        // manifest của người gửi này đúng là dữ liệu đang tải
	peers    []swarmPeer // danh sách mới nhất từ origin (nil = chưa bắt đầu)
	lost     bool        // đã mất người gửi này
	node     *swarm.Node
	started  time.Time

	ran      chan struct{} // đóng khi runSwarm của phiên này kết thúc
	reportMu sync.Mutex    // giữ trong lúc gửi tin tiến độ, để các tin tới đúng thứ tự
	reported int           // đã kể cho origin bao nhiêu chunk (Node.Arrivals)
}

func newMemberSwarm(fileName string) *memberSwarm {
	return &memberSwarm{fileName: fileName, failed: make(chan error, 1)}
}

// attach bắt đầu một phiên mới. Chunk vẫn đi theo phiên cũ tới khi người gửi mới gửi
// danh sách máy (applySwarmPeers).
func (s *memberSwarm) attach(ses *swarmSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.latest; old != nil && old.peers == nil {
		old.ln.Close() // chưa từng bắt đầu nên không có Node nào đóng cổng này
	}
	s.latest, s.handedOver, s.refused = ses, false, false
}

// close dừng mọi thứ. Gọi nhiều lần được.
func (s *memberSwarm) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	latest, active, store, root := s.latest, s.active, s.store, s.root
	s.store, s.root = nil, nil
	s.mu.Unlock()
	if latest != nil {
		latest.ln.Close()
	}
	if active != nil {
		active.node.Close()
	}
	s.work.Wait()
	if store != nil {
		store.Close()
	}
	if root != nil {
		root.Close()
	}
}

// stats: tiến độ hiện tại. node = nil khi chưa bắt đầu trao đổi chunk.
func (s *memberSwarm) stats() (node *swarm.Node, stats swarm.Stats) {
	s.mu.Lock()
	if s.active != nil {
		node = s.active.node
	}
	s.mu.Unlock()
	if node != nil {
		stats = node.Stats()
	}
	return node, stats
}

// onSwarmManifest nhận một phần manifest; đủ mọi phần thì chuẩn bị nơi lưu.
func (mem *member) onSwarmManifest(ctx context.Context, m message.Message) {
	ses := mem.swarm.latest
	var part swarmManifestMsg
	err := decode(m, &part)
	var data []byte
	if err == nil {
		data, err = ses.parts.add(part)
	}
	if err != nil {
		mem.swarmFailed(ses, reasonCrocError, "nhận manifest: "+err.Error())
		return
	}
	if data == nil {
		return
	}
	var manifest swarm.Manifest
	if err := json.Unmarshal(data, &manifest); err == nil {
		err = manifest.Validate()
	}
	if err != nil {
		mem.swarmFailed(ses, reasonCrocError, err.Error())
		return
	}
	// Mở lại phần tải dở phải băm lại dữ liệu cũ, có thể lâu: chạy riêng.
	mem.swarm.work.Go(func() {
		if err := mem.prepareSwarm(ctx, ses, &manifest); err != nil && ctx.Err() == nil {
			mem.swarmFailed(ses, reasonIOError, err.Error())
		}
	})
}

// prepareSwarm chuẩn bị nơi lưu cho dữ liệu của phiên ses. Đã có nơi lưu từ phiên
// trước thì chỉ kiểm tra người gửi mới có đúng dữ liệu đó không.
func (mem *member) prepareSwarm(ctx context.Context, ses *swarmSession, manifest *swarm.Manifest) error {
	s := mem.swarm
	s.prepareMu.Lock()
	defer s.prepareMu.Unlock()
	s.mu.Lock()
	have := s.manifest
	s.mu.Unlock()
	if have != nil && have.ID() != manifest.ID() {
		mem.printf("[!] Người gửi mới có dữ liệu khác (mã kiểm tra %s, máy này đang tải %s). Không nhận từ người đó.", dataCode(manifest), dataCode(have))
		_ = ses.ctl.send(message.TypeGroupSwarmFailed, failedMsg{Reason: reasonOtherData, Detail: "manifest khác với dữ liệu ban đầu"})
		s.mu.Lock()
		s.refused = true
		s.mu.Unlock()
		ses.ctl.close() // vòng đọc tin sẽ thấy và quay lại runSolo
		return nil
	}
	if have == nil {
		if err := mem.openSwarmStore(ctx, manifest); err != nil {
			return err
		}
		mem.printf("Mã kiểm tra dữ liệu: %s (máy nào cũng phải thấy đúng mã này).", dataCode(manifest))
		mem.warnSwarmOverwrite(manifest)
	}
	s.mu.Lock()
	ses.verified = true
	s.mu.Unlock()
	return mem.applySwarmPeers(ctx)
}

func (mem *member) openSwarmStore(ctx context.Context, manifest *swarm.Manifest) error {
	s := mem.swarm
	root, err := receivefs.OpenRoot(mem.outDir)
	if err != nil {
		return err
	}
	dir := tempDirName + "/" + swarmTempPrefix + manifest.ID()[:swarmManifestIDShown]
	store, err := swarm.ResumeStore(ctx, root, dir, manifest)
	if errors.Is(err, swarm.ErrNoResume) {
		if free := diskusage.NewDiskUsage(mem.outDir).Available(); free > 0 && free < uint64(manifest.Size) {
			root.Close()
			return fmt.Errorf("ổ đĩa chỉ còn %s, cần %s", mibText(int64(free)), mibText(manifest.Size))
		}
		store, err = swarm.CreateStore(root, dir, manifest)
	} else if err == nil && store.Have().Count() > 0 {
		mem.printf("[↻] Tìm thấy phần tải dở: đã có %d/%d chunk, chỉ tải phần còn thiếu.", store.Have().Count(), manifest.ChunkCount())
	}
	if err != nil {
		root.Close()
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		store.Close()
		root.Close()
		return net.ErrClosed
	}
	s.manifest, s.root, s.store = manifest, root, store
	return nil
}

// warnSwarmOverwrite báo trước nếu sẽ ghi đè file có sẵn (giống các chế độ khác
// của croc group: lần chạy sau ghi đè file của lần chạy trước).
func (mem *member) warnSwarmOverwrite(manifest *swarm.Manifest) {
	count, example := 0, ""
	for _, f := range manifest.Files {
		if _, err := os.Lstat(filepath.Join(mem.outDir, filepath.FromSlash(f.Path))); err == nil {
			count++
			example = f.Path
		}
	}
	if count > 0 {
		mem.printf("[!] Thư mục nhận đã có %d file trùng tên (ví dụ %s); chúng sẽ bị ghi đè khi nhận xong.", count, example)
	}
}

// onSwarmPeers: danh sách máy mới từ origin. Tin đầu tiên là lệnh bắt đầu.
func (mem *member) onSwarmPeers(ctx context.Context, m message.Message) {
	var list swarmPeersMsg
	if err := decode(m, &list); err != nil {
		mem.printf("[?] danh sách máy hỏng: %v", err)
		return
	}
	s := mem.swarm
	s.mu.Lock()
	ses := s.latest
	ses.peers = append([]swarmPeer{}, list.Peers...) // không để nil: nil nghĩa là chưa bắt đầu
	s.mu.Unlock()
	// Chạy riêng: đổi phiên phải chờ phiên cũ dừng, mà phiên cũ có thể đang lưu file.
	s.work.Go(func() {
		if err := mem.applySwarmPeers(ctx); err != nil && ctx.Err() == nil {
			mem.swarmFailed(ses, reasonIOError, err.Error())
		}
	})
}

// applySwarmPeers đưa danh sách máy mới nhất vào Node đang chạy. Phiên mới nhất đã
// sẵn sàng (đúng dữ liệu, đã được lệnh bắt đầu) mà chưa chạy thì chuyển sang nó.
func (mem *member) applySwarmPeers(ctx context.Context) error {
	s := mem.swarm
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	s.mu.Lock()
	old, ses := s.active, s.active
	if l := s.latest; l.verified && l.peers != nil {
		ses = l
	}
	closed := s.closed
	s.mu.Unlock()
	if closed || ses == nil {
		return nil
	}
	first := ses != old
	if first {
		if old != nil {
			old.node.Close()
			<-old.ran // có thể đang lưu file
		}
		if err := mem.startSwarmNode(ses); err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
	}
	s.mu.Lock()
	peers := slices.Clone(ses.peers)
	if ses.lost {
		peers = slices.DeleteFunc(peers, func(p swarmPeer) bool { return p.ID == originID })
	}
	s.mu.Unlock()
	if err := ses.node.SetPeers(swarmPeersToNode(peers, ses.settings)); err != nil {
		if !errors.Is(err, net.ErrClosed) {
			mem.printf("[!] Không cập nhật được danh sách máy: %v", err)
		}
	}
	if first {
		mem.printf("[↓] Bắt đầu trao đổi chunk với %d máy...", len(peers))
		s.work.Go(func() { mem.runSwarm(ctx, ses) })
		s.work.Go(func() { mem.reportSwarmProgress(ctx, ses) })
	}
	return nil
}

// startSwarmNode tạo Node cho phiên ses và cho nó làm phiên đang chạy.
func (mem *member) startSwarmNode(ses *swarmSession) error {
	s := mem.swarm
	s.mu.Lock()
	store, closed := s.store, s.closed
	s.mu.Unlock()
	if closed {
		return net.ErrClosed
	}
	cfg := swarm.Config{
		ID: ses.id, Store: store, Listener: ses.ln, Limiter: ses.settings.limiter,
		OnBadPeer: func(peer, chunk int) {
			mem.printf("[⛔] Máy #%d gửi chunk %d sai SHA-256: bỏ chunk đó, ngắt máy này và lấy từ máy khác.", peer, chunk)
			_ = ses.ctl.send(message.TypeGroupSwarmBad, swarmBadMsg{Peer: peer, Chunk: chunk}) // origin đã thoát thì thôi
		},
		OnAskStay: func(peer int) bool { return s.leave.answer(ses.id, peer) },
		OnWarning: func(err error) { mem.printf("[!] %v", err) },
	}
	if mem.corrupt {
		cfg.Tamper = func(chunk int, data []byte) { data[len(data)/2] ^= 0xff }
	}
	node, err := swarm.NewNode(cfg)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		node.Close()
		return net.ErrClosed
	}
	ses.node, ses.started, ses.ran = node, time.Now(), make(chan struct{})
	s.active = ses
	s.mu.Unlock()
	return nil
}

// runSwarm chờ đủ chunk, kiểm tra SHA-256 từng file, lưu ra thư mục nhận. Đã lưu xong
// từ phiên trước thì chỉ báo cho người gửi mới.
func (mem *member) runSwarm(ctx context.Context, ses *swarmSession) {
	defer close(ses.ran)
	s := mem.swarm
	s.mu.Lock()
	store, manifest := s.store, s.manifest
	s.mu.Unlock()
	if store == nil {
		return
	}
	err := ses.node.Wait(ctx)
	saved := s.isFinished()
	if err == nil && !saved {
		err = store.Finish(ctx, true)
	}
	if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
		return
	}
	if err != nil {
		mem.swarmFailed(ses, reasonIOError, err.Error())
		return
	}
	duration := time.Since(ses.started)
	if !saved {
		dest := filepath.Join(mem.outDir, s.fileName)
		mem.mu.Lock()
		mem.received = dest
		mem.mu.Unlock()
		s.leave.mu.Lock()
		s.leave.full = true
		s.leave.mu.Unlock()
		progress := swarmProgressOf(ses.node.Stats())
		mem.printf("[✓] Đã nhận đủ, SHA-256 khớp (%.1f s): %s từ origin, %s từ thành viên khác. Lưu tại %s",
			duration.Seconds(), mibText(progress.FromOrigin), mibText(progress.FromMembers), dest)
		mem.printf("    Máy này đang giúp gửi tiếp cho các máy khác.")
	}
	// Lỗi gửi thì bỏ qua: origin đã thoát, máy này đang tự chạy (runSolo).
	_ = ses.sendProgress(func(p swarmProgressMsg) error {
		return ses.ctl.send(message.TypeGroupSwarmDone, swarmDoneMsg{ManifestID: manifest.ID(), DurationMs: duration.Milliseconds(), Progress: p})
	})
	if mem.leaveWhenDone {
		mem.wantLeave()
	}
}

// wantLeave: như khi người dùng nhấn Enter.
func (mem *member) wantLeave() {
	select {
	case mem.leaveSignal <- struct{}{}:
	default: // lần trước chưa xử lý xong
	}
}

func swarmProgressOf(stats swarm.Stats) swarmProgressMsg {
	p := swarmProgressMsg{Have: stats.Have, Connected: stats.Connected, Relayed: stats.Relayed}
	for from, bytes := range stats.Received {
		if from == originID {
			p.FromOrigin += bytes
		} else {
			p.FromMembers += bytes
		}
	}
	for _, bytes := range stats.Sent {
		p.Sent += bytes
	}
	return p
}

// sendProgress gửi tiến độ kèm các chunk vừa nhận, qua hàm send. Kể hết một lần được:
// file nào cũng có tối đa swarm.MaxChunks chunk.
func (s *swarmSession) sendProgress(send func(swarmProgressMsg) error) error {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	fresh := s.node.Arrivals(s.reported)
	p := swarmProgressOf(s.node.Stats())
	for _, a := range fresh {
		p.Got = append(p.Got, a.Chunk, a.From)
	}
	err := send(p)
	if err == nil {
		s.reported += len(fresh)
	}
	return err
}

// reportSwarmProgress báo tiến độ cho origin mỗi giây, và hiện ra màn hình: một thanh
// tiến độ cập nhật mỗi giây, hoặc mỗi 5 giây một dòng nếu không phải terminal.
func (mem *member) reportSwarmProgress(ctx context.Context, ses *swarmSession) {
	ticker := time.NewTicker(swarmProgressEvery)
	defer ticker.Stop()
	printed := time.Now()
	var meter speedMeter
	meter.add(printed, 0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		mem.swarm.mu.Lock()
		stopped := mem.swarm.closed || mem.swarm.active != ses // đã chuyển sang phiên khác
		size := mem.swarm.manifest.Size
		mem.swarm.mu.Unlock()
		if stopped {
			return
		}
		stats := ses.node.Stats()
		_ = ses.sendProgress(func(p swarmProgressMsg) error { // hỏng thì follow sẽ thấy
			return ses.ctl.send(message.TypeGroupSwarmProgress, p)
		})
		if stats.Have == stats.Total {
			continue
		}
		if mem.status != nil {
			p := swarmProgressOf(stats)
			mem.showStatus(swarmStatusText(stats, size, meter.add(time.Now(), p.FromOrigin+p.FromMembers)))
			continue
		}
		if time.Since(printed) >= swarmPrintEvery {
			printed = time.Now()
			mem.printf("[↓] %d%% (%d/%d chunk), đang nối %d máy.", 100*stats.Have/stats.Total, stats.Have, stats.Total, len(stats.Connected))
		}
	}
}

func (mem *member) swarmFailed(ses *swarmSession, reason, detail string) {
	mem.printf("[✗] Không nhận được dữ liệu (%s): %s", reason, detail)
	_ = ses.ctl.send(message.TypeGroupSwarmFailed, failedMsg{Reason: reason, Detail: detail})
	select {
	case mem.swarm.failed <- fmt.Errorf("%w: %s", errSwarmFailed, detail):
	default:
	}
}

// cleanTemp dọn thư mục tạm khi member kết thúc. Phần tải dở của swarm được giữ
// lại để lần sau tải tiếp, trừ khi đã quá cũ.
func (mem *member) cleanTemp() {
	dir := filepath.Join(mem.outDir, tempDirName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if len(entry.Name()) > len(swarmTempPrefix) && entry.Name()[:len(swarmTempPrefix)] == swarmTempPrefix {
			info, err := os.Stat(filepath.Join(path, "have"))
			if err == nil && time.Since(info.ModTime()) < swarmKeepPartial {
				continue
			}
		}
		_ = os.RemoveAll(path)
	}
	_ = os.Remove(dir) // chỉ xóa được khi đã rỗng
}
