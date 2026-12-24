package group

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/swarm"
)

var uiURLPattern = regexp.MustCompile(`Trang theo dõi .*: (http://127\.0\.0\.1:\d+/)`)

// uiURLOf đợi origin in địa chỉ trang theo dõi ra màn hình.
func uiURLOf(t *testing.T, screen *lockedBuffer) string {
	t.Helper()
	url := ""
	waitFor(t, "origin in địa chỉ trang theo dõi", func() bool {
		if m := uiURLPattern.FindStringSubmatch(screen.String()); m != nil {
			url = m[1]
		}
		return url != ""
	})
	return url
}

// readEvents đọc /events như trình duyệt, tới khi máy chủ báo hết. Trả về mode, các
// dòng log, và nội dung thô.
func readEvents(ctx context.Context, url string) (mode string, lines []string, raw string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"events", nil)
	if err != nil {
		return "", nil, "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", nil, "", err
	}
	defer res.Body.Close()
	var all strings.Builder
	event := ""
	scanner := bufio.NewScanner(io.TeeReader(res.Body, &all))
	scanner.Buffer(nil, 4<<20)
	for scanner.Scan() {
		name, value, _ := strings.Cut(scanner.Text(), ":")
		value = strings.TrimPrefix(value, " ")
		switch {
		case name == "event" && value == "end":
			return mode, lines, all.String(), nil
		case name == "event":
			event = value
		case name == "data" && event == "mode":
			mode = value
		case name == "data":
			lines = append(lines, value)
		case name == "":
			event = ""
		}
	}
	return mode, lines, all.String(), errors.Join(errors.New("kết nối đứt trước tin end"), scanner.Err())
}

// Trang nhận đúng những dòng có trong log, kể đủ mỗi chunk một lần kèm máy gửi; trình
// duyệt bị đóng giữa chừng không ảnh hưởng việc gửi.
func TestUIShowsEveryChunk(t *testing.T) {
	probeBlocked = func(from, to string) bool { return strings.HasPrefix(from, "may-b") != strings.HasPrefix(to, "may-b") }
	t.Cleanup(func() { probeBlocked = nil })
	dir := t.TempDir()
	path, _ := writeRandomFile(t, dir, "phim.bin", 6<<20)
	want := treeOf(t, dir)
	lab := newSwarmLab(t, OriginConfig{FilePath: path, Expect: 3, ThrottleUpload: "4M", UI: true})
	url := uiURLOf(t, lab.screen)

	type page struct {
		mode  string
		lines []string
		err   error
	}
	pages := make(chan page, 1)
	go func() {
		mode, lines, _, err := readEvents(lab.ctx, url)
		pages <- page{mode, lines, err}
	}()
	members := []*labMember{lab.join("may-a1"), lab.join("may-b1"), lab.join("may-b2")}
	closing, closePage := context.WithTimeout(lab.ctx, time.Second)
	defer closePage()
	if _, _, _, err := readEvents(closing, url); err == nil {
		t.Error("trang đóng giữa chừng mà vẫn đọc được tới hết?")
	}

	result := lab.waitOrigin()
	lab.waitMembers(members...)
	checkFiles(t, want, members...)
	got := <-pages
	if got.err != nil || got.mode != "live" {
		t.Fatalf("trang: mode %q, lỗi %v", got.mode, got.err)
	}
	logData, err := os.ReadFile(result.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if logged := strings.Split(strings.TrimSpace(string(logData)), "\n"); strings.Join(logged, "\n") != strings.Join(got.lines, "\n") {
		t.Errorf("trang nhận %d dòng, log có %d dòng, hoặc nội dung khác nhau", len(got.lines), len(logged))
	}

	arrived, fromMembers, relayed := map[int]*swarm.Bitfield{}, 0, false
	for _, text := range got.lines {
		var line struct {
			Event    string
			Member   int
			Chunks   int
			Got      []int
			Progress []swarmProgressLine
		}
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatal(err)
		}
		if b := arrived[line.Member]; line.Event == logSwarmMemberDone && (b == nil || !b.Full()) {
			t.Errorf("máy %d được báo xong khi trang chưa có đủ chunk của nó", line.Member)
		}
		if line.Event == logGroupCreated && line.Chunks != 24 {
			t.Errorf("log ghi %d chunk", line.Chunks)
		}
		for _, p := range line.Progress {
			relayed = relayed || len(p.Relayed) > 0
		}
		for i := 0; i < len(line.Got); i += 3 {
			to, chunk, from := line.Got[i], line.Got[i+1], line.Got[i+2]
			if arrived[to] == nil {
				arrived[to] = swarm.NewBitfield(24)
			}
			if !arrived[to].Set(chunk) || from == to || from < 0 || from > 3 {
				t.Errorf("máy %d kể chunk %d từ máy %d: lặp lại hoặc không hợp lệ", to, chunk, from)
			}
			if from != originID {
				fromMembers++
			}
		}
	}
	for id := 1; id <= 3; id++ {
		if b := arrived[id]; b == nil || !b.Full() {
			t.Errorf("trang không có đủ chunk của máy %d", id)
		}
	}
	if fromMembers == 0 || !relayed {
		t.Errorf("chunk từ thành viên khác: %d; có đường qua relay: %v", fromMembers, relayed)
	}

	// Bảng `group report` vẫn đọc được log có dòng mới.
	if run, err := readRun(result.LogPath); err != nil || run.badLines != 0 || !run.finished {
		t.Errorf("group report đọc log: %+v, lỗi %v", run, err)
	}
	if _, err := http.Get(url); err == nil {
		t.Error("origin đã xong mà trang vẫn mở")
	}
}

