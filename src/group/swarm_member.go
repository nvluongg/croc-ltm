package group

// swarm_member.go: phía member của chế độ swarm.
//
// Trình tự: mở cổng swarm trước khi chào origin → nhận manifest → mở lại phần
// tải dở hoặc tạo mới → nhận danh sách máy (cũng là lệnh bắt đầu) → trao đổi
// chunk → kiểm tra và lưu file → tiếp tục phục vụ cho tới khi cả nhóm xong.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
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
	ln    net.Listener
	parts swarmParts

	mu       sync.Mutex
	manifest *swarm.Manifest
	root     *receivefs.Root
	store    *swarm.Store
	node     *swarm.Node
	peers    []swarmPeer // danh sách mới nhất từ origin (nil = chưa bắt đầu)
	started  time.Time   // lúc nhận danh sách đầu tiên
	closed   bool
	// handedOver: origin đã báo sắp thoát (swarm_leave.go).
	handedOver bool
	failed     chan error // lỗi không đi tiếp được, để runSolo dừng
	leave      leaveState
	work       sync.WaitGroup

	reportMu sync.Mutex // giữ trong lúc gửi tin tiến độ, để các tin tới đúng thứ tự
	reported int        // đã kể cho origin bao nhiêu chunk (Node.Arrivals)
}

// openSwarmPort mở cổng để máy khác nối tới. Mở trước khi biết chế độ, vì số cổng
// phải có trong group-hello; chế độ khác swarm thì đóng lại ngay sau đó.
func openSwarmPort() (*memberSwarm, error) {
	ln, err := swarm.Listen()
	if err != nil {
		return nil, err
	}
	return &memberSwarm{ln: ln, failed: make(chan error, 1)}, nil
}

func (s *memberSwarm) port() int {
	if s == nil {
		return 0
	}
	return s.ln.Addr().(*net.TCPAddr).Port
}

// close dừng mọi thứ. Gọi nhiều lần được.
func (s *memberSwarm) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	node, store, root := s.node, s.store, s.root
	s.node, s.store, s.root = nil, nil, nil
	s.mu.Unlock()
	s.ln.Close()
	if node != nil {
		node.Close()
	}
	s.work.Wait()
	if store != nil {
		store.Close()
	}
	if root != nil {
		root.Close()
	}
}

// onSwarmManifest nhận một phần manifest; đủ mọi phần thì chuẩn bị nơi lưu.
func (mem *member) onSwarmManifest(ctx context.Context, m message.Message) {
	var part swarmManifestMsg
	err := decode(m, &part)
	var data []byte
	if err == nil {
		data, err = mem.swarm.parts.add(part)
	}
	if err != nil {
		mem.swarmFailed(reasonCrocError, "nhận manifest: "+err.Error())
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
		mem.swarmFailed(reasonCrocError, err.Error())
		return
	}
	// Mở lại phần tải dở phải băm lại dữ liệu cũ, có thể lâu: chạy riêng.
	mem.swarm.work.Go(func() {
		if err := mem.prepareSwarm(ctx, &manifest); err != nil && ctx.Err() == nil {
			mem.swarmFailed(reasonIOError, err.Error())
		}
	})
}

func (mem *member) prepareSwarm(ctx context.Context, manifest *swarm.Manifest) error {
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
	cfg := swarm.Config{
		ID: mem.welcome.MemberID, Store: store, Listener: s.ln, Limiter: mem.settings.limiter,
		OnBadPeer: mem.onSwarmBadPeer,
		OnAskStay: func(peer int) bool { return s.leave.answer(mem.welcome.MemberID, peer) },
		OnWarning: func(err error) { mem.printf("[!] %v", err) },
	}
	if mem.corrupt {
		cfg.Tamper = func(chunk int, data []byte) { data[len(data)/2] ^= 0xff }
	}
	node, err := swarm.NewNode(cfg)
	if err != nil {
		store.Close()
		root.Close()
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		node.Close()
		store.Close()
		root.Close()
		return net.ErrClosed
	}
	s.manifest, s.root, s.store, s.node = manifest, root, store, node
	peers := s.peers
	s.mu.Unlock()
	mem.warnSwarmOverwrite(manifest)
	if peers != nil {
		return mem.applySwarmPeers(ctx)
	}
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
	s.peers = append([]swarmPeer{}, list.Peers...) // không để nil: nil nghĩa là chưa bắt đầu
	ready := s.node != nil
	s.mu.Unlock()
	if ready {
		if err := mem.applySwarmPeers(ctx); err != nil {
			mem.printf("[!] Không cập nhật được danh sách máy: %v", err)
		}
	}
}

