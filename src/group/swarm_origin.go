package group

// swarm_origin.go: phía origin của chế độ swarm.
//
// Khác các chế độ kia, ở đây không có "lượt" (assignment) nào. Origin chỉ:
//
//  1. gửi manifest (danh sách file và SHA-256 từng chunk) cho mỗi member;
//  2. khi bắt đầu, báo cho mỗi máy danh sách các máy khác kèm khóa riêng của
//     từng cặp, và cập nhật mỗi khi có máy vào, rớt, hoặc có kết quả probe mới;
//  3. phục vụ chunk như mọi máy khác (src/swarm), kiểu super-seeding;
//  4. theo dõi tiến độ, cấm máy gian lận, in và ghi log.
//
// Ai lấy chunk nào từ ai là do từng máy tự quyết định.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/schollz/croc/v11/src/message"
	"github.com/schollz/croc/v11/src/swarm"
)

// swarmNoLinkLimit: member đã được bắt đầu mà chừng này thời gian vẫn chưa nối
// được với máy nào (ví dụ firewall chặn cổng swarm dù probe đi được) thì cho nó
// gặp origin qua relay. Là biến để test chạy nhanh.
var swarmNoLinkLimit = 8 * time.Second

// swarmStallLimit: member không có thêm chunk nào trong chừng này thời gian thì
// coi như hỏng, để cả nhóm không chờ mãi.
var swarmStallLimit = 90 * time.Second

// swarmAddrHook: CHỈ DÙNG TRONG TEST, để giả lập firewall chặn cổng swarm dù probe
// đi được. nil khi chạy thật.
var swarmAddrHook func(addr string) string

type originSwarm struct {
	src      []swarm.SourceFile
	manifest *swarm.Manifest
	wire     []swarmManifestMsg // manifest đã chia phần, sẵn sàng gửi
	skipped  int
	master   []byte // BÍ MẬT: khóa gốc, không gửi cho ai

	store *swarm.Store
	node  *swarm.Node

	dirty     bool           // danh sách máy có thể đã đổi, cần tính lại
	sentPeers map[int]string // danh sách đã gửi cho từng member gần nhất
	needRelay map[int]bool   // member phải gặp origin qua relay dù probe nói nối được
	reports   map[int][]int  // máy bị báo → các máy đã báo
	printedAt time.Time

	// Origin thoát sớm (swarm_leave.go).
	leaving  bool      // người gửi muốn thoát khi an toàn
	saidSafe bool      // đã báo "có thể thoát an toàn"
	handover *handover // đang chờ các member trả lời
	left     bool      // đã bàn giao xong
}

// swarmMember là những gì origin biết về tiến độ của một member.
type swarmMember struct {
	progress   swarmProgressMsg
	progressAt time.Time // lần cuối số chunk tăng
	linkedAt   time.Time // lần cuối thấy có kết nối (hoặc lúc bắt đầu)
	started    bool
}

func newOriginSwarm(path string) (*originSwarm, error) {
	src, emptyDirs, skipped, err := swarmSource(path)
	if err != nil {
		return nil, err
	}
	manifest, err := swarm.BuildManifest(context.Background(), src, emptyDirs)
	if err != nil {
		return nil, err
	}
	master, err := swarm.NewMaster()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if len(data) > maxSwarmManifest {
		return nil, fmt.Errorf("danh sách file quá dài (%d MiB), hãy nén thư mục lại trước khi gửi", len(data)>>20)
	}
	sum := sha256.Sum256(data)
	s := &originSwarm{
		src: src, manifest: manifest, skipped: skipped, master: master,
		sentPeers: map[int]string{}, needRelay: map[int]bool{}, reports: map[int][]int{},
	}
	for chunk := range slices.Chunk(data, swarmManifestPart) {
		s.wire = append(s.wire, swarmManifestMsg{Part: len(s.wire), SHA256: hex.EncodeToString(sum[:]), Data: chunk})
	}
	for i := range s.wire {
		s.wire[i].Parts = len(s.wire)
	}
	return s, nil
}

// displaySHA: gửi một file thì là SHA-256 của file đó; gửi thư mục thì là mã của
// manifest.
func (s *originSwarm) displaySHA() string {
	if s.singleFile() {
		return hex.EncodeToString(s.manifest.Files[0].SHA256)
	}
	return s.manifest.ID()
}

