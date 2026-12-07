package topology

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"homelab/tools/internal/labdata"
)

const internet = "internet"

type rect struct{ x, y, w, h int }

func (r rect) centerX() int { return r.x + r.w/2 }

type box struct {
	id, name  string
	detail    []string
	area      rect
	children  []*box
	uncertain bool
}

type link struct {
	device, network string
	uncertain       bool
}

type zone struct {
	inside     bool
	rows       [][]*box
	standalone []*box
}

type topology struct {
	zones   [2]zone
	links   []link
	gateway string
	unknown bool
}

func grid(value int) int { return (value + 7) / 8 * 8 }

// grid16 は、箱の幅を 16 の倍数にそろえる。幅の半分が 8 の倍数になるので、
// 中央にそろえて縦に並べた箱の中心が、8px の格子の上で一致する。
func grid16(value int) int { return (value + 15) / 16 * 16 }

func textWidth(text string, size int) int {
	widest := 0
	for _, line := range strings.Split(text, "\n") {
		ascii, wide := 0, 0
		for _, r := range line {
			if r < utf8.RuneSelf {
				ascii++
			} else {
				wide++
			}
		}
		widest = max(widest, (ascii*size*3+3)/4+wide*size)
	}
	return widest
}

func (s style) size(b *box, minimum int) rect {
	width := textWidth(b.name, s.Typography.NameSize)
	nameLine := (s.Typography.NameSize*14 + 9) / 10
	detailLine := (s.Typography.DetailSize*14 + 9) / 10
	height := (strings.Count(b.name, "\n") + 1) * nameLine
	if len(b.detail) != 0 {
		height += 5
	}
	for _, detail := range b.detail {
		width = max(width, textWidth(detail, s.Typography.DetailSize))
		height += (strings.Count(detail, "\n") + 1) * detailLine
	}
	return rect{w: grid16(max(minimum, width+2*s.Layout.Padding+8)), h: grid(height + 2*s.Layout.Padding)}
}

func (s style) shown(value any) string {
	switch value {
	case nil:
		return ""
	case "unknown":
		return s.Unknown.Label
	case "dhcp":
		return "DHCP"
	default:
		return fmt.Sprint(value)
	}
}

func (s style) networkBox(network labdata.Object, names map[string]string) *box {
	b := &box{id: "network-" + network["id"].(string), name: network["name"].(string)}
	var detail []string
	if s.Show.VLAN && network["vlan"] != nil {
		b.name = "VLAN " + s.shown(network["vlan"]) + "  " + b.name
	}
	if s.Show.CIDR {
		detail = append(detail, network["cidr"].(string))
	}
	if s.Show.Gateway && network["gateway"] != nil {
		detail = append(detail, "GW "+s.shown(network["gateway"]))
	}
	if s.Show.DHCP && network["dhcp_server"] != nil {
		value := s.shown(network["dhcp_server"])
		if name := names[network["dhcp_server"].(string)]; name != "" {
			value = name
		}
		detail = append(detail, "DHCP "+value)
	}
	if len(detail) > 0 {
		b.detail = []string{strings.Join(detail, "  ·  ")}
	}
	b.area = s.size(b, 240)
	return b
}

func (s style) deviceBox(device labdata.Object, addresses []labdata.Object, networkNames map[string]string, multiple, embedded bool) *box {
	b := &box{id: "device-" + device["id"].(string), name: device["name"].(string)}
	if s.Show.Role && device["role"] != nil {
		b.detail = append(b.detail, s.shown(device["role"]))
	}
	switch device["status"] {
	case "planned":
		b.detail = append(b.detail, "導入予定")
	case "retired":
		b.detail = append(b.detail, "引退")
	}
	for _, address := range addresses {
		unknown := address["ip"] == "unknown"
		var details string
		if s.Show.IP || unknown {
			details = s.shown(address["ip"])
		}
		if multiple && (details != "" || embedded) {
			name := networkNames[address["network"].(string)]
			if details != "" {
				name += "  " + details
			}
			details = name
		}
		if details != "" {
			b.detail = append(b.detail, details)
		}
	}
	b.area = s.size(b, 192)
	return b
}

