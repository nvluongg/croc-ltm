package group

import (
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingRelay đặt một proxy trước relay để đếm số byte dữ liệu mà các máy gửi LÊN
// relay, tức số byte phải đi qua Internet.
func countingRelay(t *testing.T, relay string) (string, *atomic.Int64) {
	addr, proxy := startRelayProxy(t, relay)
	return addr, &proxy.sent
}

// relayProxy đứng trước relay. Quá limit kết nối thì nó từ chối.
type relayProxy struct {
	sent, accepted, limit atomic.Int64

	mu    sync.Mutex
	conns []net.Conn
}

// cut ngắt mọi kết nối đang có; kết nối mới vẫn được nhận.
func (p *relayProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range p.conns {
		conn.Close()
	}
	p.conns = nil
}

func startRelayProxy(t *testing.T, relay string) (string, *relayProxy) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	proxy := &relayProxy{}
	proxy.limit.Store(math.MaxInt64)
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			if proxy.accepted.Add(1) > proxy.limit.Load() {
				client.Close()
				continue
			}
			server, err := net.Dial("tcp", relay)
			if err != nil {
				client.Close()
				continue
			}
			proxy.mu.Lock()
			proxy.conns = append(proxy.conns, client, server)
			proxy.mu.Unlock()
			go func() {
				_, _ = io.Copy(server, io.TeeReader(client, countWriter{&proxy.sent}))
				server.Close()
				client.Close()
			}()
			go func() {
				_, _ = io.Copy(client, server)
				server.Close()
				client.Close()
			}()
		}
	}()
	return ln.Addr().String(), proxy
}

type countWriter struct{ n *atomic.Int64 }

func (w countWriter) Write(p []byte) (int, error) {
	w.n.Add(int64(len(p)))
	return len(p), nil
}

// separateNetworks: hai máy chỉ nối thẳng được khi tên có cùng phần trước dấu "-".
// Người gửi ở mạng originNet.
func separateNetworks(t *testing.T, originNet string) {
	net := func(name string) string {
		if name == "origin" {
			return originNet
		}
		return strings.SplitN(name, "-", 2)[0]
	}
	probeBlocked = func(from, to string) bool { return net(from) != net(to) }
	t.Cleanup(func() { probeBlocked = nil })
}

// Bốn người nhận ở bốn mạng khác nhau, không ai cùng mạng với người gửi. Người gửi
// chỉ phải upload khoảng một lần, vì các mạng tự chia chunk cho nhau.
func TestSwarmFourNetworksShare(t *testing.T) {
	const size = 12 << 20
	separateNetworks(t, "gui")
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", size)
	want := treeOf(t, dir)
	relay, relayed := countingRelay(t, startTestRelay(t, ""))
	lab := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: 4, ThrottleUpload: "4M"})
	members := []*labMember{lab.join("b-1"), lab.join("c-1"), lab.join("d-1"), lab.join("e-1")}
	result := lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	ratio := float64(result.OriginBytes) / size
	passes := float64(relayed.Load()) / size
	t.Logf("xong sau %.1f s, origin upload %.2f lần, qua relay %.2f lần", result.Total.Seconds(), ratio, passes)
	if ratio > 1.5 {
		t.Errorf("origin upload %.2f lần cỡ file", ratio)
	}
	if passes > 4.6 { // mỗi mạng nhận một bản là 4 lần
		t.Errorf("%.2f lần cỡ file đi qua relay", passes)
	}
	if result.Total > 7*time.Second { // origin gửi riêng cho từng mạng thì mất 11 s
		t.Errorf("mất %.1f s", result.Total.Seconds())
	}
}

