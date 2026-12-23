package group

// multicast.go: đo thử UDP multicast trong một mạng LAN (docsQ/03-ke-hoach.md, việc
// 10.5). Chỉ là công cụ ĐO, không dùng để gửi file.
//
// Câu hỏi cần trả lời: trên wifi, phát một lần cho mọi máy cùng nghe có nhanh hơn swarm
// không? Nhiều router phát multicast ở tốc độ rất thấp, và wifi không gửi lại gói
// multicast bị mất, nên phải đo mới biết.
//
// Máy phát gửi các gói đánh số ở vài tốc độ, mỗi tốc độ vài giây. Máy nghe đếm số gói
// nhận được. Gói không chứa thông tin gì của nhóm hay của máy.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	multicastMagic   = "crocMC01"
	multicastHeader  = len(multicastMagic) + 4 + 4 + 4 + 4 + 8 // lần đo, bước, số thứ tự, tổng số, tốc độ
	multicastPayload = 1400                                    // vừa một khung Ethernet 1500 byte
)

// MulticastConfig là thiết lập của một lần đo.
type MulticastConfig struct {
	Group   string        // địa chỉ multicast và cổng, ví dụ "239.255.77.77:9060"
	LocalIP string        // IP card mạng để phát và nghe ("" = card mạng thật đầu tiên)
	Rates   []int64       // phát: các tốc độ, byte/s
	Each    time.Duration // phát: thời gian cho mỗi tốc độ
	Out     io.Writer
}

// open mở socket trên đúng card mạng. Máy có nhiều card (VirtualBox, WSL) mà không chọn
// thì Windows có thể phát ra card ảo.
func (cfg MulticastConfig) open(listen bool) (*ipv4.PacketConn, *net.UDPAddr, error) {
	addr, err := net.ResolveUDPAddr("udp4", cfg.Group)
	if err != nil {
		return nil, nil, err
	}
	if !addr.IP.IsMulticast() {
		return nil, nil, fmt.Errorf("%s không phải địa chỉ multicast (224.0.0.0–239.255.255.255)", addr.IP)
	}
	local := cfg.LocalIP
	if local == "" {
		ips := lanIPs()
		if len(ips) == 0 {
			return nil, nil, errors.New("không thấy card mạng thật nào; chỉ rõ bằng --ip")
		}
		local = ips[0]
	}
	card, err := cardOf(local)
	if err != nil {
		return nil, nil, err
	}
	bind := &net.UDPAddr{IP: net.ParseIP(local)}
	if listen {
		bind = &net.UDPAddr{Port: addr.Port}
	}
	conn, err := net.ListenUDP("udp4", bind)
	if err != nil {
		return nil, nil, err
	}
	p := ipv4.NewPacketConn(conn)
	if listen {
		_ = conn.SetReadBuffer(4 << 20) // để không mất gói ngay tại máy nghe
		err = p.JoinGroup(card, addr)
	} else {
		err = errors.Join(p.SetMulticastInterface(card), p.SetMulticastTTL(1), p.SetMulticastLoopback(true))
	}
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	fmt.Fprintf(cfg.Out, "Card mạng %s (%s), multicast %s.\n", card.Name, local, addr)
	return p, addr, nil
}

// cardOf tìm card mạng có địa chỉ ip.
func cardOf(ip string) (*net.Interface, error) {
	cards, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, card := range cards {
		addrs, _ := card.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.String() == ip {
				return &card, nil
			}
		}
	}
	return nil, fmt.Errorf("không có card mạng nào mang địa chỉ %s", ip)
}

func mibPerSec(bytes int64) string { return fmt.Sprintf("%.1f MiB/s", float64(bytes)/(1<<20)) }

// ParseRates đọc danh sách tốc độ kiểu "1M,4M,500k".
func ParseRates(text string) ([]int64, error) {
	var rates []int64
	for part := range strings.SplitSeq(text, ",") {
		limiter, err := newLimiter(strings.TrimSpace(part))
		if err != nil || limiter == nil {
			return nil, fmt.Errorf("tốc độ %q không hợp lệ, ví dụ đúng: 1M,4M,10M", part)
		}
		rates = append(rates, limiterRate(limiter))
	}
	return rates, nil
}

