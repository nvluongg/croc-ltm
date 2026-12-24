package group

// statusline.go: thanh tiến độ một dòng ở máy nhận (chế độ swarm). Chỉ dùng khi màn
// hình là terminal thật; khi đầu ra bị chuyển vào file thì vẫn in từng dòng như cũ.

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/schollz/croc/v11/src/swarm"
	"golang.org/x/term"
)

// speedWindow: tốc độ hiện ra là trung bình của chừng này thời gian gần nhất.
const speedWindow = 3 * time.Second

// statusLine là dòng cuối màn hình, được vẽ đè lên chính nó. nil = không dùng.
// Mọi hàm phải được gọi khi đang giữ member.printMu.
type statusLine struct {
	out   io.Writer
	width func() int // số cột của terminal
	drawn int        // số cột đang bị dòng này chiếm
}

// newStatusLine trả về nil nếu out không phải terminal.
func newStatusLine(out io.Writer) *statusLine {
	file, ok := out.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return nil
	}
	return &statusLine{out: out, width: func() int {
		width, _, err := term.GetSize(int(file.Fd()))
		if err != nil {
			return 80
		}
		return width
	}}
}

// clear xóa dòng để in chữ khác vào chỗ đó.
func (l *statusLine) clear() {
	if l != nil && l.drawn > 0 {
		fmt.Fprintf(l.out, "\r%s\r", strings.Repeat(" ", l.drawn))
		l.drawn = 0
	}
}

func (l *statusLine) draw(text string) {
	// Chừa cột cuối: chạm vào đó thì nhiều terminal tự xuống dòng.
	if runes, limit := []rune(text), max(l.width()-1, 0); len(runes) > limit {
		text = string(runes[:limit])
	}
	length := utf8.RuneCountInString(text)
	fmt.Fprintf(l.out, "\r%s%s", text, strings.Repeat(" ", max(l.drawn-length, 0)))
	l.drawn = max(l.drawn, length)
}

// speedMeter tính tốc độ từ tổng số byte đã nhận.
type speedMeter struct {
	samples []speedSample
}

type speedSample struct {
	at    time.Time
	bytes int64
}

// add ghi thêm một lần đo và trả về tốc độ (byte/s).
func (s *speedMeter) add(now time.Time, bytes int64) float64 {
	s.samples = append(s.samples, speedSample{now, bytes})
	for len(s.samples) > 2 && now.Sub(s.samples[1].at) >= speedWindow {
		s.samples = s.samples[1:]
	}
	first := s.samples[0]
	elapsed := now.Sub(first.at).Seconds()
	if elapsed <= 0 {
		return 0
	}
	return float64(bytes-first.bytes) / elapsed
}

// swarmStatusText: "[↓] ██████░░░░  62%  124/200 chunk  3.9 MiB/s  còn 5 s  nối 4 máy".
func swarmStatusText(stats swarm.Stats, size int64, speed float64) string {
	const cells = 20
	total := max(stats.Total, 1)
	full := cells * stats.Have / total
	text := fmt.Sprintf("[↓] %s%s %3d%%  %d/%d chunk  %.1f MiB/s", strings.Repeat("█", full), strings.Repeat("░", cells-full),
		100*stats.Have/total, stats.Have, stats.Total, speed/(1<<20))
	if speed > 0 {
		left := float64(size) * float64(stats.Total-stats.Have) / float64(total) / speed
		text += "  còn " + (time.Duration(left+1) * time.Second).String()
	}
	return text + fmt.Sprintf("  nối %d máy", len(stats.Connected))
}
