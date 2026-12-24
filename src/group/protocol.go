package group

import (
	"encoding/json"
	"fmt"

	"github.com/schollz/croc/v11/src/message"
)

// protocolVersion là phiên bản giao thức của kênh điều khiển. Hai bên khác
// phiên bản thì từ chối nói chuyện, thay vì hiểu sai tin nhắn của nhau.
const protocolVersion = 2 // 2: thêm chế độ swarm

// Vai trong một lượt truyền.
const (
	roleSend = "send"
	roleRecv = "recv"
)

// Đường đi của dữ liệu trong một lượt (D8).
const (
	routeLAN   = "lan"   // bên nhận nối thẳng tới local relay của bên gửi (Options.IP)
	routeRelay = "relay" // đi qua relay chung như croc thường
)

// Lý do thất bại gửi trong group-failed (mục 6.2).
const (
	reasonCrocError    = "croc_error"
	reasonHashMismatch = "hash_mismatch"
	reasonSizeMismatch = "size_mismatch"
	reasonDeadline     = "deadline"
	reasonIOError      = "io_error"
	reasonOffline      = "offline"       // chỉ origin dùng nội bộ: member mất kết nối
	reasonOtherData    = "other_data"    // swarm: người mở lại nhóm có dữ liệu khác
	reasonSourceBanned = "source_banned" // chỉ origin dùng nội bộ: nguồn của lượt vừa bị cấm
)

// Nội dung (payload) của từng loại tin. Mỗi tin đi trên kênh điều khiển là một
// message.Message của croc; payload được đổi sang JSON và đặt trong trường Bytes.

// helloMsg: member → origin, ngay sau khi vào nhóm.
type helloMsg struct {
	Name       string   `json:"name"`                 // tên máy
	ObservedIP string   `json:"observedIP,omitempty"` // IP mà relay nhìn thấy (F8)
	RouteIP    string   `json:"routeIP,omitempty"`    // IP máy này dùng để tới relay
	LANIPs     []string `json:"lanIPs,omitempty"`     // IPv4 của các card mạng thật (netinfo.go)
	ProbePort  int      `json:"probePort,omitempty"`  // cổng probe của máy này (probe.go)
	SwarmPort  int      `json:"swarmPort,omitempty"`  // cổng nhận kết nối chunk (chế độ swarm)
	Again      bool     `json:"again,omitempty"`      // quay lại sau khi mất người gửi (reopen.go)
}