func (s *originSwarm) singleFile() bool {
	return len(s.manifest.Files) == 1 && len(s.manifest.EmptyDirs) == 0 && !strings.Contains(s.manifest.Files[0].Path, "/")
}

// openSwarm mở dữ liệu và cổng nhận kết nối chunk. Gọi một lần ở đầu Run.
func (o *Origin) openSwarm() error {
	s := o.swarm
	var err error
	if s.store, err = swarm.OpenComplete(s.src, s.manifest); err != nil {
		return err
	}
	s.node, err = swarm.NewNode(swarm.Config{
		ID: originID, Store: s.store, Seed: true, Limiter: o.limiter,
		OnWarning: func(err error) { o.emit(evSwarmWarning{err}) },
	})
	if err != nil {
		s.store.Close()
	}
	return err
}

func (s *originSwarm) close() {
	s.node.Close()
	s.store.Close()
}

// uploaded: số byte origin đã gửi thật, kể cả phần bị bỏ.
func (s *originSwarm) uploaded() int64 {
	var total int64
	for _, bytes := range s.node.Stats().Sent {
		total += bytes
	}
	return total
}

// evSwarmWarning: cảnh báo từ Node của origin, ví dụ file gốc bị sửa.
type evSwarmWarning struct{ err error }

// swarmMemberJoined gửi manifest cho member mới. Gửi ở goroutine riêng vì manifest
// có thể vài MiB, không được làm vòng lặp chính chờ.
func (o *Origin) swarmMemberJoined(m *memberState) {
	parts, ctl := o.swarm.wire, m.ctl
	go func() {
		for _, part := range parts {
			if ctl.send(message.TypeGroupSwarmManifest, part) != nil {
				return // mất kết nối: readMember sẽ báo evMemberGone
			}
		}
	}()
	o.swarm.dirty = true
}

// swarmTick chạy sau mỗi sự kiện và mỗi giây, từ lúc nhóm đã bắt đầu.
func (o *Origin) swarmTick(now time.Time) {
	for _, id := range o.order {
		m := o.members[id]
		if m.status == statusWaiting && m.online && !m.probing() {
			m.status = statusReceiving
			m.swarm = swarmMember{progressAt: now, linkedAt: now, started: true}
			o.swarm.dirty = true
		}
		if m.status != statusReceiving || !m.online {
			continue
		}
		if !o.swarm.needRelay[id] && now.Sub(m.swarm.linkedAt) >= swarmNoLinkLimit {
			o.swarm.needRelay[id] = true
			o.swarm.dirty = true
			o.printf("[!] #%d %s chưa nối thẳng được với máy nào (có thể firewall chặn cổng %d–%d). Cho đi qua relay.",
				m.id, m.name, swarm.FirstPort, swarm.LastPort)
		}
		if now.Sub(m.swarm.progressAt) >= swarmStallLimit {
			o.swarmFail(m, fmt.Sprintf("không nhận thêm được chunk nào trong %.0f s", swarmStallLimit.Seconds()))
		}
	}
	if o.swarm.dirty {
		o.swarm.dirty = false
		o.sendSwarmPeers()
	}
	if !o.allFinished() {
		o.checkHandover(now)
	}
	if o.swarm.printedAt.IsZero() {
		o.swarm.printedAt = now
	}
	if now.Sub(o.swarm.printedAt) >= swarmPrintEvery {
		o.swarm.printedAt = now
		o.printSwarmProgress()
	}
}

func (o *Origin) swarmFail(m *memberState, reason string) {
	m.status = statusFailed
	o.printf("[✗] #%d %s hỏng: %s", m.id, m.name, reason)
	o.logEvent(logTransferFailed, map[string]any{"source": originID, "target": m.id, "reason": reason, "next": "failed"})
}