// Hai mạng ngoài, mỗi mạng ba máy. Máy đại diện của một mạng tắt đột ngột giữa chừng.
func TestSwarmRepresentativeCrashes(t *testing.T) {
	const size = 12 << 20
	separateNetworks(t, "gui")
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", size)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 6, ThrottleUpload: "3M"})
	first := lab.join("b-1")
	waitScreen(t, lab.screen, "b-1", 10*time.Second) // vào trước để có ID nhỏ nhất
	rest := []*labMember{lab.join("b-2"), lab.join("b-3"), lab.join("c-1"), lab.join("c-2"), lab.join("c-3")}
	waitScreen(t, first.screen, "Bắt đầu trao đổi chunk", 20*time.Second)
	time.Sleep(1200 * time.Millisecond)
	first.stop()
	select {
	case <-first.done:
	case <-time.After(5 * time.Second):
		t.Fatal("máy đại diện không tắt")
	}
	if first.err == nil {
		t.Fatal("máy đại diện xong trước khi bị tắt, test không có ý nghĩa")
	}
	result := lab.waitOrigin()
	lab.waitMembers(rest...)
	checkFiles(t, want, rest...)
	t.Logf("xong sau %.1f s, origin upload %.2f lần", result.Total.Seconds(), float64(result.OriginBytes)/size)
}

// Relay hết lượt đúng lúc hai người nhận định gặp nhau: mỗi máy chỉ còn đường tới
// người gửi. Người gửi phải nhận ra và gửi đủ cho từng mạng.
func TestSwarmRelayRefusesMembers(t *testing.T) {
	saved := swarmNoLinkLimit
	swarmNoLinkLimit = 2 * time.Second
	t.Cleanup(func() { swarmNoLinkLimit = saved })
	const size = 8 << 20
	separateNetworks(t, "gui")
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", size)
	want := treeOf(t, dir)
	start := make(chan struct{}, 1)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, ThrottleUpload: "4M", Start: start})
	var members []*labMember
	for _, name := range []string{"b-1", "c-1", "d-1"} {
		relay, proxy := startRelayProxy(t, lab.relay)
		m := lab.join(name, func(cfg *MemberConfig) { cfg.RelayAddress = relay })
		waitScreen(t, m.screen, "Đã vào nhóm", 10*time.Second)
		members = append(members, m)
		proxy.limit.Store(proxy.accepted.Load() + 1) // chỉ còn một lượt: room với người gửi
	}
	start <- struct{}{} // bắt đầu khi mọi máy đã vào và đã bị giới hạn
	result := lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	ratio := float64(result.OriginBytes) / size
	t.Logf("xong sau %.1f s, origin upload %.2f lần", result.Total.Seconds(), ratio)
	if ratio < 2.9 {
		t.Errorf("origin chỉ upload %.2f lần: các máy vẫn gặp được nhau, test không có ý nghĩa", ratio)
	}
}

// Người gửi thoát sớm dù mỗi máy ở một mạng: máy chưa xong nối tới hai máy đã đủ dữ
// liệu qua relay.
func TestSwarmOriginLeavesAcrossNetworks(t *testing.T) {
	probeBlocked = func(from, to string) bool { return true } // mỗi máy một mạng
	t.Cleanup(func() { probeBlocked = nil })
	lab, members, want := startLate(t, 8<<20, "2M", OriginConfig{LeaveWhenSafe: true})
	if result := lab.waitOrigin(); !result.HandedOver {
		t.Fatalf("origin không thoát sớm: %+v", result)
	}
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
}

func waitScreen(t *testing.T, screen *lockedBuffer, text string, limit time.Duration) {
	t.Helper()
	for deadline := time.Now().Add(limit); !strings.Contains(screen.String(), text); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("chờ %v mà màn hình không có %q", limit, text)
		}
	}
}