// 同じネットワーク上の複数のアドレスは、接続線を 1 本にまとめる。
func connections(data labdata.Data) (map[string][]labdata.Object, map[string][]*link, []link, map[string][]string) {
	byDevice := make(map[string][]labdata.Object)
	grouped := make(map[string][]*link)
	adjacency := make(map[string][]string)
	seen := make(map[[2]string]*link)
	var ordered []*link
	for _, address := range data.Addresses {
		device, network := address["device"].(string), address["network"].(string)
		byDevice[device] = append(byDevice[device], address)
		pair := [2]string{device, network}
		if existing := seen[pair]; existing != nil {
			existing.uncertain = existing.uncertain && address["ip"] == "unknown"
			continue
		}
		d, n := "device-"+device, "network-"+network
		relation := &link{d, n, address["ip"] == "unknown"}
		seen[pair] = relation
		ordered = append(ordered, relation)
		grouped[device] = append(grouped[device], relation)
		adjacency[d] = append(adjacency[d], n)
		adjacency[n] = append(adjacency[n], d)
	}
	links := make([]link, 0, len(ordered))
	for _, relation := range ordered {
		links = append(links, *relation)
	}
	return byDevice, grouped, links, adjacency
}

func connectsNetworks(device labdata.Object) bool {
	return device["category"] == "router" || device["category"] == "switch"
}

func depths(data labdata.Data, adjacency map[string][]string, gateway, gatewayNetwork string) map[string]int {
	terminal := make(map[string]bool)
	for _, device := range data.Devices {
		terminal["device-"+device["id"].(string)] = !connectsNetworks(device)
	}
	distance := make(map[string]int)
	nextDepth := 0
	visit := func(start string) {
		if _, found := distance[start]; found {
			return
		}
		queue := []string{start}
		distance[start] = nextDepth
		for i := 0; i < len(queue); i++ {
			current := queue[i]
			depth := distance[current]
			nextDepth = max(nextDepth, depth+1)
			if terminal[current] {
				continue
			}
			for _, neighbor := range adjacency[current] {
				if _, found := distance[neighbor]; !found {
					distance[neighbor] = depth + 1
					queue = append(queue, neighbor)
				}
			}
		}
	}
	if gateway != "" {
		adjacency[internet] = []string{gateway}
		if terminal[gateway] && gatewayNetwork != "" {
			adjacency[internet] = append(adjacency[internet], gatewayNetwork)
		}
		visit(internet)
	}
	for _, network := range data.Networks {
		visit("network-" + network["id"].(string))
	}
	for _, device := range data.Devices {
		visit("device-" + device["id"].(string))
	}
	return distance
}

func memberNetwork(device labdata.Object, relations []*link, networkInside map[string]bool) *link {
	inside := device["in_lab"].(bool)
	if len(relations) == 1 && networkInside[relations[0].network] == inside {
		return relations[0]
	}
	if len(relations) > 1 && !connectsNetworks(device) {
		for _, relation := range relations {
			if networkInside[relation.network] == inside {
				return relation
			}
		}
		return relations[0]
	}
	return nil
}