// swarmRelayPairs: các cặp phải gặp nhau qua relay. Mỗi cụm LAN không nối thẳng
// được tới cụm của origin có tối đa hai máy đại diện gặp origin qua relay; các
// máy còn lại trong cụm lấy chunk từ máy đại diện. Nhờ vậy dữ liệu chỉ đi qua
// relay khoảng một lần cho mỗi cụm.
func (o *Origin) swarmRelayPairs() map[[2]int]bool {
	pairs := map[[2]int]bool{}
	ids := []int{originID}
	for _, id := range o.order {
		if m := o.members[id]; m.online && !m.banned {
			ids = append(ids, id)
		}
	}
	for _, group := range clusters(ids, o.reach) {
		if slices.Contains(group, originID) {
			continue
		}
		for _, id := range group[:min(2, len(group))] {
			pairs[[2]int{originID, id}] = true
		}
	}
	for id := range o.swarm.needRelay {
		pairs[[2]int{originID, id}] = true
	}
	return pairs
}

// swarmPeersOf: danh sách máy mà máy id được trao đổi cùng.
func (o *Origin) swarmPeersOf(id int, relayPairs map[[2]int]bool) []swarmPeer {
	if m := o.members[id]; m != nil && m.banned {
		return nil
	}
	var peers []swarmPeer
	add := func(other, port int, name string) {
		p := swarmPeer{
			ID: other, Name: name, Key: swarm.PairKey(o.swarm.master, id, other),
			Relay: relayPairs[[2]int{min(id, other), max(id, other)}],
		}
		if ip := o.reach[probeLink{from: id, to: other}]; ip != "" && port > 0 {
			addr := net.JoinHostPort(ip, strconv.Itoa(port))
			if swarmAddrHook != nil {
				addr = swarmAddrHook(addr)
			}
			p.Addrs = []string{addr}
		}
		peers = append(peers, p)
	}
	if id != originID {
		add(originID, o.swarm.node.Port(), "origin")
	}
	for _, other := range o.order {
		if m := o.members[other]; other != id && m.online && !m.banned {
			add(other, m.hello.SwarmPort, o.sourceName(other))
		}
	}
	return peers
}

// sendSwarmPeers báo danh sách mới cho những máy có thay đổi.
func (o *Origin) sendSwarmPeers() {
	relayPairs := o.swarmRelayPairs()
	mine := swarmPeersToNode(o.swarmPeersOf(originID, relayPairs), o.croc)
	groups := o.swarmGroups()
	for i := range mine {
		mine[i].Group = groups[mine[i].ID]
	}
	if err := o.swarm.node.SetPeers(mine); err != nil {
		o.printf("[!] Không cập nhật được danh sách máy: %v", err)
	}
	for _, id := range o.order {
		m := o.members[id]
		if !m.online || !m.swarm.started {
			continue
		}
		peers := o.swarmPeersOf(id, relayPairs)
		data, err := json.Marshal(peers)
		if err != nil || string(data) == o.swarm.sentPeers[id] {
			continue
		}
		if m.ctl.send(message.TypeGroupSwarmPeers, swarmPeersMsg{Peers: peers}) == nil {
			o.swarm.sentPeers[id] = string(data)
		}
	}
}

// swarmGroups chia các member theo cụm nối thẳng được với nhau, để origin hé lộ
// mỗi chunk một lần cho mỗi cụm. Máy phải đi qua relay dù probe nói nối được thì
// coi như ở một mình.
func (o *Origin) swarmGroups() map[int]int {
	groups := map[int]int{}
	for i, cluster := range o.currentClusters() {
		for _, id := range cluster {
			groups[id] = i
			if o.swarm.needRelay[id] {
				groups[id] = -id
			}
		}
	}
	return groups
}

// swarmPeersToNode đổi danh sách nhận qua kênh điều khiển sang dạng của src/swarm.
func swarmPeersToNode(peers []swarmPeer, settings crocSettings) []swarm.Peer {
	var list []swarm.Peer
	for _, p := range peers {
		peer := swarm.Peer{ID: p.ID, Origin: p.ID == originID, Addrs: p.Addrs, Key: p.Key}
		if p.Relay {
			peer.Relay = relayMeeting(settings.relay, settings.relayPass, p.Key)
		}
		list = append(list, peer)
	}
	return list
}

