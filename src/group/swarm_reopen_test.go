package group

import (
	"strings"
	"testing"
	"time"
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
