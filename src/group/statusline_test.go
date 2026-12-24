package group

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/swarm"
)

// terminalLines giả lập một terminal chỉ hiểu \r và \n.
func terminalLines(output string) []string {
	var lines []string
	for text := range strings.SplitSeq(output, "\n") {
		var cells []rune
		column := 0
		for _, r := range text {
			if r == '\r' {
				column = 0
				continue
			}
			if column < len(cells) {
				cells[column] = r
			} else {
				cells = append(cells, r)
			}
			column++
		}
		lines = append(lines, strings.TrimRight(string(cells), " "))
	}
	return lines
}

func TestStatusLineKeepsOtherLinesClean(t *testing.T) {
	var screen bytes.Buffer
	mem := &member{out: &screen, status: &statusLine{out: &screen, width: func() int { return 30 }}}
	mem.showStatus("[↓] ████░░  60%  còn 5s")
	mem.printf("có tin")
	mem.showStatus(strings.Repeat("dài ", 20))
	mem.showStatus("[↓] 90%")
	lines := terminalLines(screen.String())
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "  có tin") || lines[1] != "[↓] 90%" {
		t.Errorf("màn hình: %q", lines)
	}
	mem.showStatus("")
	if lines = terminalLines(screen.String()); lines[1] != "" {
		t.Errorf("thanh tiến độ chưa được xóa: %q", lines[1])
	}
	for part := range strings.SplitSeq(strings.ReplaceAll(screen.String(), "\n", "\r"), "\r") {
		if n := len([]rune(part)); n > 29 {
			t.Errorf("viết %d cột trên terminal 30 cột: %q", n, part)
		}
	}

	// Đầu ra không phải terminal (file, test): không có thanh, không có \r.
	screen.Reset()
	plain := &member{out: &screen, status: newStatusLine(&screen)}
	plain.showStatus("60%")
	plain.printf("có tin")
	if plain.status != nil || strings.Contains(screen.String(), "\r") {
		t.Errorf("đầu ra thường: %q", screen.String())
	}
}

func TestStatusText(t *testing.T) {
	var meter speedMeter
	start := time.Now()
	if speed := meter.add(start, 0); speed != 0 {
		t.Errorf("mới đo một lần mà tốc độ là %v", speed)
	}
	var speed float64
	for i := 1; i <= 10; i++ {
		bytes := int64(i) << 20
		if i > 5 { // chậm lại: chỉ các giây gần đây được tính
			bytes = 5<<20 + int64(i-5)<<19
		}
		speed = meter.add(start.Add(time.Duration(i)*time.Second), bytes)
	}
	if speed != 1<<19 {
		t.Errorf("tốc độ = %v byte/s, mong đợi %d", speed, 1<<19)
	}
	stats := swarm.Stats{Have: 12, Total: 20, Connected: []int{0, 2}}
	if got, want := swarmStatusText(stats, 5<<20, 1<<20), "[↓] ████████████░░░░░░░░  60%  12/20 chunk  1.0 MiB/s  còn 3s  nối 2 máy"; got != want {
		t.Errorf("%q\nmong đợi\n%q", got, want)
	}
	if got := swarmStatusText(swarm.Stats{}, 0, 0); strings.Contains(got, "còn") {
		t.Errorf("chưa có tốc độ mà đã đoán thời gian: %q", got)
	}
}
