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
