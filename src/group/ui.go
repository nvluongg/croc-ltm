package group

// ui.go: trang web theo dõi (`croc group send --mode swarm --ui`) và phát lại
// (`croc group report --replay`), xem docsQ/03-ke-hoach.md, Phase 11.
//
// Trang chỉ đọc đúng một thứ: các dòng log JSONL của origin (eventlog.go). Khi chạy
// thật, mỗi dòng vừa ghi vào log cũng được đẩy xuống trình duyệt; khi phát lại, các
// dòng được đọc từ file. Nhờ vậy hai cách xem luôn giống nhau, và thứ gì không được
// phép có trong log (mã nhóm, khóa...) thì cũng không thể ra tới trang.
//
// Đẩy dữ liệu bằng Server-Sent Events: trình duyệt mở một kết nối HTTP rồi để yên,
// máy chủ ghi thêm vào đó mỗi khi có tin mới.

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"
)

//go:embed ui
var uiFiles embed.FS

const (
	// Cổng của trang: thử lần lượt, hết thì để hệ điều hành chọn.
	uiFirstPort = 9070
	uiLastPort  = 9079
	// uiCloseLimit: khi thoát, chờ trình duyệt nhận nốt các tin cuối tối đa chừng này.
	uiCloseLimit = time.Second
	// replayMaxWait: khi phát lại, đoạn không có gì xảy ra (chờ mọi người vào nhóm)
	// được rút ngắn còn chừng này.
	replayMaxWait = 2 * time.Second
)

// uiSource gọi send với từng loạt dòng log cho một trình duyệt, tới khi hết hoặc
// ctx bị hủy.
type uiSource func(ctx context.Context, send func(lines [][]byte) error) error

// uiFeed giữ mọi dòng log của lần chạy này. Mỗi trình duyệt tự đọc theo tốc độ của
// nó, nên trình duyệt chậm hay bị đóng không làm origin phải chờ. nil = không dùng.
type uiFeed struct {
	mu      sync.Mutex
	lines   [][]byte
	ended   bool
	changed chan struct{} // đóng rồi thay mới mỗi khi có thay đổi
}

func newUIFeed() *uiFeed { return &uiFeed{changed: make(chan struct{})} }

func (f *uiFeed) add(line []byte) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lines = append(f.lines, line)
	close(f.changed)
	f.changed = make(chan struct{})
}

func (f *uiFeed) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.ended {
		f.ended = true
		close(f.changed)
		f.changed = make(chan struct{})
	}
}

