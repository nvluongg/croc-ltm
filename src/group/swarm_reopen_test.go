package group

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/message"
)

// Một máy rời nhóm để lại room trống ở giữa các room origin đang chờ. Máy tới sau dò
// lần lượt từ room 1, nên origin phải chờ lại ở đúng room đó.
func TestJoinAfterSomeoneLeft(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 12<<20)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 2, ThrottleUpload: "1M"})
	first, second := lab.join("may-1"), lab.join("may-2")
	waitFor(t, "nhóm bắt đầu", func() bool { return strings.Contains(second.screen.String(), "Bắt đầu trao đổi") })
	first.stop()
	waitFor(t, "origin biết máy 1 đã đi", func() bool { return strings.Contains(lab.screen.String(), "mất kết nối") })
	time.Sleep(500 * time.Millisecond)
	third := lab.join("may-3")
	waitFor(t, "máy 3 vào được nhóm", func() bool { return strings.Contains(third.screen.String(), "Đã vào nhóm") })
	lab.waitOrigin()
	lab.waitMembers(second, third)
	checkFiles(t, want, second, third)
}

// seekFast cho các máy tìm người mở lại nhóm nhanh hơn.
func seekFast(t *testing.T) {
	t.Helper()
	first, most, per, refused := seekFirst, seekMin, seekPerPeer, refusedRetry
	seekFirst, seekMin, seekPerPeer, refusedRetry = 300*time.Millisecond, 600*time.Millisecond, 100*time.Millisecond, time.Second
	t.Cleanup(func() { seekFirst, seekMin, seekPerPeer, refusedRetry = first, most, per, refused })
}

// crash tắt người gửi đột ngột và chờ nó dừng hẳn.
func (lab *swarmLab) crash() {
	lab.stopOrigin()
	<-lab.originDone
}

// copyOf chép dữ liệu sang chỗ khác, như ở máy của người mở lại nhóm.
func copyOf(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), filepath.Base(path))
	if err := os.WriteFile(other, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return other
}

func says(m *labMember, text string) func() bool {
	return func() bool { return strings.Contains(m.screen.String(), text) }
}

// Tắt người gửi khi chưa ai đủ, người khác mở lại bằng cùng mã: mọi máy tự nối lại và
// xong, không tải lại chunk đã có. Sau đó còn nhận thêm được một máy mới.
func TestSwarmReopenWithSameCode(t *testing.T) {
	const size = 12 << 20
	seekFast(t)
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", size)
	want := treeOf(t, dir)
	relay := startTestRelay(t, "")
	first := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 3, ThrottleUpload: "2M"})
	members := []*labMember{first.join("may-1"), first.join("may-2"), first.join("may-3")}
	waitFor(t, "tải được một phần", func() bool { return chunksOnDisk(members[0]) >= 12 })
	first.crash()
	for _, m := range members {
		waitFor(t, m.name+" biết đã mất người gửi", says(m, "Mất kết nối với người gửi"))
		if says(m, "Đã nhận đủ")() {
			t.Fatal("đã có máy nhận đủ trước khi người gửi tắt, test không có ý nghĩa")
		}
	}
	// Lúc mất người gửi, các máy vẫn chia nhau phần đã có.
	time.Sleep(time.Second)

	second := newSwarmLabAt(t, relay, OriginConfig{FilePath: copyOf(t, path), Expect: 3, Code: first.origin.Code(), ThrottleUpload: "4M"})
	if second.origin.Code() != first.origin.Code() {
		t.Fatal("mở lại nhóm mà mã nhóm đổi")
	}
	waitFor(t, "nhóm bắt đầu lại", func() bool { return strings.Contains(second.screen.String(), "=== Bắt đầu") })
	late := second.join("may-4")
	result := second.waitOrigin()
	first.waitMembers(append(members, late)...)
	checkFiles(t, want, append(members, late)...)
	code := dataCode(second.origin.swarm.manifest)
	for _, m := range append(members, late) {
		checkNoTemp(t, m)
		if !says(m, code)() {
			t.Errorf("%s không hiện mã kiểm tra %s", m.name, code)
		}
	}
	for _, m := range result.Members {
		if m.Status != statusDone {
			t.Errorf("%s: %s", m.Name, m.Status)
		}
		// Chunk đang tải dở lúc người gửi tắt thì phải tải lại, nên không đòi đúng từng byte.
		if got := m.FromOrigin + m.FromMembers; m.Name != "may-4" && got > size*9/10 {
			t.Errorf("%s tải lại %d byte, mong đợi chỉ phần còn thiếu", m.Name, got)
		}
	}
}

// Người gửi tắt khi nhóm còn đang chờ đủ người.
func TestSwarmReopenBeforeStart(t *testing.T) {
	seekFast(t)
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 2<<20)
	relay := startTestRelay(t, "")
	first := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 2})
	m := first.join("may-1")
	waitFor(t, "máy 1 vào nhóm", says(m, "Mã kiểm tra dữ liệu"))
	first.crash()
	waitFor(t, "máy 1 chờ mở lại", says(m, "Đang chờ nhóm được mở lại"))
	second := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 2, Code: first.origin.Code()})
	other := second.join("may-2")
	second.waitOrigin()
	first.waitMembers(m, other)
	checkFiles(t, treeOf(t, dir), m, other)
}