// applySwarmPeers đưa danh sách máy vào Node; lần đầu thì bắt đầu tải.
func (mem *member) applySwarmPeers(ctx context.Context) error {
	s := mem.swarm
	s.mu.Lock()
	node, peers, first := s.node, s.peers, s.started.IsZero()
	if node == nil {
		s.mu.Unlock()
		return nil
	}
	if first {
		s.started = time.Now()
	}
	s.mu.Unlock()
	if err := node.SetPeers(swarmPeersToNode(peers, mem.settings)); err != nil {
		return err
	}
	if first {
		mem.printf("[↓] Bắt đầu trao đổi chunk với %d máy...", len(peers))
		s.work.Go(func() { mem.runSwarm(ctx) })
		s.work.Go(func() { mem.reportSwarmProgress(ctx) })
	}
	return nil
}

// runSwarm chờ đủ chunk, kiểm tra SHA-256 từng file, lưu ra thư mục nhận.
func (mem *member) runSwarm(ctx context.Context) {
	s := mem.swarm
	s.mu.Lock()
	node, store, manifest, started := s.node, s.store, s.manifest, s.started
	s.mu.Unlock()
	if node == nil {
		return
	}
	err := node.Wait(ctx)
	if err == nil {
		err = store.Finish(ctx, true)
	}
	if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
		return
	}
	if err != nil {
		mem.swarmFailed(reasonIOError, err.Error())
		return
	}
	dest := filepath.Join(mem.outDir, mem.welcome.FileName)
	mem.mu.Lock()
	mem.received = dest
	mem.mu.Unlock()
	s.leave.mu.Lock()
	s.leave.full = true
	s.leave.mu.Unlock()
	progress := swarmProgressOf(node.Stats())
	mem.printf("[✓] Đã nhận đủ, SHA-256 khớp (%.1f s): %s từ origin, %s từ thành viên khác. Lưu tại %s",
		time.Since(started).Seconds(), mibText(progress.FromOrigin), mibText(progress.FromMembers), dest)
	mem.printf("    Máy này đang giúp gửi tiếp cho các máy khác.")
	// Lỗi gửi thì bỏ qua: origin đã thoát, máy này đang tự chạy (runSolo).
	duration := time.Since(started).Milliseconds()
	_ = mem.sendProgress(node, func(p swarmProgressMsg) error {
		return mem.ctl.send(message.TypeGroupSwarmDone, swarmDoneMsg{ManifestID: manifest.ID(), DurationMs: duration, Progress: p})
	})
	if mem.leaveWhenDone {
		select {
		case mem.leaveSignal <- struct{}{}:
		default:
		}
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
func (mem *member) sendProgress(node *swarm.Node, send func(swarmProgressMsg) error) error {
	s := mem.swarm
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	fresh := node.Arrivals(s.reported)
	p := swarmProgressOf(node.Stats())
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
func (mem *member) reportSwarmProgress(ctx context.Context) {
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
		node := mem.swarm.node
		mem.swarm.mu.Unlock()
		if node == nil {
			return
		}
		stats := node.Stats()
		_ = mem.sendProgress(node, func(p swarmProgressMsg) error { // hỏng thì loop sẽ thấy
			return mem.ctl.send(message.TypeGroupSwarmProgress, p)
		})
		if stats.Have == stats.Total {
			continue
		}
		if mem.status != nil {
			p := swarmProgressOf(stats)
			mem.showStatus(swarmStatusText(stats, mem.welcome.Size, meter.add(time.Now(), p.FromOrigin+p.FromMembers)))
			continue
		}
		if time.Since(printed) >= swarmPrintEvery {
			printed = time.Now()
			mem.printf("[↓] %d%% (%d/%d chunk), đang nối %d máy.", 100*stats.Have/stats.Total, stats.Have, stats.Total, len(stats.Connected))
		}
	}
}

func (mem *member) onSwarmBadPeer(peer, chunk int) {
	mem.printf("[⛔] Máy #%d gửi chunk %d sai SHA-256: bỏ chunk đó, ngắt máy này và lấy từ máy khác.", peer, chunk)
	_ = mem.ctl.send(message.TypeGroupSwarmBad, swarmBadMsg{Peer: peer, Chunk: chunk}) // origin đã thoát thì thôi
}

func (mem *member) swarmFailed(reason, detail string) {
	mem.printf("[✗] Không nhận được dữ liệu (%s): %s", reason, detail)
	_ = mem.ctl.send(message.TypeGroupSwarmFailed, failedMsg{Reason: reason, Detail: detail})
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
