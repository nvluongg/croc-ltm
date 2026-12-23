package group

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMulticastProbe(t *testing.T) {
	ips := lanIPs()
	if len(ips) == 0 {
		t.Skip("máy này không có card mạng thật để phát multicast")
	}
	rates, err := ParseRates("500k, 1M")
	if err != nil {
		t.Fatal(err)
	}
	free, err := net.ListenPacket("udp4", ":0") // mượn hệ điều hành một cổng đang trống
	if err != nil {
		t.Fatal(err)
	}
	port := free.LocalAddr().(*net.UDPAddr).Port
	free.Close()
	cfg := MulticastConfig{Group: fmt.Sprintf("239.255.77.77:%d", port), LocalIP: ips[0], Rates: rates, Each: 500 * time.Millisecond}
	listen, send := cfg, cfg
	listenOut, sendOut := &lockedBuffer{}, &lockedBuffer{}
	listen.Out, send.Out = listenOut, sendOut
	type result struct {
		steps []MulticastStep
		err   error
	}
	done := make(chan result, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	go func() {
		steps, err := MulticastListen(ctx, listen, 2*time.Second)
		done <- result{steps, err}
	}()
	waitScreen(t, listenOut, "Đang nghe", 5*time.Second)
	if err := MulticastSend(ctx, send); err != nil {
		t.Skipf("mạng của máy này không cho phát multicast: %v", err)
	}
	got := <-done
	if len(got.steps) == 0 {
		t.Skip("mạng của máy này không chuyển multicast (firewall chặn UDP?)")
	}
	if got.err != nil || len(got.steps) != 2 || got.steps[0].Rate != rates[0] || got.steps[1].Rate != rates[1] {
		t.Fatalf("%v %+v", got.err, got.steps)
	}
	for _, s := range got.steps {
		if s.Received < 1 || s.Received > s.Total {
			t.Errorf("nhận %d/%d gói", s.Received, s.Total)
		}
	}
	t.Logf("\n%s\n%s", sendOut, listenOut)
}

func TestMulticastRejectsBadInput(t *testing.T) {
	for _, bad := range []string{"", "1M,", "abc", "-1M"} {
		if rates, err := ParseRates(bad); err == nil {
			t.Errorf("ParseRates(%q) = %v", bad, rates)
		}
	}
	out := &bytes.Buffer{}
	err := MulticastSend(t.Context(), MulticastConfig{Group: "192.168.1.5:9060", Rates: []int64{1000}, Each: time.Second, Out: out})
	if err == nil || !strings.Contains(err.Error(), "không phải địa chỉ multicast") {
		t.Errorf("địa chỉ thường: %v", err)
	}
}