// Người mở lại dùng nhầm file: các máy từ chối, giữ phần đã tải, và vẫn theo người mở
// lại đúng sau đó.
func TestSwarmReopenWithOtherData(t *testing.T) {
	seekFast(t)
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 8<<20)
	want := treeOf(t, dir)
	wrong, _ := writeRandomFile(t, t.TempDir(), "phim.bin", 8<<20)
	relay := startTestRelay(t, "")
	first := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 2, ThrottleUpload: "2M"})
	members := []*labMember{first.join("may-1"), first.join("may-2")}
	waitFor(t, "tải được một phần", func() bool { return chunksOnDisk(members[0]) >= 8 })
	first.crash()

	bad := newSwarmLabAt(t, relay, OriginConfig{FilePath: wrong, Expect: 100, Code: first.origin.Code()})
	for _, m := range members {
		waitFor(t, m.name+" từ chối", says(m, "nội dung khác với dữ liệu ban đầu"))
	}
	waitFor(t, "người mở nhầm được báo lý do", func() bool { return strings.Contains(bad.screen.String(), reasonOtherData) })
	bad.crash()

	good := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 2, Code: first.origin.Code()})
	good.waitOrigin()
	first.waitMembers(members...)
	checkFiles(t, want, members...)
}

// Mỗi nhóm chỉ có một người gửi: không mở lại được nhóm đang chạy, và nhiều người mở
// lại cùng lúc thì đúng một người được.
func TestOnlyOneOriginPerGroup(t *testing.T) {
	relay := startTestRelay(t, "")
	path, _ := writeRandomFile(t, t.TempDir(), "phim.bin", 1<<20)
	lab := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 1})
	reopen := func(ctx context.Context) error {
		o, err := NewOrigin(OriginConfig{RelayAddress: relay, FilePath: path, Mode: modeSwarm, Expect: 1, Code: lab.origin.Code(), Out: io.Discard})
		if err != nil {
			return err
		}
		_, err = o.Run(ctx)
		return err
	}
	for range 2 { // người hỏi trước đi rồi thì người gửi vẫn phải giữ chỗ
		if err := reopen(lab.ctx); !errors.Is(err, errGroupTaken) {
			t.Fatalf("mở lại nhóm đang có người gửi: %v", err)
		}
		time.Sleep(1500 * time.Millisecond)
	}
	lab.crash()

	for round := range 3 {
		ctx, cancel := context.WithCancel(lab.ctx)
		results := make(chan error, 2)
		for range 2 {
			go func() { results <- reopen(ctx) }()
		}
		if err := <-results; !errors.Is(err, errGroupTaken) {
			t.Errorf("lượt %d: người thua nhận %v", round, err)
		}
		select {
		case err := <-results:
			t.Errorf("lượt %d: cả hai đều dừng: %v", round, err)
		case <-time.After(claimWait + 500*time.Millisecond):
			cancel()
			<-results
		}
		cancel()
		time.Sleep(1200 * time.Millisecond) // relay nhận ra room đã trống
	}
}

func TestReuseCodeNeedsSwarm(t *testing.T) {
	path, _ := writeRandomFile(t, t.TempDir(), "phim.bin", 1000)
	for _, c := range []struct{ mode, code string }{{modeP2P, "acid-acorn-acre-acts"}, {modeSwarm, "chỉ-ba-từ"}} {
		if _, err := NewOrigin(OriginConfig{FilePath: path, Mode: c.mode, Code: c.code, Out: io.Discard}); err == nil {
			t.Errorf("chế độ %s nhận mã %q", c.mode, c.code)
		}
	}
}

// Máy người gửi tắt nguồn thì kết nối không bị đóng, chỉ im lặng.
func TestMemberNoticesSilentOrigin(t *testing.T) {
	saved := originSilenceLimit
	originSilenceLimit = time.Second
	t.Cleanup(func() { originSilenceLimit = saved })
	seekFast(t)
	relay := startTestRelay(t, "")
	path, _ := writeRandomFile(t, t.TempDir(), "phim.bin", 1000)
	template, err := NewOrigin(OriginConfig{FilePath: path, Mode: modeSwarm, Out: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	lab := &swarmLab{t: t, relay: relay, origin: template}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	lab.ctx = ctx
	joined := make(chan *controlConn, 1)
	go func() {
		ctl, err := waitForMember(ctx, relay, "", template.parsed, 1)
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = ctl.receive(5 * time.Second)
		_ = ctl.send(message.TypeGroupWelcome, welcomeMsg{
			MemberID: 1, FileName: "phim.bin", Size: 1000, SHA256: template.sha, Mode: modeSwarm, ProbeKey: strings.Repeat("ab", 32),
		})
		_ = ctl.send(message.TypeGroupHeartbeat, heartbeatMsg{})
		joined <- ctl
	}()
	time.Sleep(200 * time.Millisecond)
	m := lab.join("may-1")
	ctl := <-joined
	defer ctl.close()
	waitFor(t, "máy nhận biết người gửi đã mất", says(m, "Mất kết nối với người gửi"))
}

// Một máy bị đứt kết nối trong khi người gửi vẫn chạy: nó tự vào lại và nhận tiếp.
func TestSwarmMemberComesBack(t *testing.T) {
	seekFast(t)
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 12<<20)
	want := treeOf(t, dir)
	relay := startTestRelay(t, "")
	lab := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 2, ThrottleUpload: "1M"})
	flaky, proxy := startRelayProxy(t, relay)
	a := lab.join("may-1", func(cfg *MemberConfig) { cfg.RelayAddress = flaky })
	b := lab.join("may-2")
	waitFor(t, "tải được một phần", func() bool { return chunksOnDisk(a) >= 8 })
	proxy.cut()
	result := lab.waitOrigin()
	lab.waitMembers(a, b)
	checkFiles(t, want, a, b)
	if !strings.Contains(lab.screen.String(), "vừa nối lại sau khi bị đứt") {
		t.Error("người gửi không nhận ra máy cũ quay lại")
	}
	if len(result.Members) != 3 || result.Members[2].Status != statusDone {
		t.Errorf("kết quả: %+v", result.Members)
	}
}