// welcomeMsg: origin → member. SHA-256 đi thẳng từ origin qua kênh mã hóa,
// nên máy chuyển tiếp (GĐ2) không làm giả được giá trị để so sánh.
type welcomeMsg struct {
	MemberID int `json:"memberID"`
	// Name: tên origin dùng cho member này. Khác tên member gửi trong hello khi
	// tên đó đã có máy khác dùng (origin thêm hậu tố -2, -3...).
	Name     string `json:"name,omitempty"`
	FileName string `json:"fileName"`
	// Folder: FileName là tên thư mục, và SHA256 là mã manifest (chế độ swarm).
	Folder bool   `json:"folder,omitempty"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Mode   string `json:"mode"`
	// Throttle: giới hạn tốc độ gửi (kiểu --throttleUpload) mà member dùng khi
	// gửi tiếp. Mặc định giống origin (--throttle-scope all), để kết quả đo của
	// các chế độ so sánh được; "" khi --throttle-scope origin.
	Throttle string `json:"throttle,omitempty"`
	// ProbeKey: khóa (hex) để ký câu trả lời probe (probe.go). BÍ MẬT: không in
	// ra, không ghi log; chỉ đi qua kênh điều khiển đã mã hóa.
	ProbeKey string `json:"probeKey"`
}

// probeTargetMsg: một máy cần thử nối tới.
type probeTargetMsg struct {
	ID   int      `json:"id"` // 0 = origin
	Name string   `json:"name"`
	IPs  []string `json:"ips"`
	Port int      `json:"port"`
}

// probeMsg: origin → member, "hãy thử nối thẳng tới các máy này".
type probeMsg struct {
	ProbeID int              `json:"probeID"`
	Targets []probeTargetMsg `json:"targets"`
}

// probeResult: kết quả thử một máy. IP khác rỗng = nối được và đúng máy đó.
type probeResult struct {
	ID    int    `json:"id"`
	IP    string `json:"ip,omitempty"`    // IP của máy đó mà máy này nối tới được
	RTTMs int64  `json:"rttMs,omitempty"` // thời gian khứ hồi
	Fail  string `json:"fail,omitempty"`  // lý do khi không nối được
}

// probeResultMsg: member → origin.
type probeResultMsg struct {
	ProbeID int           `json:"probeID"`
	Results []probeResult `json:"results"`
}

// assignMsg: origin → member, giao một lượt truyền.
//
// Trường Code là code croc của lượt này: BÍ MẬT. Không được in ra màn hình
// hay ghi vào log; chỉ truyền qua kênh điều khiển đã mã hóa.
type assignMsg struct {
	AssignmentID int    `json:"assignmentID"`
	Attempt      int    `json:"attempt"` // lần thử thứ mấy cho member nhận này (1, 2, ...)
	Role         string `json:"role"`
	PeerID       int    `json:"peerID"` // 0 = origin
	PeerName     string `json:"peerName"`
	Code         string `json:"code"`
	Route        string `json:"route"`
	SenderAddr   string `json:"senderAddr,omitempty"` // "IP:cổng" local relay của bên gửi khi Route = lan
	DeadlineMs   int64  `json:"deadlineMs"`           // thời gian tối đa của lượt (tính từ lúc nhận tin)
}

// readyMsg: member (bên gửi tiếp) → origin, khi croc của member đã vào relay.
// Origin chỉ báo bên nhận vào SAU tin này (tránh F5).
type readyMsg struct {
	AssignmentID   int    `json:"assignmentID"`
	LocalRelayPort string `json:"localRelayPort"`
}

// doneMsg: member (bên nhận) → origin, khi đã nhận đủ và SHA-256 khớp.
type doneMsg struct {
	AssignmentID int    `json:"assignmentID"`
	SHA256       string `json:"sha256"`
	Bytes        int64  `json:"bytes"`
	DurationMs   int64  `json:"durationMs"`
	Route        string `json:"route"`
	// WaitMs: bao lâu kể từ lúc bắt đầu nhận thì byte dữ liệu đầu tiên mới tới.
	// Giúp phân biệt "truyền chậm" với "đứng chờ rồi mới truyền".
	WaitMs int64 `json:"waitMs,omitempty"`
}

// failedMsg: member → origin, khi lượt truyền hỏng.
type failedMsg struct {
	AssignmentID int    `json:"assignmentID"`
	Reason       string `json:"reason"`
	Detail       string `json:"detail,omitempty"`
}

// cancelMsg: origin → member, hủy một lượt (quá hạn, bên kia rớt...).
type cancelMsg struct {
	AssignmentID int `json:"assignmentID"`
}

// heartbeatMsg: member → origin, mỗi 5 s, để origin biết member còn sống. Ở chế độ
// swarm origin cũng gửi tin này cho member.
type heartbeatMsg struct {
	Active []int `json:"active,omitempty"`
}

// finishedMsg: origin → mọi member, khi cả nhóm đã xong.
type finishedMsg struct {
	TotalMs int64 `json:"totalMs"`
}

// ---------------------------------------------------------------------------
// Chế độ swarm (docsQ/03-ke-hoach.md). Chunk đi thẳng giữa các máy qua
// src/swarm; kênh điều khiển chỉ chở các tin dưới đây.
// ---------------------------------------------------------------------------

// swarmManifestMsg: origin → member, ngay sau welcome. Manifest có thể lớn hơn
// giới hạn 1 MiB của một tin nên được chia thành nhiều phần.
type swarmManifestMsg struct {
	Part   int    `json:"part"`   // 0, 1, 2...
	Parts  int    `json:"parts"`  // tổng số phần
	SHA256 string `json:"sha256"` // của toàn bộ JSON sau khi ghép
	Data   []byte `json:"data"`
}

// swarmPeer: một máy khác mà member được trao đổi chunk cùng.
type swarmPeer struct {
	ID    int      `json:"id"` // 0 = origin
	Name  string   `json:"name"`
	Addrs []string `json:"addrs,omitempty"` // "IP:cổng" nối thẳng tới được
	Key   []byte   `json:"key"`             // khóa riêng của cặp máy này. BÍ MẬT
	Relay bool     `json:"relay,omitempty"` // không nối thẳng được: gặp nhau qua relay
}

// swarmPeersMsg: origin → member, danh sách máy mới nhất. Tin đầu tiên cũng là
// lệnh bắt đầu.
type swarmPeersMsg struct {
	Peers []swarmPeer `json:"peers"`
}

// swarmProgressMsg: member → origin, mỗi giây.
type swarmProgressMsg struct {
	Have        int   `json:"have"` // số chunk đã có
	Connected   []int `json:"connected,omitempty"`
	FromOrigin  int64 `json:"fromOrigin"`  // byte nhận đúng từ origin
	FromMembers int64 `json:"fromMembers"` // byte nhận đúng từ các member khác
	Sent        int64 `json:"sent"`        // byte đã gửi cho máy khác
	// Relayed: các máy trong Connected nối qua relay. Got: các chunk có được kể từ
	// tin trước, xếp thành từng cặp [chunk, nhận từ ai, chunk, nhận từ ai, ...];
	// "ai" là swarm.Held nếu chunk có sẵn từ lần tải trước. Cả hai chỉ để hiển thị
	// (ui.go). Bản cũ không gửi và bỏ qua hai trường này, nên không cần tăng
	// protocolVersion.
	Relayed []int `json:"relayed,omitempty"`
	Got     []int `json:"got,omitempty"`
}

// swarmBadMsg: member → origin, máy Peer vừa gửi chunk sai SHA-256.
type swarmBadMsg struct {
	Peer  int `json:"peer"`
	Chunk int `json:"chunk"`
}

// swarmDoneMsg: member → origin, đã nhận đủ và mọi file khớp SHA-256.
type swarmDoneMsg struct {
	ManifestID string           `json:"manifestID"`
	DurationMs int64            `json:"durationMs"` // từ lúc được bắt đầu tới lúc xong
	Progress   swarmProgressMsg `json:"progress"`
}

// swarmHandoverMsg: origin → member, origin sắp thoát (mục 4.9 của kế hoạch).
type swarmHandoverMsg struct {
	Holders []int `json:"holders"` // các máy trực: ở lại tới khi mọi người xong
}

// encode đóng gói payload thành một message.Message của croc.
func encode(kind message.Type, payload any) (message.Message, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return message.Message{}, err
	}
	return message.Message{Type: kind, Version: protocolVersion, Bytes: data}, nil
}

// decode mở gói: kiểm tra phiên bản rồi đọc JSON trong Bytes vào out.
func decode(m message.Message, out any) error {
	if m.Version != protocolVersion {
		return fmt.Errorf("tin %s dùng giao thức phiên bản %d, máy này dùng %d (hãy dùng cùng một bản croc-nvl.exe)",
			m.Type, m.Version, protocolVersion)
	}
	return json.Unmarshal(m.Bytes, out)
}
