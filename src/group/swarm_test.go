package group

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/swarm"
)

// swarmLab chạy relay, origin và các member của chế độ swarm trong cùng tiến
// trình, và cho phép test dừng từng máy ở bất cứ lúc nào.
type swarmLab struct {
	t      *testing.T
	relay  string
	origin *Origin
	screen *lockedBuffer
	ctx    context.Context

	originDone chan error
	result     *OriginResult
	stopOrigin context.CancelFunc
}

// lockedBuffer: màn hình giả, nhiều goroutine cùng ghi và test đọc được giữa chừng.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type labMember struct {
	name   string
	dir    string
	screen *lockedBuffer
	stop   context.CancelFunc // tắt máy đột ngột
	leave  chan struct{}      // nhấn Enter
	done   chan struct{}
	err    error
}

func newSwarmLab(t *testing.T, cfg OriginConfig) *swarmLab {
	t.Helper()
	return newSwarmLabAt(t, startTestRelay(t, ""), cfg)
}

func newSwarmLabAt(t *testing.T, relay string, cfg OriginConfig) *swarmLab {
	t.Helper()
	lab := &swarmLab{t: t, relay: relay, screen: &lockedBuffer{}, originDone: make(chan error, 1)}
	cfg.RelayAddress, cfg.Mode, cfg.Out = lab.relay, modeSwarm, lab.screen
	if cfg.LogDir == "" {
		cfg.LogDir = t.TempDir()
	}
	origin, err := NewOrigin(cfg)
	if err != nil {
		t.Fatal(err)
	}
	lab.origin = origin
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	lab.ctx = ctx
	originCtx, stop := context.WithCancel(ctx)
	lab.stopOrigin = stop
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		result, err := origin.Run(originCtx)
		lab.result = result
		lab.originDone <- err
	}()
	t.Cleanup(func() {
		stop()
		cancel()
		<-finished
	})
	time.Sleep(300 * time.Millisecond) // như runTestGroup: chờ origin mở room
	return lab
}

func (lab *swarmLab) join(name string, change ...func(*MemberConfig)) *labMember {
	m := &labMember{name: name, dir: lab.t.TempDir(), screen: &lockedBuffer{}, leave: make(chan struct{}, 1), done: make(chan struct{})}
	cfg := MemberConfig{RelayAddress: lab.relay, Code: lab.origin.Code(), OutDir: m.dir, Name: name, Out: m.screen}
	for _, f := range change {
		f(&cfg)
	}
	m.dir = cfg.OutDir
	ctx, stop := context.WithCancel(lab.ctx)
	m.stop = stop
	go func() {
		defer close(m.done)
		_, m.err = RunMember(ctx, cfg)
	}()
	lab.t.Cleanup(func() {
		stop()
		<-m.done
		if lab.t.Failed() {
			lab.t.Logf("--- màn hình %s ---\n%s", m.name, m.screen)
		}
	})
	return m
}

func (lab *swarmLab) waitOrigin() *OriginResult {
	lab.t.Helper()
	if err := <-lab.originDone; err != nil {
		lab.t.Fatalf("origin lỗi: %v\n%s", err, lab.screen)
	}
	lab.t.Logf("--- màn hình origin ---\n%s", lab.screen)
	return lab.result
}

func (lab *swarmLab) waitMembers(members ...*labMember) {
	lab.t.Helper()
	for _, m := range members {
		<-m.done
		if m.err != nil {
			lab.t.Errorf("%s lỗi: %v", m.name, m.err)
		}
	}
}

// waitFor chờ một điều kiện đúng, tối đa 30 s.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("chờ quá lâu: %s", what)
}

// treeOf: đường dẫn → SHA-256 của mọi file trong dir ("dir" cho thư mục), bỏ qua
// thư mục tạm của croc group.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, name)
		if entry.IsDir() {
			if entry.Name() == tempDirName {
				return filepath.SkipDir
			}
			tree[filepath.ToSlash(rel)] = "dir"
			return nil
		}
		data, err := os.ReadFile(name)
		sum := sha256.Sum256(data)
		tree[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func sameTree(t *testing.T, want, got map[string]string) {
	t.Helper()
	if fmt.Sprint(want) != fmt.Sprint(got) {
		t.Errorf("dữ liệu khác nhau:\nmong đợi %v\nnhận     %v", want, got)
	}
}

func checkNoTemp(t *testing.T, m *labMember) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(m.dir, tempDirName)); err == nil {
		t.Errorf("%s còn sót thư mục tạm", m.name)
	}
}