func TestRelayPlan(t *testing.T) {
	for _, c := range []struct {
		name     string
		clusters [][]int
		toOrigin []([2]int)
		between  []([2]int)
	}{
		{"một mạng", [][]int{{0, 1, 2}}, nil, nil},
		{"người gửi một mình, một mạng khác", [][]int{{0}, {1, 2, 3}}, [][2]int{{0, 1}, {0, 2}}, nil},
		{"hai mạng đều có người nhận", [][]int{{0, 1, 5}, {2, 3, 4}}, [][2]int{{0, 2}, {0, 3}}, [][2]int{{1, 2}}},
		{"mỗi người một mạng", [][]int{{0}, {1}, {2}, {3}}, [][2]int{{0, 1}, {0, 2}, {0, 3}}, [][2]int{{1, 2}, {1, 3}, {2, 3}}},
	} {
		plan := relayPlan(c.clusters)
		if !slices.Equal(plan.toOrigin, c.toOrigin) || !slices.Equal(plan.between, c.between) {
			t.Errorf("%s: origin %v, giữa các cụm %v; mong đợi %v, %v", c.name, plan.toOrigin, plan.between, c.toOrigin, c.between)
		}
	}
	// Nhiều mạng: mỗi máy chỉ gặp vài máy khác, nhưng mọi mạng vẫn thông với nhau.
	for count := 2; count <= 30; count++ {
		clusters := [][]int{{0}}
		for id := 1; id <= count; id++ {
			clusters = append(clusters, []int{id})
		}
		degree, next := map[int]int{}, map[int][]int{}
		for _, pair := range relayPlan(clusters).between {
			if pair[0] >= pair[1] {
				t.Fatalf("%d mạng: cặp %v không đúng thứ tự", count, pair)
			}
			degree[pair[0]]++
			degree[pair[1]]++
			next[pair[0]] = append(next[pair[0]], pair[1])
			next[pair[1]] = append(next[pair[1]], pair[0])
		}
		seen, queue := map[int]bool{1: true}, []int{1}
		for len(queue) > 0 {
			for _, id := range next[queue[0]] {
				if !seen[id] {
					seen[id] = true
					queue = append(queue, id)
				}
			}
			queue = queue[1:]
		}
		if len(seen) != count {
			t.Errorf("%d mạng: chỉ %d mạng thông với nhau", count, len(seen))
		}
		for id, n := range degree {
			if n > 4 {
				t.Errorf("%d mạng: máy %d phải gặp %d máy khác qua relay", count, id, n)
			}
		}
	}
}

// TestPerfNetworks đo nhóm có người nhận ở nhiều mạng, với relay thật chạy trong tiến
// trình test (docsQ/minh-chung/nhieu-mang.csv). Chỉ chạy khi có SWARM_PERF=1; thêm
// SWARM_CASE để chỉ đo một ca.
func TestPerfNetworks(t *testing.T) {
	if os.Getenv("SWARM_PERF") == "" {
		t.Skip("đặt SWARM_PERF=1 để đo")
	}
	const size = 20 << 20
	for _, c := range []struct{ name, originNet, members string }{
		{"4 mạng, mỗi mạng 1 máy", "gui", "b-1 c-1 d-1 e-1"},
		{"2 mạng, mỗi mạng 3 máy", "gui", "b-1 b-2 b-3 c-1 c-2 c-3"},
		{"2 máy cùng LAN người gửi, 3 máy mạng khác", "a", "a-1 a-2 b-1 b-2 b-3"},
		{"10 mạng, mỗi mạng 1 máy", "gui", "b-1 c-1 d-1 e-1 f-1 g-1 h-1 i-1 j-1 k-1"},
	} {
		if only := os.Getenv("SWARM_CASE"); only != "" && only != c.name {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			separateNetworks(t, c.originNet)
			dir := t.TempDir()
			path, _ := writeRandomFile(t, dir, "phim.bin", size)
			want := treeOf(t, dir)
			relay, relayed := countingRelay(t, startTestRelay(t, ""))
			names := strings.Fields(c.members)
			lab := newSwarmLabAt(t, relay, OriginConfig{FilePath: path, Expect: len(names), ThrottleUpload: "4M"})
			var members []*labMember
			for _, name := range names {
				members = append(members, lab.join(name))
			}
			result := lab.waitOrigin()
			lab.waitMembers(members...)
			checkFiles(t, want, members...)
			fmt.Printf("%q,%.1f,%.2f,%.2f\n", c.name, result.Total.Seconds(), float64(result.OriginBytes)/size, float64(relayed.Load())/size)
		})
	}
}