func (s style) arrange(data labdata.Data) topology {
	diagram := topology{zones: [2]zone{{inside: false}, {inside: true}}}
	if data.InternetGateway != "" {
		diagram.gateway = "device-" + data.InternetGateway
	}
	addresses, grouped, links, adjacency := connections(data)
	deviceNames, networkNames := make(map[string]string), make(map[string]string)
	networks := make(map[string]*box)
	networkInside := make(map[string]bool)
	selectZone := func(inside bool) int {
		if inside {
			return 1
		}
		return 0
	}
	var across [2][]*box
	for _, device := range data.Devices {
		deviceNames[device["id"].(string)] = device["name"].(string)
	}
	for _, network := range data.Networks {
		b := s.networkBox(network, deviceNames)
		inside := network["in_lab"].(bool)
		id := network["id"].(string)
		networks[b.id] = b
		networkNames[id] = network["name"].(string)
		networkInside[b.id] = inside
		region := selectZone(inside)
		across[region] = append(across[region], b)
	}
	embedded := make(map[string]bool)
	var gatewayNetwork string
	for _, device := range data.Devices {
		id := device["id"].(string)
		relations := grouped[id]
		member := memberNetwork(device, relations, networkInside)
		b := s.deviceBox(device, addresses[id], networkNames, len(relations) > 1, member != nil)
		inside := device["in_lab"].(bool)
		region := selectZone(inside)
		switch {
		case member != nil:
			parent := networks[member.network]
			if b.id == diagram.gateway {
				gatewayNetwork = member.network
				parent.children = append([]*box{b}, parent.children...)
			} else {
				parent.children = append(parent.children, b)
			}
			embedded[b.id] = true
			b.uncertain = member.uncertain
			diagram.unknown = diagram.unknown || b.uncertain
		case len(relations) == 0 && b.id != diagram.gateway:
			diagram.zones[region].standalone = append(diagram.zones[region].standalone, b)
		default:
			across[region] = append(across[region], b)
		}
	}
	for _, relation := range links {
		if !embedded[relation.device] {
			diagram.unknown = diagram.unknown || relation.uncertain
			diagram.links = append(diagram.links, relation)
		}
	}
	distance := depths(data, adjacency, diagram.gateway, gatewayNetwork)
	for i, boxes := range across {
		slices.SortStableFunc(boxes, func(a, b *box) int { return distance[a.id] - distance[b.id] })
		var rows [][]*box
		previous := -1
		for _, b := range boxes {
			if len(b.children) > 0 {
				s.placeMembers(b)
			}
			if distance[b.id] != previous {
				rows = append(rows, nil)
				previous = distance[b.id]
			}
			rows[len(rows)-1] = append(rows[len(rows)-1], b)
		}
		diagram.zones[i].rows = rows
	}
	return diagram
}

func (s style) placeMembers(parent *box) {
	padding, gap := s.Layout.Padding, s.Layout.Gap
	y := parent.area.h
	for row := range slices.Chunk(parent.children, 3) {
		width, height := rowSize(row, gap)
		parent.area.w = grid16(max(parent.area.w, width+2*padding))
		for _, child := range row {
			child.area.y = y
		}
		y += height + gap
	}
	for row := range slices.Chunk(parent.children, 3) {
		width, _ := rowSize(row, gap)
		x := alignCenter(parent.area.w, width)
		for _, child := range row {
			child.area.x = x
			x += child.area.w + gap
		}
	}
	parent.area.h = y - gap + padding
}

func rowSize(row []*box, gap int) (width, height int) {
	for i, item := range row {
		if i > 0 {
			width += gap
		}
		width += item.area.w
		height = max(height, item.area.h)
	}
	return width, height
}

func alignCenter(width, inner int) int { return (width - inner) / 16 * 8 }

func (s style) place(diagram topology, firstY int) ([]*box, int, int) {
	padding, gap, rowGap := s.Layout.Padding, s.Layout.Gap, s.Layout.RowGap
	mainWidth := 0
	for _, zone := range diagram.zones {
		for _, row := range zone.rows {
			width, _ := rowSize(row, gap)
			mainWidth = max(mainWidth, width)
		}
	}
	y := firstY
	drawingWidth := mainWidth
	var regions []*box
	for _, zone := range diagram.zones {
		if len(zone.rows) == 0 && len(zone.standalone) == 0 {
			continue
		}
		region := &box{id: "zone-outside", name: "ラボの外"}
		if zone.inside {
			region.id, region.name = "zone-lab", "ラボ"
		}
		region.area = rect{x: padding, y: y, w: max(mainWidth+2*padding, 240)}
		top := padding + grid(s.Typography.NameSize+8)
		rowY, sideX := top, padding
		for _, row := range zone.rows {
			rowWidth, rowHeight := rowSize(row, gap)
			x := padding + alignCenter(mainWidth, rowWidth)
			for _, b := range row {
				b.area.x, b.area.y = x, rowY
				region.children = append(region.children, b)
				x += b.area.w + gap
			}
			sideX = max(sideX, x)
			rowY += rowHeight + rowGap
		}
		sideY := top
		for _, device := range zone.standalone {
			device.area.x, device.area.y = sideX, sideY
			sideY += device.area.h + gap
			region.children = append(region.children, device)
			region.area.w = max(region.area.w, sideX+device.area.w+padding)
		}
		region.area.h = max(rowY-rowGap, sideY-gap) + padding
		y += region.area.h + rowGap
		regions = append(regions, region)
		drawingWidth = max(drawingWidth, region.area.w+2*padding)
	}
	return regions, drawingWidth, y
}