func TestSwarmThreeMembers(t *testing.T) {
	dir := t.TempDir()
	path, sha := writeRandomFile(t, dir, "phim.bin", 6<<20)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 3, ThrottleUpload: "4M"})
	members := []*labMember{lab.join("may-1"), lab.join("may-2"), lab.join("may-3")}
	result := lab.waitOrigin()
	lab.waitMembers(members...)

	if lab.origin.sha != sha {
		t.Errorf("gửi một file thì SHA-256 hiện ra phải là của file đó")
	}
	var fromMembers int64
	for i, m := range result.Members {
		if m.Status != statusDone || m.FromOrigin+m.FromMembers != 6<<20 {
			t.Errorf("#%d: %s, nhận %d + %d byte", m.ID, m.Status, m.FromOrigin, m.FromMembers)
		}
		fromMembers += m.FromMembers
		sameTree(t, want, treeOf(t, members[i].dir))
		checkNoTemp(t, members[i])
	}
	if fromMembers < 6<<20 {
		t.Errorf("chỉ có %d byte đi giữa các thành viên", fromMembers)
	}
	if ratio := float64(result.OriginBytes) / (6 << 20); ratio > 1.3 {
		t.Errorf("origin upload %.2f lần cỡ file", ratio)
	}
	checkEventLogHas(t, result.LogPath, logSwarmMemberDone, 3)

	// Bảng của `croc group report` có số byte gửi thật, chung bảng với chế độ khác.
	logs := t.TempDir()
	for i, name := range []string{"1.jsonl", "2.jsonl"} {
		data, err := os.ReadFile(result.LogPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(logs, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
		writeFakeRun(t, logs, fmt.Sprintf("20261208-01000%d-aaaa", i), modeP2P, 22000, 1, true)
	}
	var report bytes.Buffer
	if err := Report(&report, []string{logs}, ReportOptions{Detail: true}); err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", &report)
	text := report.String()
	averages := text[strings.Index(text, "Trung bình"):]
	if !strings.Contains(averages, mibText(result.OriginBytes)) || !strings.Contains(averages, "swarm") {
		t.Error("bảng trung bình sai")
	}
	if !strings.Contains(text, "Từ thành viên khác") {
		t.Error("bảng từng thành viên thiếu cột của swarm")
	}
}

// Một máy nhận tự giới hạn upload rất thấp: nó gửi đúng mức đó, và cả nhóm không bị
// kéo chậm theo.
func TestSwarmMemberLimitsItself(t *testing.T) {
	const size, own = 12 << 20, 128 << 10
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", size)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 4, ThrottleUpload: "4M"})
	weak := lab.join("may-yeu", func(c *MemberConfig) { c.ThrottleUpload = "128k" })
	// Xin giới hạn cao hơn mức origin đặt thì không được.
	greedy := lab.join("may-tham", func(c *MemberConfig) { c.ThrottleUpload = "100M" })
	members := []*labMember{weak, greedy, lab.join("may-3"), lab.join("may-4")}
	result := lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	if !strings.Contains(weak.screen.String(), "tự giới hạn upload ở 128k/s") {
		t.Error("máy yếu không báo giới hạn của nó")
	}
	if strings.Contains(greedy.screen.String(), "tự giới hạn") {
		t.Error("giới hạn cao hơn mức origin đặt mà vẫn được dùng")
	}
	for _, m := range result.Members {
		t.Logf("%s: gửi %s, xong sau %.1f s", m.Name, mibText(m.Uploaded), m.Elapsed.Seconds())
		// Lúc đầu được gửi ngay một lượng bằng một giây tốc độ.
		if most := own * (result.Total.Seconds() + 2); m.Name == "may-yeu" && float64(m.Uploaded) > most {
			t.Errorf("máy yếu gửi %d byte, giới hạn cho phép khoảng %.0f", m.Uploaded, most)
		}
	}
	// Mỗi chunk từ máy yếu mất 2 s; bị nó giữ chỗ thì phải mất hàng chục giây.
	if result.Total > 15*time.Second {
		t.Errorf("mất %.1f s, bị máy yếu kéo chậm", result.Total.Seconds())
	}
}

func TestMemberRejectsBadThrottle(t *testing.T) {
	code, err := NewGroupCode()
	if err != nil {
		t.Fatal(err)
	}
	_, err = RunMember(context.Background(), MemberConfig{Code: code, OutDir: t.TempDir(), ThrottleUpload: "nhanh"})
	if err == nil || !strings.Contains(err.Error(), "--throttleUpload") {
		t.Errorf("lỗi %v", err)
	}
}

func checkEventLogHas(t *testing.T, path, event string, want int) {
	t.Helper()
	count := 0
	for _, e := range readLogEvents(t, path) {
		if e["event"] == event {
			count++
		}
	}
	if count != want {
		t.Errorf("log có %d sự kiện %s, mong đợi %d", count, event, want)
	}
}

// makeLink tạo một symlink tới thư mục target. Windows chỉ cho Administrator tạo
// symlink, nên ở đó dùng junction: ai cũng tạo được và cũng dẫn sang chỗ khác.
func makeLink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		err = exec.Command("cmd", "/c", "mklink", "/J", link, target).Run()
	}
	if err != nil {
		t.Fatal("không tạo được liên kết:", err)
	}
}

