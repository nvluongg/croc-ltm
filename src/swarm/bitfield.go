package swarm

import (
	"errors"
	"math/bits"
	"slices"
)

// ErrInvalidBitfield: mảng bit nhận từ máy khác sai độ dài hoặc có bit thừa.
var ErrInvalidBitfield = errors.New("bitfield không hợp lệ")

// Bitfield ghi nhớ máy đang có những chunk nào: bit thứ i bằng 1 là có chunk i.
// Bit đầu tiên là bit cao nhất của byte đầu tiên.
//
// Không dùng được từ nhiều goroutine cùng lúc nếu không có khoá bên ngoài.
type Bitfield struct {
	n     int
	count int
	bits  []byte
}

// NewBitfield tạo mảng n bit, tất cả bằng 0.
func NewBitfield(n int) *Bitfield {
	return &Bitfield{n: n, bits: make([]byte, (n+7)/8)}
}

// ParseBitfield đọc mảng n bit do máy khác gửi tới.
func ParseBitfield(data []byte, n int) (*Bitfield, error) {
	if n < 0 || len(data) != (n+7)/8 {
		return nil, ErrInvalidBitfield
	}
	// Các bit thừa ở byte cuối phải bằng 0, nếu không số đếm sẽ sai.
	if extra := len(data)*8 - n; extra > 0 && data[len(data)-1]&(1<<extra-1) != 0 {
		return nil, ErrInvalidBitfield
	}
	b := &Bitfield{n: n, bits: slices.Clone(data)}
	for _, x := range b.bits {
		b.count += bits.OnesCount8(x)
	}
	return b, nil
}

func (b *Bitfield) valid(i int) bool { return i >= 0 && i < b.n }

func mask(i int) byte { return 0x80 >> (i % 8) }

// Has cho biết có chunk i không. i ngoài phạm vi thì trả về false.
func (b *Bitfield) Has(i int) bool { return b.valid(i) && b.bits[i/8]&mask(i) != 0 }

// Set đánh dấu đã có chunk i. Trả về true nếu trước đó chưa có.
func (b *Bitfield) Set(i int) bool {
	if !b.valid(i) || b.Has(i) {
		return false
	}
	b.bits[i/8] |= mask(i)
	b.count++
	return true
}

// Clear bỏ đánh dấu chunk i.
func (b *Bitfield) Clear(i int) {
	if b.Has(i) {
		b.bits[i/8] &^= mask(i)
		b.count--
	}
}

// Len là tổng số chunk, Count là số chunk đang có.
func (b *Bitfield) Len() int   { return b.n }
func (b *Bitfield) Count() int { return b.count }

// Full cho biết đã có đủ mọi chunk.
func (b *Bitfield) Full() bool { return b.count == b.n }

// Bytes trả về bản sao để gửi đi.
func (b *Bitfield) Bytes() []byte { return slices.Clone(b.bits) }

// Clone trả về bản sao độc lập.
func (b *Bitfield) Clone() *Bitfield {
	return &Bitfield{n: b.n, count: b.count, bits: slices.Clone(b.bits)}
}