func TestUIIsReadOnlyAndLocal(t *testing.T) {
	feed := newUIFeed()
	feed.end()
	server, err := startUI("live", feed.follow)
	if err != nil {
		t.Fatal(err)
	}
	defer server.close()
	if !strings.HasPrefix(server.url, "http://127.0.0.1:") {
		t.Fatalf("trang mở ở %s", server.url)
	}
	get := func(method, path, host string) (int, http.Header, string) {
		req, err := http.NewRequest(method, server.url+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header, string(body)
	}
	for path, kind := range map[string]string{"": "text/html", "ui.css": "text/css", "ui.js": "text/javascript", "events": "text/event-stream"} {
		code, header, body := get(http.MethodGet, path, "")
		if code != 200 || !strings.HasPrefix(header.Get("Content-Type"), kind) || header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("/%s: %d %v", path, code, header)
		}
		// Lúc demo có thể không có Internet: không được tải gì từ nơi khác.
		if regexp.MustCompile(`(src|href|url)\s*[=(]\s*["']?(https?:)?//`).MatchString(body) {
			t.Errorf("/%s tải thứ gì đó từ bên ngoài", path)
		}
	}
	for _, bad := range []struct {
		method, path, host string
		code               int
	}{
		{http.MethodPost, "", "", 405},
		{http.MethodDelete, "events", "", 405},
		{http.MethodGet, "events", "trang-la.example", 403},
		{http.MethodGet, "", "trang-la.example:9070", 403},
		{http.MethodGet, "../ui.go", "", 404},
		{http.MethodGet, "ui/", "", 404},
	} {
		if code, _, _ := get(bad.method, bad.path, bad.host); code != bad.code {
			t.Errorf("%s /%s (Host %q): %d, mong đợi %d", bad.method, bad.path, bad.host, code, bad.code)
		}
	}
	if _, err := NewOrigin(OriginConfig{Mode: modeP2P, UI: true}); err == nil || !strings.Contains(err.Error(), "--ui") {
		t.Errorf("--ui với p2p: %v", err)
	}
}

// Member kể sai (chunk không có, máy không có, kể hai lần, kể khi chưa bắt đầu) thì bỏ
// qua, không làm hỏng origin.
func TestSwarmArrivedIgnoresNonsense(t *testing.T) {
	o := &Origin{swarm: &originSwarm{}, nextMemberID: 2}
	m := &memberState{id: 1}
	o.swarmArrived(m, []int{0, 0})
	m.swarm.arrived = swarm.NewBitfield(4)
	o.swarmArrived(m, []int{0, 0, 0, 2, 1, 1, 2, 3, 3, -2, 4, 0, -1, 0, 3, swarmHeld, 2})
	if got := o.swarm.got; len(got) != 6 || got[1] != 0 || got[4] != 3 || got[5] != swarmHeld {
		t.Errorf("ghi nhận %v", got)
	}
}

func TestReplay(t *testing.T) {
	at := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	var log bytes.Buffer
	add := func(after time.Duration, event string) {
		at = at.Add(after)
		line, err := encodeEvent(at, event, nil)
		if err != nil {
			t.Fatal(err)
		}
		log.Write(line)
	}
	add(0, logGroupCreated)
	add(10*time.Minute, logGroupStarted) // chờ lâu: rút còn replayMaxWait
	add(500*time.Millisecond, logSwarmProgress)
	add(500*time.Millisecond, logGroupFinished)
	log.WriteString(`{"t":"2026-12-24T01:10:0`) // bị cụt

	path := filepath.Join(t.TempDir(), "log.jsonl")
	if err := os.WriteFile(path, log.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := readReplay(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []time.Duration{0, replayMaxWait, replayMaxWait + 500*time.Millisecond, replayMaxWait + time.Second} {
		if len(lines) != 4 || lines[i].at != want {
			t.Fatalf("dòng %d phát lúc %v, mong đợi %v (%d dòng)", i, lines[i].at, want, len(lines))
		}
	}

	// Phát nhanh gấp 10: đúng thứ tự, và mất khoảng 0,3 s.
	server, err := startUI("replay", replaySource(lines, 10))
	if err != nil {
		t.Fatal(err)
	}
	defer server.close()
	start := time.Now()
	mode, got, _, err := readEvents(t.Context(), server.url)
	if err != nil || mode != "replay" || len(got) != 4 || !strings.Contains(got[3], logGroupFinished) {
		t.Errorf("mode %q, %d dòng, lỗi %v", mode, len(got), err)
	}
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Errorf("phát xong sau %v, quá nhanh", took)
	}

	if err := os.WriteFile(path, []byte(`{"t":"2026-12-24T01:00:00Z","event":"group_created"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Replay(t.Context(), io.Discard, []string{path}, 1); err == nil || !strings.Contains(err.Error(), "không có dữ liệu để phát lại") {
		t.Errorf("log cũ: %v", err)
	}
	if err := Replay(t.Context(), io.Discard, []string{path}, 0); err == nil {
		t.Error("nhận --speed 0")
	}
}