func TestSwarmSendsFolder(t *testing.T) {
	base := t.TempDir()
	folder := filepath.Join(base, "Bài tập")
	for _, dir := range []string{"anh", "rong", "sau/hon"} {
		if err := os.MkdirAll(filepath.Join(folder, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeRandomFile(t, folder, "a.bin", 700<<10)
	writeRandomFile(t, filepath.Join(folder, "anh"), "b.jpg", 300<<10)
	writeRandomFile(t, filepath.Join(folder, "sau/hon"), "rỗng.txt", 0)
	want := treeOf(t, base)
	makeLink(t, filepath.Join(folder, "anh"), filepath.Join(folder, "lien-ket"))
	lab := newSwarmLab(t, OriginConfig{FilePath: folder, Expect: 2})
	members := []*labMember{lab.join("may-1"), lab.join("may-2")}
	lab.waitOrigin()
	lab.waitMembers(members...)
	for _, m := range members {
		sameTree(t, want, treeOf(t, m.dir))
		checkNoTemp(t, m)
	}
	if !strings.Contains(lab.screen.String(), "Bỏ qua 1 mục") {
		t.Error("không báo số symlink bị bỏ qua")
	}

	if _, err := NewOrigin(OriginConfig{FilePath: folder, Mode: modeP2P, Out: lab.screen}); err == nil {
		t.Error("chế độ p2p nhận thư mục")
	}
}

// ---------------------------------------------------------------------------
// Khi có lỗi (Phase 5)
// ---------------------------------------------------------------------------

func corrupting(cfg *MemberConfig) { cfg.CorruptForward = true }

// checkFiles: mỗi máy nhận đúng dữ liệu want.
func checkFiles(t *testing.T, want map[string]string, members ...*labMember) {
	t.Helper()
	for _, m := range members {
		sameTree(t, want, treeOf(t, m.dir))
	}
}

func TestSwarmCheaterIsBanned(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 6<<20)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 4, ThrottleUpload: "3M"})
	cheater := lab.join("gian-lan", corrupting)
	honest := []*labMember{lab.join("may-1"), lab.join("may-2"), lab.join("may-3")}
	result := lab.waitOrigin()
	lab.waitMembers(honest...)
	checkFiles(t, want, honest...)
	<-cheater.done
	for _, m := range result.Members {
		if m.Banned != (m.Name == "gian-lan") {
			t.Errorf("%s: bị cấm = %v", m.Name, m.Banned)
		}
		if m.Name != "gian-lan" && m.Status != statusDone {
			t.Errorf("%s: %s", m.Name, m.Status)
		}
	}
	checkEventLogHas(t, result.LogPath, logHolderBanned, 1)
}

