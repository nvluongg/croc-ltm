package group

// swarm_relay.go: máy nào gặp máy nào qua relay khi chúng ở các mạng khác nhau
// (docsQ/03-ke-hoach.md, Phase 9).
//
// Trong một mạng LAN các máy nối thẳng với nhau. Giữa hai mạng thì NAT chặn, nên vài
// máy đại diện gặp nhau trong room riêng trên relay:
//
//   - Người gửi gặp tối đa hai đại diện của mỗi mạng khác. Hai, để một máy tắt đột
//     ngột thì mạng đó vẫn còn đường nhận.
//   - Đại diện chính của các mạng gặp nhau, để chunk đi từ mạng này sang mạng kia mà
//     người gửi không phải upload lại cho từng mạng.
//
// Chunk vào tới một mạng rồi thì lan trong LAN như bình thường.

import (
	"slices"
	"time"
)

// maxRelayMesh: tới chừng này mạng thì mọi đại diện đều gặp nhau. Nhiều hơn thì mỗi
// mạng chỉ gặp bốn mạng khác, vì relay công cộng chỉ cho mỗi IP vào room 30 lần mỗi
// phút.
const maxRelayMesh = 5

// relayLinks là các cặp máy phải gặp nhau qua relay; trong mỗi cặp ID nhỏ đứng trước.
type relayLinks struct {
	toOrigin [][2]int
	between  [][2]int // giữa hai người nhận ở hai mạng khác nhau
}

// relayPlan chọn các cặp. clusters[0] là mạng của origin; ID trong mỗi mạng tăng dần.
func relayPlan(clusters [][]int) relayLinks {
	var plan relayLinks
	var heads []int // đại diện chính của mỗi mạng có người nhận
	for i, cluster := range clusters {
		if i > 0 {
			for _, id := range cluster[:min(2, len(cluster))] {
				plan.toOrigin = append(plan.toOrigin, [2]int{originID, id})
			}
		}
		for _, id := range cluster {
			if id != originID {
				heads = append(heads, id)
				break
			}
		}
	}
	add := func(a, b int) {
		if pair := [2]int{min(a, b), max(a, b)}; a != b && !slices.Contains(plan.between, pair) {
			plan.between = append(plan.between, pair)
		}
	}
	for i, head := range heads {
		if len(heads) <= maxRelayMesh {
			for _, other := range heads[i+1:] {
				add(head, other)
			}
			continue
		}
		// Xếp thành vòng tròn, mỗi mạng gặp hai mạng kế tiếp (và hai mạng liền trước).
		add(head, heads[(i+1)%len(heads)])
		add(head, heads[(i+2)%len(heads)])
	}
	return plan
}

// relayClusters: các mạng LAN dùng để chọn đại diện. Khác currentClusters: chỉ tính
// máy đang online và không bị cấm; máy probe được nhưng không nối thẳng được
// (needRelay) thì coi như ở một mình một mạng.
func (o *Origin) relayClusters() [][]int {
	ids := []int{originID}
	var alone [][]int
	for _, id := range o.order {
		switch m := o.members[id]; {
		case !m.online || m.banned:
		case o.swarm.needRelay[id]:
			alone = append(alone, []int{id})
		default:
			ids = append(ids, id)
		}
	}
	return append(clusters(ids, o.reach), alone...)
}

// swarmRelayPairs: relayPlan cho nhóm hiện tại, dạng tra cứu nhanh.
func (o *Origin) swarmRelayPairs() map[[2]int]bool {
	plan := relayPlan(o.relayClusters())
	pairs := map[[2]int]bool{}
	for _, pair := range append(plan.toOrigin, plan.between...) {
		pairs[pair] = true
	}
	return pairs
}

// swarmGroups chia các member thành nhóm để origin hé lộ mỗi chunk một lần cho mỗi
// nhóm (super-seeding).
//
//   - Mạng của origin là một nhóm riêng: gửi trong LAN không tốn đường Internet.
//   - Các mạng khác đã nối được với nhau qua relay thì gộp thành MỘT nhóm: mỗi chunk
//     chỉ đi ra ngoài một lần, rồi các mạng đó tự chia cho nhau.
//
// Cặp đại diện mới được ghép thì cứ coi là sẽ nối được. Quá swarmNoLinkLimit mà không
// thấy nối thì tách ra, để mạng đó được nhận trực tiếp từ origin.
func (o *Origin) swarmGroups(now time.Time) map[int]int {
	nets := o.relayClusters()
	netOf := map[int]int{}
	for i, cluster := range nets {
		for _, id := range cluster {
			netOf[id] = i
		}
	}
	group := make([]int, len(nets))
	for i := range group {
		group[i] = i
	}
	seen := map[[2]int]time.Time{}
	for _, pair := range relayPlan(nets).between {
		last, known := o.swarm.linkSeen[pair]
		if !known || o.linked(pair[0], pair[1]) {
			last = now
		}
		seen[pair] = last
		a, b := group[netOf[pair[0]]], group[netOf[pair[1]]]
		if a == b || a == 0 || b == 0 || now.Sub(last) >= swarmNoLinkLimit {
			continue
		}
		for i := range group {
			if group[i] == b {
				group[i] = a
			}
		}
	}
	o.swarm.linkSeen = seen
	groups := map[int]int{}
	for id, net := range netOf {
		groups[id] = group[net]
	}
	return groups
}

// linked: một trong hai máy báo là đang nối với máy kia.
func (o *Origin) linked(a, b int) bool {
	return slices.Contains(o.members[a].swarm.progress.Connected, b) ||
		slices.Contains(o.members[b].swarm.progress.Connected, a)
}
