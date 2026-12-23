package swarm

import (
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// TestPerf đo tốc độ để làm minh chứng (docsQ/minh-chung/swarm-code.csv). Không
// chạy cùng test thường. PowerShell:
//
//	$env:SWARM_PERF = "1"; go test -run TestPerf -v ./src/swarm
//
// Mọi máy nằm trong cùng một tiến trình, nối nhau qua 127.0.0.1, có mã hoá thật.
// Không có relay, PAKE và croc group.
func TestPerf(t *testing.T) {
	if os.Getenv("SWARM_PERF") == "" {
		t.Skip("đặt SWARM_PERF=1 để đo")
	}
	run := func(members int, data []byte, limit rate.Limit) (seconds, uploaded float64) {
		g := newTestSwarm(t, []testFile{{"f.bin", data}}, members, func(id int, cfg *Config) {
			cfg.tune = tuning{}
			if limit > 0 {
				cfg.Limiter = rate.NewLimiter(limit, int(limit))
			}
		})
		var ids []int
		for id := 1; id <= members; id++ {
			ids = append(ids, id)
		}
		started := time.Now()
		g.connect()
		g.wait(ids...)
		seconds = time.Since(started).Seconds()
		for _, n := range g.nodes {
			n.Close()
		}
		return seconds, g.uploaded(0)
	}
	data := randomBytes(1, 20_000_000)
	fmt.Println("so_nguoi,gioi_han_MiBs,lan,giay,origin_upload_lan")
	for _, members := range []int{4, 10} {
		for rep := 1; rep <= 3; rep++ {
			seconds, uploaded := run(members, data, 4<<20)
			fmt.Printf("%d,4,%d,%.1f,%.2f\n", members, rep, seconds, uploaded)
		}
	}
	seconds, uploaded := run(1, randomBytes(1, 400_000_000), 0)
	fmt.Printf("# 1 người, 400 MB, không giới hạn: %.0f MB/s, origin %.2f lần\n", 400/seconds, uploaded)
}

// TestPerfUneven đo nhóm có máy upload yếu và nhóm mà mọi người nhận ở mạng khác
// nhau (docsQ/minh-chung/mang-yeu.csv). Chạy như TestPerf; thêm $env:SWARM_CASE =
// "2 máy yếu" để chỉ đo một ca.
func TestPerfUneven(t *testing.T) {
	if os.Getenv("SWARM_PERF") == "" {
		t.Skip("đặt SWARM_PERF=1 để đo")
	}
	const mib = 1 << 20
	data := randomBytes(1, 20*mib)
	for _, c := range []struct {
		name          string
		members, weak int
		speed         float64 // MiB/s của máy yếu; các máy khác và origin: 4 MiB/s
		apart         bool    // người nhận chỉ nối được origin
	}{
		{"đều nhau", 6, 0, 0, false},
		{"2 máy yếu", 6, 2, 0.25, false},
		{"3 máy yếu", 6, 3, 0.25, false},
		{"cả 6 máy 1 MiB/s", 6, 6, 1, false},
		{"1 máy gần như im lặng", 4, 1, 0.0625, false},
		{"4 mạng, chỉ nối được origin", 4, 0, 0, true},
	} {
		if only := os.Getenv("SWARM_CASE"); only != "" && only != c.name {
			continue
		}
		for rep := 1; rep <= 3; rep++ {
			g := newTestSwarm(t, []testFile{{"f.bin", data}}, c.members, func(id int, cfg *Config) {
				cfg.tune = tuning{}
				speed := 4.0
				if id >= 1 && id <= c.weak {
					speed = c.speed
				}
				cfg.Limiter = rate.NewLimiter(rate.Limit(speed*mib), max(int(speed*mib/4), 64<<10))
			})
			if c.apart {
				g.reach = func(from, to int) bool { return from == 0 || to == 0 }
				g.group = func(id int) int { return id }
			}
			var ids []int
			for id := 1; id <= c.members; id++ {
				ids = append(ids, id)
			}
			started := time.Now()
			g.connect()
			g.wait(ids...)
			fmt.Printf("%q,%d,%.1f,%.2f\n", c.name, rep, time.Since(started).Seconds(), g.uploaded(0))
			for _, n := range g.nodes {
				n.Close()
			}
		}
	}
}