func (o *Origin) onSwarmMessage(m *memberState, msg message.Message) {
	fail := func(err error) { o.printf("[?] #%d gửi %s hỏng: %v", m.id, msg.Type, err) }
	switch msg.Type {
	case message.TypeGroupSwarmProgress:
		var p swarmProgressMsg
		if err := decode(msg, &p); err != nil {
			fail(err)
			return
		}
		o.onSwarmProgress(m, p)
	case message.TypeGroupSwarmBad:
		var bad swarmBadMsg
		if err := decode(msg, &bad); err != nil {
			fail(err)
			return
		}
		o.onSwarmBad(m, bad)
	case message.TypeGroupSwarmDone:
		var done swarmDoneMsg
		if err := decode(msg, &done); err != nil {
			fail(err)
			return
		}
		o.onSwarmDone(m, done)
	case message.TypeGroupSwarmHandoverOK:
		if h := o.swarm.handover; h != nil {
			delete(h.waiting, m.id)
		}
	case message.TypeGroupSwarmFailed:
		var f failedMsg
		if err := decode(msg, &f); err != nil {
			fail(err)
			return
		}
		if m.status != statusDone {
			o.swarmFail(m, f.Reason+": "+f.Detail)
		}
	}
}

func (o *Origin) onSwarmProgress(m *memberState, p swarmProgressMsg) {
	now := time.Now()
	if p.Have > m.swarm.progress.Have {
		m.swarm.progressAt = now
	}
	if len(p.Connected) > 0 || !m.swarm.started {
		m.swarm.linkedAt = now
	}
	m.swarm.progress = p
}

// onSwarmBad: member m báo máy bad.Peer gửi chunk sai.
func (o *Origin) onSwarmBad(m *memberState, bad swarmBadMsg) {
	accused := o.members[bad.Peer]
	if accused == nil || accused.id == m.id || slices.Contains(o.swarm.reports[accused.id], m.id) {
		return
	}
	reporters := append(o.swarm.reports[accused.id], m.id)
	o.swarm.reports[accused.id] = reporters
	accused.sendFailed++
	o.printf("[!] #%d %s báo: #%d %s gửi chunk %d sai SHA-256. Đã bỏ chunk và ngắt máy đó.",
		m.id, m.name, accused.id, accused.name, bad.Chunk)
	o.logEvent(logSwarmBadChunk, map[string]any{"member": accused.id, "name": accused.name, "reporter": m.id, "chunk": bad.Chunk})
	if accused.banned || len(reporters) < swarmMinReports {
		return
	}
	accused.banned = true
	o.swarm.node.Ban(accused.id)
	o.swarm.dirty = true
	o.printf("[⛔] Cấm #%d %s: %d máy khác nhau báo gửi chunk sai.", accused.id, accused.name, len(reporters))
	o.logEvent(logHolderBanned, map[string]any{"member": accused.id, "name": accused.name})
	if accused.status == statusReceiving || accused.status == statusWaiting {
		o.swarmFail(accused, "bị cấm vì gửi chunk sai")
	}
}

func (o *Origin) onSwarmDone(m *memberState, done swarmDoneMsg) {
	if m.status == statusDone {
		return
	}
	if done.ManifestID != o.swarm.manifest.ID() || done.Progress.Have != o.swarm.manifest.ChunkCount() {
		o.swarmFail(m, "giá trị member báo về không khớp dữ liệu gốc")
		return
	}
	m.status = statusDone
	m.elapsed = time.Since(o.startTime)
	m.sourceSince = time.Now()
	m.transferTime = time.Duration(done.DurationMs) * time.Millisecond
	m.attempts = 1
	m.swarm.progress = done.Progress
	m.route = routeLAN
	relayPairs := o.swarmRelayPairs()
	if !slices.ContainsFunc(done.Progress.Connected, func(id int) bool {
		direct := o.reach[probeLink{m.id, id}] != "" || o.reach[probeLink{id, m.id}] != ""
		return direct && !relayPairs[[2]int{min(id, m.id), max(id, m.id)}]
	}) {
		m.route = routeRelay
	}
	o.printf("[✓] #%d %s nhận đủ sau %.1f s, SHA-256 khớp: %s từ origin, %s từ thành viên khác",
		m.id, m.name, m.elapsed.Seconds(), mibText(done.Progress.FromOrigin), mibText(done.Progress.FromMembers))
	o.logEvent(logSwarmMemberDone, map[string]any{
		"member": m.id, "name": m.name, "elapsedMs": m.elapsed.Milliseconds(), "durationMs": done.DurationMs,
		"fromOrigin": done.Progress.FromOrigin, "fromMembers": done.Progress.FromMembers, "sent": done.Progress.Sent, "route": m.route,
	})
}