func TestSwarmMemberCrashes(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 8<<20)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 3, ThrottleUpload: "3M"})
	a, b, c := lab.join("may-1"), lab.join("may-2"), lab.join("may-3")
	waitFor(t, "nhóm bắt đầu", func() bool { return strings.Contains(a.screen.String(), "Bắt đầu trao đổi") })
	time.Sleep(700 * time.Millisecond)
	a.stop()
	result := lab.waitOrigin()
	lab.waitMembers(b, c)
	checkFiles(t, want, b, c)
	for _, m := range result.Members {
		if want := map[bool]string{true: statusOffline, false: statusDone}[m.Name == "may-1"]; m.Status != want {
			t.Errorf("%s: %s, mong đợi %s", m.Name, m.Status, want)
		}
	}
}

// startLate chạy một nhóm hai máy, cho máy thứ ba vào khi đã bắt đầu.
func startLate(t *testing.T, size int, throttle string, cfg OriginConfig, change ...func(*MemberConfig)) (*swarmLab, []*labMember, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", size)
	cfg.FilePath, cfg.Expect, cfg.ThrottleUpload = path, 2, throttle
	lab := newSwarmLab(t, cfg)
	members := []*labMember{lab.joinLeavable("may-1", change...), lab.joinLeavable("may-2", change...)}
	waitFor(t, "hai máy đầu nhận được phần lớn", func() bool { return chunksOnDisk(members[0]) >= size*3/4/int(swarm.MinChunkSize) })
	members = append(members, lab.joinLeavable("may-3"))
	return lab, members, treeOf(t, dir)
}

// chunksOnDisk: số chunk máy m đã lưu, đọc từ file "have" trong thư mục tạm.
func chunksOnDisk(m *labMember) int {
	files, _ := filepath.Glob(filepath.Join(m.dir, tempDirName, "*", "have"))
	count := 0
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil || len(data) < sha256.Size {
			continue
		}
		for _, b := range data[sha256.Size:] {
			count += bits.OnesCount8(b)
		}
	}
	return count
}

// joinLeavable: như join, nhưng test nhấn Enter được qua m.leave.
func (lab *swarmLab) joinLeavable(name string, change ...func(*MemberConfig)) *labMember {
	enter := make(chan struct{}, 1)
	m := lab.join(name, append(change, func(cfg *MemberConfig) { cfg.Leave = enter })...)
	m.leave = enter
	return m
}

func TestSwarmLateJoin(t *testing.T) {
	lab, members, want := startLate(t, 6<<20, "4M", OriginConfig{})
	result := lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	if ratio := float64(result.OriginBytes) / (6 << 20); ratio > 1.6 {
		t.Errorf("origin upload %.2f lần: máy vào muộn phải lấy chủ yếu từ thành viên khác", ratio)
	}
}

// Hai mạng LAN không nối thẳng được với nhau: cụm kia nhận qua relay chung, và
// dữ liệu chỉ đi qua relay khoảng một lần.
func TestSwarmTwoClusters(t *testing.T) {
	probeBlocked = func(from, to string) bool { return strings.HasPrefix(from, "may-b") != strings.HasPrefix(to, "may-b") }
	t.Cleanup(func() { probeBlocked = nil })
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 6<<20)
	want := treeOf(t, dir)
	relay, sent := countingRelay(t, startTestRelay(t, ""))
	lab := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 5, ThrottleUpload: "4M"})
	members := []*labMember{lab.join("may-a1"), lab.join("may-b1"), lab.join("may-b2"), lab.join("may-b3"), lab.join("may-a2")}
	result := lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	// Đếm ở relay chứ không đếm FromOrigin: cụm B còn lấy chunk của máy đại diện cụm A.
	if relayed := sent.Load(); relayed < 6<<20 || relayed > 9<<20 {
		t.Errorf("%d byte đi qua relay, mong đợi khoảng một lần cỡ file", relayed)
	}
	if ratio := float64(result.OriginBytes) / (6 << 20); ratio > 2.6 {
		t.Errorf("origin upload %.2f lần cỡ file", ratio)
	}
}

// Probe đi được nhưng firewall chặn cổng swarm của mọi máy.
func TestSwarmPortBlockedUsesRelay(t *testing.T) {
	swarmAddrHook = func(string) string { return "127.0.0.1:1" }
	saved := swarmNoLinkLimit
	swarmNoLinkLimit = 2 * time.Second
	t.Cleanup(func() { swarmAddrHook, swarmNoLinkLimit = nil, saved })
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 2<<20)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 2})
	members := []*labMember{lab.join("may-1"), lab.join("may-2")}
	lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	if !strings.Contains(lab.screen.String(), "Cho đi qua relay") {
		t.Error("origin không báo phải đi qua relay")
	}
}

