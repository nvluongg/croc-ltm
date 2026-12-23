package swarm

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
)

// KeySize là độ dài mọi khoá trong package này (AES-256).
const KeySize = 32

const protocolName = "croc-swarm-v1"

// NewMaster sinh khoá gốc của nhóm. BÍ MẬT: chỉ origin giữ, không gửi cho ai.
func NewMaster() ([]byte, error) {
	key := make([]byte, KeySize)
	_, err := rand.Read(key)
	return key, err
}

// PairKey là khoá riêng của cặp máy a, b. Origin tính rồi gửi cho đúng hai máy
// đó qua kênh điều khiển đã mã hoá.
//
// Không dùng một khoá chung cho cả nhóm: khi đó máy A giả làm máy B được, gửi
// chunk sai và B bị cấm oan.
func PairKey(master []byte, a, b int) []byte {
	mac := hmac.New(sha256.New, master)
	fmt.Fprintf(mac, "%s|pair|%d|%d", protocolName, min(a, b), max(a, b))
	return mac.Sum(nil)
}

// sessionKeys tính hai khoá cho MỘT kết nối, mỗi chiều một khoá. Mỗi bên góp một
// số ngẫu nhiên (nonce), nên dữ liệu ghi lại từ kết nối cũ không dùng lại được.
func sessionKeys(pairKey, dialerNonce, listenerNonce []byte, dialer, listener int) (fromDialer, fromListener []byte, err error) {
	salt := append(append([]byte(nil), dialerNonce...), listenerNonce...)
	info := fmt.Sprintf("%s|session|%d|%d", protocolName, dialer, listener)
	both, err := hkdf.Key(sha256.New, pairKey, salt, info, 2*KeySize)
	if err != nil {
		return nil, nil, err
	}
	return both[:KeySize], both[KeySize:], nil
}
