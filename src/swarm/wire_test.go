package swarm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func testMaster(t *testing.T) []byte {
	t.Helper()
	master, err := NewMaster()
	if err != nil {
		t.Fatal(err)
	}
	return master
}

func TestPairKeys(t *testing.T) {
	master := testMaster(t)
	if !bytes.Equal(PairKey(master, 1, 2), PairKey(master, 2, 1)) {
		t.Error("hai chiều của một cặp phải cùng khoá")
	}
	seen := map[string]bool{}
	for _, pair := range [][2]int{{0, 1}, {0, 2}, {1, 2}, {1, 12}, {11, 2}} {
		key := PairKey(master, pair[0], pair[1])
		if len(key) != KeySize || seen[string(key)] {
			t.Errorf("khoá của cặp %v trùng hoặc sai độ dài", pair)
		}
		seen[string(key)] = true
	}
	if bytes.Equal(PairKey(master, 0, 1), PairKey(testMaster(t), 0, 1)) {
		t.Error("nhóm khác mà cùng khoá")
	}
}

func TestSessionKeysChangeEveryTime(t *testing.T) {
	pair := PairKey(testMaster(t), 1, 2)
	a, b := bytes.Repeat([]byte{1}, nonceSize), bytes.Repeat([]byte{2}, nonceSize)
	d1, l1, err1 := sessionKeys(pair, a, b, 1, 2)
	d2, l2, err2 := sessionKeys(pair, a, a, 1, 2)
	d3, _, err3 := sessionKeys(pair, a, b, 2, 1)
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(d1, l1) || bytes.Equal(d1, d2) || bytes.Equal(l1, l2) || bytes.Equal(d1, d3) {
		t.Error("khoá phiên bị trùng")
	}
}

// tcpPair trả về hai đầu của một kết nối TCP thật.
func tcpPair(t *testing.T) (a, b net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		accepted <- c
	}()
	if a, err = net.Dial("tcp", ln.Addr().String()); err != nil {
		t.Fatal(err)
	}
	b = <-accepted
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

// handshake bắt tay giữa máy 1 (nối tới) và máy 2 (đang nghe) trên hai đầu cho
// trước, mỗi bên một khoá.
func handshake(a, b net.Conn, keyA, keyB []byte) (sa, sb *secureConn, errA, errB error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		sb, _, errB = acceptHandshake(b, 2, func(id int) []byte {
			if id == 1 {
				return keyB
			}
			return nil
		}, handshakeTime)
		if errB != nil {
			b.Close()
		}
	}()
	sa, errA = dialHandshake(a, 1, 2, keyA, handshakeTime)
	if errA != nil {
		a.Close()
	}
	<-done
	return sa, sb, errA, errB
}

func TestSecureConnBothWays(t *testing.T) {
	a, b := tcpPair(t)
	key := PairKey(testMaster(t), 1, 2)
	sa, sb, errA, errB := handshake(a, b, key, key)
	if err := errors.Join(errA, errB); err != nil {
		t.Fatal(err)
	}
	for round := range 3 {
		for _, dir := range [][2]*secureConn{{sa, sb}, {sb, sa}} {
			if err := dir[0].send(frameHave, []byte{byte(round)}, []byte("xyz")); err != nil {
				t.Fatal(err)
			}
			kind, payload, err := dir[1].receive(time.Second)
			if err != nil || kind != frameHave || string(payload) != string([]byte{byte(round)})+"xyz" {
				t.Fatalf("nhận loại %d, %q, lỗi %v", kind, payload, err)
			}
		}
	}
}

func TestHandshakeRejectsWrongKeyAndUnknownPeer(t *testing.T) {
	master := testMaster(t)
	good := PairKey(master, 1, 2)
	for name, keys := range map[string][2][]byte{
		"khoá của nhóm khác": {PairKey(testMaster(t), 1, 2), good},
		"khoá của cặp khác":  {PairKey(master, 1, 3), good},
		"máy lạ":             {good, nil},
	} {
		a, b := tcpPair(t)
		if _, _, errA, errB := handshake(a, b, keys[0], keys[1]); errA == nil || errB == nil {
			t.Errorf("%s: lỗi hai phía là %v và %v, mong đợi cả hai đều lỗi", name, errA, errB)
		}
	}
}