// ---------------------------------------------------------------------------
// Thoát sớm (mục 4.9)
// ---------------------------------------------------------------------------

func TestSwarmOriginLeavesWhenSafe(t *testing.T) {
	lab, members, want := startLate(t, 8<<20, "2M", OriginConfig{LeaveWhenSafe: true})
	result := lab.waitOrigin()
	if !result.HandedOver || result.Members[2].Status != statusReceiving {
		t.Fatalf("origin không thoát sớm: %+v", result)
	}
	select {
	case <-members[2].done:
		t.Fatal("máy thứ ba xong trước khi origin thoát, test không có ý nghĩa")
	default:
	}
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	checkEventLogHas(t, result.LogPath, logSwarmHandover, 1)
	checkEventLogHas(t, result.LogPath, logGroupFinished, 0)
}

// Origin đã thoát, rồi một trong hai máy giữ dữ liệu tắt đột ngột.
func TestSwarmHolderCrashesAfterHandover(t *testing.T) {
	lab, members, want := startLate(t, 8<<20, "2M", OriginConfig{LeaveWhenSafe: true})
	if !lab.waitOrigin().HandedOver {
		t.Fatal("origin không thoát sớm")
	}
	members[0].stop()
	lab.waitMembers(members[1], members[2])
	checkFiles(t, want, members[1], members[2])
}

// Hai máy giữ dữ liệu cùng xin về: chưa có ai thay nên cả hai ở lại tới khi máy
// thứ ba xong.
func TestSwarmHoldersAskToLeave(t *testing.T) {
	// File 12 MiB để máy thứ ba còn khoảng 1 s mà vào nhóm trước khi hai máy kia xong.
	lab, members, want := startLate(t, 12<<20, "3M", OriginConfig{LeaveWhenSafe: true}, func(cfg *MemberConfig) { cfg.LeaveWhenDone = true })
	// --leave-when-done: hai máy đầu xong là về ngay vì origin còn đó. Khi đó
	// origin không có ai để giao lại nên phải ở lại tới khi máy thứ ba xong.
	lab.waitMembers(members[0], members[1])
	result := lab.waitOrigin()
	if result.HandedOver {
		t.Error("origin thoát khi không còn ai giữ đủ dữ liệu")
	}
	lab.waitMembers(members...)
	checkFiles(t, want, members...)

	lab, members, want = startLate(t, 8<<20, "1M", OriginConfig{LeaveWhenSafe: true})
	// Nhấn Enter ngay khi từng máy biết người gửi đã thoát. Không chờ origin.Run
	// trả về: chỉ cần nó đóng chậm 2 s là máy thứ ba đã xong, không còn gì để hỏi.
	for _, m := range members[:2] {
		waitFor(t, m.name+" biết người gửi đã thoát", func() bool { return strings.Contains(m.screen.String(), "Người gửi đã thoát") })
		m.leave <- struct{}{}
	}
	if !lab.waitOrigin().HandedOver {
		t.Fatal("origin không thoát sớm")
	}
	third := members[2]
	for _, m := range members[:2] {
		<-m.done
		if m.err != nil {
			t.Errorf("%s: %v", m.name, m.err)
		}
		if !strings.Contains(third.screen.String(), "Đã nhận đủ") {
			waitFor(t, "máy thứ ba nhận đủ ngay sau đó", func() bool { return strings.Contains(third.screen.String(), "Đã nhận đủ") })
		}
		if !strings.Contains(m.screen.String(), "chưa đủ 2 máy khác ở lại") {
			t.Errorf("%s không báo là chưa về được", m.name)
		}
	}
	lab.waitMembers(third)
	checkFiles(t, want, members...)
}

// Origin tắt đột ngột (không bàn giao) sau khi hai máy đã đủ.
func TestSwarmOriginCrashes(t *testing.T) {
	lab, members, want := startLate(t, 8<<20, "2M", OriginConfig{})
	for _, m := range members[:2] {
		waitFor(t, m.name+" xong", func() bool { return strings.Contains(m.screen.String(), "Đã nhận đủ") })
	}
	lab.stopOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
}