// MulticastSend phát lần lượt từng tốc độ.
func MulticastSend(ctx context.Context, cfg MulticastConfig) error {
	conn, addr, err := cfg.open(false)
	if err != nil {
		return err
	}
	defer conn.Close()
	packet := make([]byte, multicastPayload)
	copy(packet, multicastMagic)
	binary.BigEndian.PutUint32(packet[8:], rand.Uint32())
	for step, rate := range cfg.Rates {
		total := int64(float64(rate) * cfg.Each.Seconds() / multicastPayload)
		if total < 1 {
			return fmt.Errorf("tốc độ %d byte/s quá thấp", rate)
		}
		binary.BigEndian.PutUint32(packet[12:], uint32(step))
		binary.BigEndian.PutUint32(packet[20:], uint32(total))
		binary.BigEndian.PutUint64(packet[24:], uint64(rate))
		start, failed := time.Now(), 0
		for sent := int64(0); sent < total; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Gửi bù tới đúng số gói phải có ở thời điểm này, rồi nghỉ một chút.
			due := min(total, int64(time.Since(start).Seconds()*float64(rate)/multicastPayload)+1)
			for ; sent < due; sent++ {
				binary.BigEndian.PutUint32(packet[16:], uint32(sent))
				if _, err := conn.WriteTo(packet, nil, addr); err != nil {
					failed++ // bộ đệm gửi đầy: coi như gói bị mất
				}
			}
			time.Sleep(2 * time.Millisecond)
		}
		took := time.Since(start).Seconds()
		fmt.Fprintf(cfg.Out, "Đã phát %d gói ở %s trong %.1f s (thật: %s, %d gói không gửi được).\n",
			total, mibPerSec(rate), took, mibPerSec(int64(float64(total*multicastPayload)/took)), failed)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil
}

// MulticastStep là kết quả nghe được ở một tốc độ.
type MulticastStep struct {
	Rate            int64
	Received, Total int
	Elapsed         time.Duration // từ gói đầu tới gói cuối nhận được
}

// Loss: tỉ lệ mất gói, 0 tới 1.
func (s MulticastStep) Loss() float64 { return 1 - float64(s.Received)/float64(s.Total) }

func (s MulticastStep) String() string {
	speed := "-"
	if s.Elapsed > 0 {
		speed = mibPerSec(int64(float64(s.Received*multicastPayload) / s.Elapsed.Seconds()))
	}
	return fmt.Sprintf("phát %s: nhận %d/%d gói, mất %.1f%%, nhận được %s", mibPerSec(s.Rate), s.Received, s.Total, 100*s.Loss(), speed)
}

// MulticastListen nghe cho tới khi máy phát ngừng quá idle, hoặc ctx bị huỷ.
func MulticastListen(ctx context.Context, cfg MulticastConfig, idle time.Duration) ([]MulticastStep, error) {
	conn, _, err := cfg.open(true)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	fmt.Fprintln(cfg.Out, "Đang nghe. Giờ chạy lệnh phát trên máy kia.")

	var steps []MulticastStep
	var seen []bool // số thứ tự đã nhận ở bước hiện tại, để không đếm gói lặp
	var run, step uint32
	var first time.Time
	buffer := make([]byte, 2048)
	finishStep := func() {
		if len(steps) > 0 {
			fmt.Fprintln(cfg.Out, steps[len(steps)-1])
		}
	}
	for {
		if len(steps) > 0 {
			_ = conn.SetReadDeadline(time.Now().Add(idle))
		}
		n, _, _, err := conn.ReadFrom(buffer)
		if err != nil {
			var timeout net.Error
			if ctx.Err() == nil && !(errors.As(err, &timeout) && timeout.Timeout()) {
				return steps, err
			}
			finishStep()
			return steps, ctx.Err()
		}
		packet := buffer[:n]
		if n < multicastHeader || string(packet[:len(multicastMagic)]) != multicastMagic {
			continue
		}
		id, at, seq, total := binary.BigEndian.Uint32(packet[8:]), binary.BigEndian.Uint32(packet[12:]), binary.BigEndian.Uint32(packet[16:]), binary.BigEndian.Uint32(packet[20:])
		if total > 10_000_000 || seq >= total || (len(steps) > 0 && id != run) {
			continue // gói hỏng, hoặc của một lần đo khác
		}
		if len(steps) == 0 || at != step {
			finishStep()
			run, step, first, seen = id, at, time.Now(), make([]bool, total)
			steps = append(steps, MulticastStep{Rate: int64(binary.BigEndian.Uint64(packet[24:])), Total: int(total)})
		}
		if int(seq) >= len(seen) || seen[seq] {
			continue
		}
		seen[seq] = true
		current := &steps[len(steps)-1]
		current.Received++
		current.Elapsed = time.Since(first)
	}
}