// follow gửi mọi dòng từ đầu, rồi các dòng mới. Mở trang giữa chừng, hay tải lại
// trang, vẫn thấy đủ.
func (f *uiFeed) follow(ctx context.Context, send func([][]byte) error) error {
	for next := 0; ; {
		f.mu.Lock()
		lines, ended, changed := f.lines[next:], f.ended, f.changed
		f.mu.Unlock()
		if len(lines) > 0 {
			if err := send(lines); err != nil {
				return err
			}
			next += len(lines)
			continue
		}
		if ended {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// uiServer là máy chủ HTTP của trang.
type uiServer struct {
	url  string
	http *http.Server
}

// startUI mở trang trên 127.0.0.1: máy khác trong mạng không vào được. mode là
// "live" hoặc "replay".
func startUI(mode string, source uiSource) (*uiServer, error) {
	var ln net.Listener
	var err error
	for port := uiFirstPort; port <= uiLastPort+1; port++ {
		if port > uiLastPort {
			port = 0
		}
		if ln, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil || port == 0 {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	s := &uiServer{url: "http://" + ln.Addr().String() + "/"}
	s.http = &http.Server{
		Handler:           uiHandler(ln.Addr().(*net.TCPAddr).Port, mode, source),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go s.http.Serve(ln) // lỗi duy nhất là máy chủ đã đóng
	return s, nil
}

// close chờ trình duyệt nhận nốt rồi đóng. Nguồn phải đã hết (uiFeed.end).
func (s *uiServer) close() {
	ctx, cancel := context.WithTimeout(context.Background(), uiCloseLimit)
	defer cancel()
	if s.http.Shutdown(ctx) != nil {
		s.http.Close()
	}
}

func uiHandler(port int, mode string, source uiSource) http.Handler {
	mux := http.NewServeMux()
	for path, file := range map[string][2]string{
		"/{$}":    {"ui/index.html", "text/html; charset=utf-8"},
		"/ui.css": {"ui/ui.css", "text/css; charset=utf-8"},
		"/ui.js":  {"ui/ui.js", "text/javascript; charset=utf-8"},
	} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			// Tự ghi kiểu file: trên Windows, Go tra kiểu trong registry và có máy trả
			// về text/plain cho .js, khi đó trình duyệt không chịu chạy.
			w.Header().Set("Content-Type", file[1])
			http.ServeFileFS(w, r, uiFiles, file[0])
		})
	}
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) { serveEvents(w, r, mode, source) })
	hosts := []string{"127.0.0.1:" + strconv.Itoa(port), "localhost:" + strconv.Itoa(port)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Một trang web lạ có thể trỏ tên miền của nó về 127.0.0.1 để đọc trộm trang
		// này (DNS rebinding). Khi đó Host là tên miền lạ.
		if !slices.Contains(hosts, r.Host) {
			http.Error(w, "chỉ mở được bằng địa chỉ 127.0.0.1", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "trang này chỉ để xem", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		// Chỉ chạy mã nhúng sẵn, không tải gì từ nơi khác, không cho trang khác nhúng.
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// serveEvents: mỗi dòng log là một tin "data:". Hai tin đặc biệt là "mode" (đầu
// tiên) và "end" (hết, đừng nối lại).
func serveEvents(w http.ResponseWriter, r *http.Request, mode string, source uiSource) {
	w.Header().Set("Content-Type", "text/event-stream")
	out := http.NewResponseController(w)
	fmt.Fprintf(w, "event: mode\ndata: %s\n\n", mode)
	if out.Flush() != nil {
		return
	}
	err := source(r.Context(), func(lines [][]byte) error {
		var b bytes.Buffer
		for _, line := range lines {
			fmt.Fprintf(&b, "data: %s\n\n", bytes.TrimSpace(line))
		}
		if _, err := w.Write(b.Bytes()); err != nil {
			return err
		}
		return out.Flush()
	})
	if err == nil {
		fmt.Fprint(w, "event: end\ndata:\n\n")
	}
}

// ---------------------------------------------------------------------------
// Phía origin
// ---------------------------------------------------------------------------

// openUI mở trang nếu có --ui, và trả về hàm để đóng. Lỗi thì chỉ cảnh báo: thiếu
// trang không được làm hỏng việc gửi.
func (o *Origin) openUI() func() {
	if !o.cfg.UI {
		return func() {}
	}
	feed := newUIFeed()
	server, err := startUI("live", feed.follow)
	if err != nil {
		o.printf("[!] Không mở được trang theo dõi: %v. Vẫn gửi bình thường.", err)
		return func() {}
	}
	o.ui, o.uiURL = feed, server.url
	return func() {
		feed.end()
		server.close()
	}
}

// swarmArrived ghi nhận các chunk member m kể là vừa nhận (swarmProgressMsg.Got), để
// ghi vào dòng log kế tiếp. Mỗi chunk chỉ tính một lần, nên member kể sai cũng không
// làm log phình ra được.
func (o *Origin) swarmArrived(m *memberState, got []int) {
	if m.swarm.arrived == nil {
		return // chưa được bắt đầu mà đã báo
	}
	for i := 0; i+1 < len(got); i += 2 {
		chunk, from := got[i], got[i+1]
		if known := from >= swarmHeld && from <= o.nextMemberID && from != m.id; known && m.swarm.arrived.Set(chunk) {
			o.swarm.got = append(o.swarm.got, m.id, chunk, from)
		}
	}
}

// swarmProgressLine: tiến độ của một member trong sự kiện swarm_progress.
type swarmProgressLine struct {
	ID        int   `json:"id"`
	Have      int   `json:"have"`
	Connected []int `json:"connected"`
	Relayed   []int `json:"relayed,omitempty"` // trong đó, nối qua relay
	Sent      int64 `json:"sent"`
}

// logSwarmProgress ghi tiến độ của mọi member đã bắt đầu, mỗi giây một dòng. "got" là
// các chunk vừa có, xếp thành từng bộ ba [máy nhận, chunk, máy gửi, ...].
func (o *Origin) logSwarmProgress() {
	lines := []swarmProgressLine{}
	for _, id := range o.order {
		if m := o.members[id]; m.swarm.started {
			p := m.swarm.progress
			lines = append(lines, swarmProgressLine{ID: id, Have: p.Have, Connected: p.Connected, Relayed: p.Relayed, Sent: p.Sent})
		}
	}
	got := o.swarm.got
	o.swarm.got = nil
	if got == nil {
		got = []int{}
	}
	o.logEvent(logSwarmProgress, map[string]any{"originBytes": o.swarm.uploaded(), "progress": lines, "got": got})
}

// ---------------------------------------------------------------------------
// Phát lại
// ---------------------------------------------------------------------------

// Replay chiếu lại một lần gửi từ file log, tới khi ctx bị hủy. Mỗi lần mở hoặc tải
// lại trang là chiếu lại từ đầu. speed: 1 = đúng tốc độ thật, 0.5 = chậm một nửa.
func Replay(ctx context.Context, out io.Writer, args []string, speed float64) error {
	if !(speed >= 0.05 && speed <= 100) {
		return errors.New("--speed phải từ 0.05 đến 100")
	}
	paths, err := findLogFiles(args)
	if err != nil {
		return err
	}
	path := paths[len(paths)-1] // tên file bắt đầu bằng thời gian: cuối cùng là mới nhất
	lines, err := readReplay(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	server, err := startUI("replay", replaySource(lines, speed))
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Phát lại %s\nMở trang này trong trình duyệt: %s\n", path, server.url)
	fmt.Fprintln(out, "Tải lại trang (F5) để xem lại từ đầu. Nhấn Ctrl+C để dừng.")
	<-ctx.Done()
	server.http.Close()
	return nil
}

// replayLine là một dòng log kèm lúc phải gửi, tính từ khi bắt đầu phát.
type replayLine struct {
	at   time.Duration
	text []byte
}

func readReplay(path string) ([]replayLine, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var lines []replayLine
	var last time.Time
	at, progress := time.Duration(0), false
	for scanner.Scan() {
		var head struct {
			T     time.Time `json:"t"`
			Event string    `json:"event"`
		}
		// Chương trình bị tắt đột ngột thì dòng cuối có thể bị cụt: bỏ qua.
		if json.Unmarshal(scanner.Bytes(), &head) != nil || head.Event == "" {
			continue
		}
		if len(lines) > 0 {
			at += min(max(head.T.Sub(last), 0), replayMaxWait)
		}
		last = head.T
		progress = progress || head.Event == logSwarmProgress
		lines = append(lines, replayLine{at, bytes.Clone(scanner.Bytes())})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !progress {
		return nil, errors.New("log này không có dữ liệu để phát lại (chỉ có ở chế độ swarm, từ bản có --ui)")
	}
	return lines, nil
}

func replaySource(lines []replayLine, speed float64) uiSource {
	return func(ctx context.Context, send func([][]byte) error) error {
		start := time.Now()
		for _, line := range lines {
			select {
			case <-time.After(time.Until(start.Add(time.Duration(float64(line.at) / speed)))):
			case <-ctx.Done():
				return ctx.Err()
			}
			if err := send([][]byte{line.text}); err != nil {
				return err
			}
		}
		return nil
	}
}