func TestSafeHolders(t *testing.T) {
	for _, c := range []struct {
		name       string
		full       []int
		unfinished map[int][]int
		want       []int
		ok         bool
	}{
		{"chưa ai xong", nil, map[int][]int{1: {0, 2}, 2: {0, 1}}, nil, false},
		{"mới có một máy đủ", []int{1}, map[int][]int{2: {0, 1}}, nil, false},
		{"hai máy đủ", []int{1, 2}, map[int][]int{3: {0, 1, 2}}, []int{1, 2}, true},
		{"đủ nhưng máy 4 chỉ nối tới một máy", []int{1, 2}, map[int][]int{3: {1, 2}, 4: {0, 2, 3}}, nil, false},
		{"hai cụm mạng, mỗi cụm có hai máy đủ", []int{1, 2, 5, 6}, map[int][]int{3: {0, 1, 2}, 7: {5, 6}}, []int{1, 2, 5, 6}, true},
		{"danh sách trùng lặp hoặc có chính nó không được tính", []int{1, 3}, map[int][]int{3: {1, 1, 3}}, nil, false},
	} {
		got, ok := safeHolders(c.full, c.unfinished)
		if ok != c.ok || fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v %v, mong đợi %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// Dù nhiều máy cùng xin về theo thứ tự nào, luôn còn ít nhất hai máy ở lại.
func TestLeaveAlwaysKeepsTwo(t *testing.T) {
	for round := range 300 {
		n := 2 + round%5
		states := make([]*leaveState, n)
		for i := range states {
			states[i] = &leaveState{full: true}
		}
		left := make([]bool, n)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i := range states {
			wg.Go(func() {
				for range 10 {
					var others []int
					mu.Lock()
					for j := range states {
						if j != i && !left[j] {
							others = append(others, j)
						}
					}
					mu.Unlock()
					if states[i].canGo(others, func(peer int) bool { return states[peer].answer(peer, i) }) {
						mu.Lock()
						left[i] = true
						mu.Unlock()
						return
					}
				}
			})
		}
		wg.Wait()
		staying := 0
		for _, gone := range left {
			if !gone {
				staying++
			}
		}
		if staying != 2 {
			t.Fatalf("%d máy cùng xin về: còn %d máy, mong đợi đúng 2", n, staying)
		}
	}
}

// ---------------------------------------------------------------------------
// Tải tiếp (mục 4.11)
// ---------------------------------------------------------------------------

func TestSwarmResumesFromAnotherSender(t *testing.T) {
	relay := startTestRelay(t, "")
	path, _ := writeRandomFile(t, t.TempDir(), "phim.bin", 8<<20)
	lab := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 1, ThrottleUpload: "4M"})
	m := lab.join("may-1")
	waitFor(t, "nhóm bắt đầu", func() bool { return strings.Contains(m.screen.String(), "Bắt đầu trao đổi") })
	waitFor(t, "tải được khoảng một nửa", func() bool { return chunksOnDisk(m) >= 16 })
	m.stop()
	lab.stopOrigin()
	<-m.done
	<-lab.originDone
	if _, err := os.Stat(filepath.Join(m.dir, "phim.bin")); err == nil {
		t.Fatal("máy nhận đã xong trước khi bị tắt, test không có ý nghĩa")
	}

	// Người khác có cùng dữ liệu, ở đường dẫn khác, gửi lại bằng mã nhóm mới.
	other := t.TempDir()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "phim.bin"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	lab = newSwarmLabAt(t, relay, OriginConfig{FilePath: filepath.Join(other, "phim.bin"), Expect: 1})
	again := lab.join("may-1", func(cfg *MemberConfig) { cfg.OutDir = m.dir })
	result := lab.waitOrigin()
	lab.waitMembers(again)
	checkFiles(t, treeOf(t, other), again)
	checkNoTemp(t, again)
	if !strings.Contains(again.screen.String(), "Tìm thấy phần tải dở") {
		t.Errorf("không tải tiếp:\n%s", again.screen)
	}
	if got := result.Members[0].FromOrigin; got == 0 || got > 6<<20 {
		t.Errorf("tải lại %d byte, mong đợi chỉ phần còn thiếu", got)
	}
}
