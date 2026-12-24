package group

// origin_print.go: mọi thứ origin in ra màn hình.

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/schollz/croc/v11/src/models"
)

func (o *Origin) printf(format string, args ...any) {
	fmt.Fprintf(o.out, "%s  %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
}

// sourceName: tên hiển thị của một nguồn: "origin" hoặc "#2 may-2".
func (o *Origin) sourceName(id int) string {
	if id == originID {
		return "origin"
	}
	if m := o.members[id]; m != nil {
		return fmt.Sprintf("#%d %s", m.id, m.name)
	}
	return fmt.Sprintf("#%d", id)
}

func (o *Origin) printHeader() {
	exe := o.cfg.ExeName
	if exe == "" {
		exe = "croc"
	}
	mode := o.cfg.Mode
	if mode == modeP2P {
		mode = fmt.Sprintf("p2p (mỗi nguồn gửi tối đa %d lượt cùng lúc)", o.cfg.Slots)
	}
	fmt.Fprintf(o.out, "\ncroc group: người gửi gốc (origin)\n")
	if o.swarm != nil && !o.swarm.singleFile() {
		fmt.Fprintf(o.out, "  Thư mục: %s (%d file, %.1f MiB)\n", o.fileName, len(o.swarm.manifest.Files), float64(o.size)/(1<<20))
		fmt.Fprintf(o.out, "  Mã nội dung: %s\n", o.sha)
	} else {
		fmt.Fprintf(o.out, "  File:    %s (%.1f MiB)\n", o.fileName, float64(o.size)/(1<<20))
		fmt.Fprintf(o.out, "  SHA-256: %s\n", o.sha)
	}
	if o.swarm != nil {
		mode = fmt.Sprintf("swarm (%d chunk, mỗi chunk %d KiB; ai có chunk nào thì gửi chunk đó)",
			o.swarm.manifest.ChunkCount(), o.swarm.manifest.ChunkSize>>10)
		if o.swarm.skipped > 0 {
			fmt.Fprintf(o.out, "  Bỏ qua %d mục không phải file thường (symlink...).\n", o.swarm.skipped)
		}
	}
	if o.swarm != nil {
		fmt.Fprintf(o.out, "  Mã kiểm tra dữ liệu: %s (máy nào cũng phải thấy đúng mã này)\n", dataCode(o.swarm.manifest))
	}
	fmt.Fprintf(o.out, "  Chế độ:  %s\n", mode)
	o.printThrottle()
	fmt.Fprintf(o.out, "  Relay:   %s\n", o.cfg.RelayAddress)
	if o.log != nil {
		run := "./" + exe
		if runtime.GOOS == "windows" {
			run = ".\\" + exe
		}
		fmt.Fprintf(o.out, "  Log:     %s (xem bảng: %s group report %s)\n", o.log.path, run, o.cfg.LogDir)
	}
	if o.uiURL != "" {
		fmt.Fprintf(o.out, "  Trang theo dõi (chỉ mở được trên máy này): %s\n", o.uiURL)
	}
	fmt.Fprintln(o.out)
	fmt.Fprintf(o.out, "Mã nhóm:  %s\n\n", o.code)
	if o.cfg.Code != "" {
		fmt.Fprintf(o.out, "Mở lại nhóm bằng mã cũ: máy nào còn đang chạy sẽ tự nối lại, thường trong 15 s\n")
		fmt.Fprintf(o.out, "(relay công cộng: có thể tới khoảng 1 phút).\n")
		fmt.Fprintf(o.out, "Máy đã thoát thì chạy lại như dưới đây, cùng thư mục nhận, và chỉ tải phần còn thiếu.\n\n")
	}
	fmt.Fprintf(o.out, "Trên mỗi máy thành viên dùng Windows, chạy trong PowerShell:\n")
	if o.cfg.RelayAddress != models.DEFAULT_RELAY {
		fmt.Fprintf(o.out, "  $env:CROC_RELAY = \"%s\"\n", o.cfg.RelayAddress)
	}
	fmt.Fprintf(o.out, "  $env:CROC_SECRET = \"%s\"\n", o.code)
	fmt.Fprintf(o.out, "  .\\%s group join\n", exe)
	// Cùng lệnh đó cho máy Linux/macOS. Tên file bản Linux thường không có ".exe".
	unixExe := exe
	if ext := filepath.Ext(exe); strings.EqualFold(ext, ".exe") {
		unixExe = strings.TrimSuffix(exe, ext)
	}
	fmt.Fprintf(o.out, "Trên máy thành viên dùng Linux/macOS, chạy trong terminal (bash):\n")
	if o.cfg.RelayAddress != models.DEFAULT_RELAY {
		fmt.Fprintf(o.out, "  export CROC_RELAY=\"%s\"\n", o.cfg.RelayAddress)
	}
	fmt.Fprintf(o.out, "  export CROC_SECRET=\"%s\"\n", o.code)
	fmt.Fprintf(o.out, "  ./%s group join    # thay %s bằng tên file croc trên máy đó\n", unixExe, unixExe)
	if o.cfg.RelayPassword != models.DEFAULT_PASSPHRASE {
		fmt.Fprintf(o.out, "(Relay có mật khẩu riêng: mỗi máy đặt thêm biến CROC_PASS, cách đặt giống CROC_RELAY. Mật khẩu không được in ra đây.)\n")
	}
	fmt.Fprintln(o.out)
	if o.cfg.Expect > 0 {
		fmt.Fprintf(o.out, "Đang chờ thành viên: đủ %d người sẽ tự bắt đầu; nhấn Enter để bắt đầu sớm.\n\n", o.cfg.Expect)
	} else {
		fmt.Fprintf(o.out, "Đang chờ thành viên: nhấn Enter để bắt đầu gửi.\n\n")
	}
}

// printThrottle in dòng giới hạn tốc độ, nói rõ giới hạn áp cho những máy nào.
func (o *Origin) printThrottle() {
	limit := o.cfg.ThrottleUpload
	switch {
	case limit == "":
		return
	case o.cfg.Mode != modeP2P && o.cfg.Mode != modeSwarm:
		fmt.Fprintf(o.out, "  Giới hạn gửi: %s/s cho origin, dùng chung cho mọi lượt origin gửi (chế độ %s: chỉ origin gửi).\n",
			limit, o.cfg.Mode)
	case o.memberThrottle() != "":
		fmt.Fprintf(o.out, "  Giới hạn gửi: %s/s cho MỖI MÁY: origin VÀ mọi thành viên khi gửi tiếp (--throttle-scope all).\n", limit)
		fmt.Fprintf(o.out, "                Mỗi máy dùng chung giới hạn của nó cho mọi lượt nó gửi cùng lúc.\n")
	default:
		fmt.Fprintf(o.out, "  Giới hạn gửi: %s/s CHỈ cho origin (--throttle-scope origin); thành viên gửi tiếp không bị giới hạn.\n", limit)
	}
}

func (o *Origin) printSummary(r *OriginResult) {
	if r.HandedOver {
		var left []string
		for _, m := range r.Members {
			if m.Status == statusReceiving {
				left = append(left, fmt.Sprintf("#%d %s", m.ID, m.Name))
			}
		}
		fmt.Fprintf(o.out, "\n=== Người gửi thoát an toàn sau %.1f s. Đang nhận tiếp từ các thành viên khác: %s ===\n", r.Total.Seconds(), strings.Join(left, ", "))
	} else {
		fmt.Fprintf(o.out, "\n=== Hoàn tất sau %.1f s (chế độ %s) ===\n", r.Total.Seconds(), o.cfg.Mode)
	}
	if o.swarm != nil {
		o.printSwarmSummary(r)
		return
	}
	members := append([]MemberSummary(nil), r.Members...)
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
	w := tabwriter.NewWriter(o.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "#\tThành viên\tCụm\tKết quả\tXong lúc (s)\tNhận từ\tĐường\tSố lần thử\tGửi tiếp xong\tGửi tiếp hỏng")
	var banned []string
	memberFailed := 0
	for _, m := range members {
		elapsed, from, route := "-", "-", "-"
		if m.Status == statusDone {
			elapsed = fmt.Sprintf("%.1f", m.Elapsed.Seconds())
			from, route = m.From, m.Route
		}
		status := m.Status
		if m.Banned {
			status += " (bị cấm gửi)"
			banned = append(banned, fmt.Sprintf("#%d %s", m.ID, m.Name))
		}
		cluster := m.Cluster
		if cluster == "" {
			cluster = "-"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%d\n",
			m.ID, m.Name, cluster, status, elapsed, from, route, m.Attempts, m.Sent, m.SendFailed)
		memberFailed += m.SendFailed
	}
	w.Flush()
	sizeMiB := float64(o.size) / (1 << 20)
	fmt.Fprintf(o.out, "Origin gửi xong %d lượt (%.1f MiB), hỏng %d lượt. Thành viên gửi tiếp xong %d lượt (%.1f MiB), hỏng %d lượt.\n",
		r.OriginSent, float64(r.OriginSent)*sizeMiB, r.OriginFailed, r.MemberSent, float64(r.MemberSent)*sizeMiB, memberFailed)
	fmt.Fprintf(o.out, "Origin gửi cùng lúc nhiều nhất %d lượt.\n", r.MaxConcurrent)
	if r.OriginFailed+memberFailed > 0 {
		fmt.Fprintf(o.out, "Lượt hỏng: lý do từng lượt ở các dòng [!] phía trên. Người nhận của lượt hỏng được giao lại, nên \"Số lần thử\" > 1.\n")
	}
	if len(banned) > 0 {
		fmt.Fprintf(o.out, "Nguồn bị cấm vì gửi file sai: %s (lượt gửi sai được tính vào cột \"Gửi tiếp hỏng\").\n", strings.Join(banned, ", "))
	}
	fmt.Fprintf(o.out, "Cụm: A là cụm của origin. Đường \"lan\" = bên nhận nối thẳng tới bên gửi; \"relay\" = đi qua relay chung.\n")
}

// printSwarmProgress in một dòng tiến độ của các máy chưa xong.
func (o *Origin) printSwarmProgress() {
	total := o.swarm.manifest.ChunkCount()
	var parts []string
	for _, id := range o.order {
		if m := o.members[id]; m.online && m.status == statusReceiving && total > 0 {
			parts = append(parts, fmt.Sprintf("#%d %s %d%%", m.id, m.name, 100*m.swarm.progress.Have/total))
		}
	}
	if len(parts) > 0 {
		o.printf("[…] Origin đã upload %s (%.2f lần cỡ dữ liệu). Còn: %s", mibText(o.swarm.uploaded()), o.swarmUploadRatio(o.swarm.uploaded()), strings.Join(parts, ", "))
	}
}

func (o *Origin) swarmUploadRatio(bytes int64) float64 {
	return float64(bytes) / float64(max(o.size, 1))
}

func (o *Origin) printSwarmSummary(r *OriginResult) {
	w := tabwriter.NewWriter(o.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "#\tThành viên\tCụm\tKết quả\tXong lúc (s)\tTừ origin\tTừ thành viên khác\tĐã gửi đi\tBị báo gửi sai")
	var members int64
	for _, m := range r.Members {
		elapsed := "-"
		if m.Status == statusDone {
			elapsed = fmt.Sprintf("%.1f", m.Elapsed.Seconds())
		}
		status := m.Status
		if m.Banned {
			status += " (bị cấm)"
		}
		members += m.Uploaded
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\n", m.ID, m.Name, orDash(m.Cluster), status, elapsed,
			mibText(m.FromOrigin), mibText(m.FromMembers), mibText(m.Uploaded), m.SendFailed)
	}
	w.Flush()
	fmt.Fprintf(o.out, "Origin upload %s (%.2f lần cỡ dữ liệu). Các thành viên upload %s.\n",
		mibText(r.OriginBytes), o.swarmUploadRatio(r.OriginBytes), mibText(members))
	fmt.Fprintf(o.out, "Cụm: A là cụm của origin. Máy ở cụm khác nhận chunk qua relay chung.\n")
}
