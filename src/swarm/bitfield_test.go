package swarm

import (
	"bytes"
	"errors"
	"testing"
)

func TestBitfield(t *testing.T) {
	b := NewBitfield(10)
	if !b.Set(0) || !b.Set(9) || b.Set(9) || b.Set(10) || b.Set(-1) {
		t.Fatal("Set trả về sai")
	}
	if !b.Has(0) || b.Has(1) || !b.Has(9) || b.Has(10) || b.Has(-1) {
		t.Fatal("Has trả về sai")
	}
	if b.Count() != 2 || b.Len() != 10 || b.Full() {
		t.Fatalf("Count %d, Len %d, Full %v", b.Count(), b.Len(), b.Full())
	}
	if got := b.Bytes(); !bytes.Equal(got, []byte{0x80, 0x40}) {
		t.Fatalf("Bytes = %x", got)
	}
	copied := b.Clone()
	b.Clear(0)
	b.Clear(0)
	if b.Count() != 1 || copied.Count() != 2 || !copied.Has(0) {
		t.Fatal("Clone không độc lập, hoặc Clear đếm sai")
	}
	for i := range 10 {
		b.Set(i)
	}
	if !b.Full() || !NewBitfield(0).Full() {
		t.Fatal("Full trả về sai")
	}
}

func TestParseBitfield(t *testing.T) {
	b, err := ParseBitfield([]byte{0x80, 0x40}, 10)
	if err != nil || b.Count() != 2 || !b.Has(9) {
		t.Fatalf("lỗi %v", err)
	}
	for _, test := range []struct {
		data []byte
		n    int
	}{
		{[]byte{0x80}, 10},       // thiếu byte
		{[]byte{0x80, 0, 0}, 10}, // thừa byte
		{[]byte{0x80, 0x20}, 10}, // bit thứ 10 không tồn tại
		{[]byte{0}, 0},
		{nil, -1},
	} {
		if _, err := ParseBitfield(test.data, test.n); !errors.Is(err, ErrInvalidBitfield) {
			t.Errorf("%x với %d bit: lỗi %v", test.data, test.n, err)
		}
	}
	if _, err := ParseBitfield(nil, 0); err != nil {
		t.Errorf("mảng rỗng: %v", err)
	}
}