func TestHandshakeRejectsWrongTarget(t *testing.T) {
	// Máy 1 tưởng đang nói chuyện với máy 3 nhưng địa chỉ đó là máy 2.
	a, b := tcpPair(t)
	key := PairKey(testMaster(t), 1, 3)
	go func() {
		if _, err := dialHandshake(a, 1, 3, key, handshakeTime); err != nil {
			a.Close()
		}
	}()
	if _, _, err := acceptHandshake(b, 2, func(int) []byte { return key }, handshakeTime); !errors.Is(err, errAuth) {
		t.Errorf("lỗi %v", err)
	}
}

// Dữ liệu rác, hoặc giao thức khác (ví dụ trình duyệt), không được làm treo.
func TestHandshakeRejectsGarbage(t *testing.T) {
	a, b := tcpPair(t)
	go func() {
		io.WriteString(a, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	}()
	started := time.Now()
	if _, _, err := acceptHandshake(b, 2, func(int) []byte { return make([]byte, KeySize) }, handshakeTime); err == nil {
		t.Error("nhận dữ liệu rác")
	}
	if time.Since(started) > time.Second {
		t.Error("chờ quá lâu")
	}
}

// relayFrames chép từng khung từ a sang b, cho phép sửa danh sách khung gửi đi.
// Giống một kẻ đứng giữa có toàn quyền trên đường truyền.
func relayFrames(from, to net.Conn, change func(index int, frame []byte) [][]byte) {
	for index := 0; ; index++ {
		header := make([]byte, 8)
		if _, err := io.ReadFull(from, header); err != nil {
			to.Close()
			return
		}
		body := make([]byte, binary.LittleEndian.Uint32(header[4:]))
		if _, err := io.ReadFull(from, body); err != nil {
			to.Close()
			return
		}
		for _, frame := range change(index, append(header, body...)) {
			if _, err := to.Write(frame); err != nil {
				return
			}
		}
	}
}

func TestSecureConnDetectsTampering(t *testing.T) {
	// Khung 0: lời chào chưa mã hoá. Khung 1: HELLO. Khung 2, 3: dữ liệu.
	var kept []byte
	for name, change := range map[string]func(index int, frame []byte) [][]byte{
		"sửa 1 bit": func(i int, f []byte) [][]byte {
			if i == 2 {
				f[len(f)-1] ^= 1
			}
			return [][]byte{f}
		},
		"phát lại": func(i int, f []byte) [][]byte {
			if i == 2 {
				return [][]byte{f, f}
			}
			return [][]byte{f}
		},
		"bỏ một khung": func(i int, f []byte) [][]byte {
			if i == 2 {
				return nil
			}
			return [][]byte{f}
		},
		"đổi thứ tự": func(i int, f []byte) [][]byte {
			switch i {
			case 2:
				kept = f
				return nil
			case 3:
				return [][]byte{f, kept}
			}
			return [][]byte{f}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, middleA := tcpPair(t)
			middleB, b := tcpPair(t)
			go relayFrames(middleA, middleB, change)
			go io.Copy(middleA, middleB)
			key := PairKey(testMaster(t), 1, 2)
			sa, sb, errA, errB := handshake(a, b, key, key)
			if err := errors.Join(errA, errB); err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{"một", "hai"} {
				if err := sa.send(frameHave, []byte(text)); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			for range 3 {
				if _, _, err = sb.receive(time.Second); err != nil {
					break
				}
			}
			if !errors.Is(err, errAuth) {
				t.Errorf("lỗi %v, mong đợi errAuth", err)
			}
		})
	}
}

// Khung phản chiếu lại đúng người gửi cũng phải bị từ chối: mỗi chiều một khoá.
func TestSecureConnRejectsReflection(t *testing.T) {
	a, b := tcpPair(t)
	key := PairKey(testMaster(t), 1, 2)
	sa, _, errA, errB := handshake(a, b, key, key)
	if err := errors.Join(errA, errB); err != nil {
		t.Fatal(err)
	}
	go io.Copy(b, b)
	if err := sa.send(frameHave, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sa.receive(time.Second); !errors.Is(err, errAuth) {
		t.Errorf("lỗi %v, mong đợi errAuth", err)
	}
}
