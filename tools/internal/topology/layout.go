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

type pos struct{ x, y int }

// figure は、機器の種類ごとのアイコン。draw.io に入っている Cisco の図形を使う。
// 幅は偶数にする。アイコンの中心が整数の座標になり、線が折れ曲がらない。
type figure struct {
	shape string
	w, h  int
}

var figures = map[string]figure{
	"router":     {"shape=mxgraph.cisco19.rect;prIcon=router;perimeter=ellipsePerimeter;", 48, 48},
	"switch":     {"shape=mxgraph.cisco19.rect;prIcon=l3_switch;", 48, 48},
	"server":     {"shape=mxgraph.cisco19.server2;", 26, 48},
	"hypervisor": {"shape=mxgraph.cisco19.server2;", 26, 48},
	"client":     {"shape=mxgraph.cisco19.workstation;", 50, 40},
}

var cloud = figure{"ellipse;shape=cloud;", 80, 48}

// iconRow は、アイコンを置く段の高さ。背の低いアイコンは、下をそろえる。
const iconRow = 48

// beside は、アイコンと、その右に書く文字の間隔。
const beside = 8

type text struct {
	names, details []string
	bold           bool
}

type icon struct {
	id           string
	figure       figure
	text         text
	textW, textH int
	aside        bool // 文字をアイコンの右に書く（幹の機器とインターネット）
	box          rect // 図の中の位置
	inner        rect // 枠の中の位置
}

// area は、端末を入れて描くネットワークの枠。
type area struct {
	id, network  string
	text         text
	textH        int
	fill, border string
	members      []*icon
	box          rect
}

// node は、ネットワークどうしをつなぐ機器（ルーターとスイッチ）。
// インターネットの出口から順にたどり、上から下へ縦に並べる。
type node struct {
	icon     *icon
	device   string
	uplink   string // 上の機器とつながるネットワーク
	label    *label // uplink を線の横に書くとき
	areas    []*area
	children []*node
	w, h     int
	gap      int // アイコンの下端から、下の段までの間隔
	anchor   int // ブロックの左端から、アイコンの中心までの距離
	offsets  []int
}

// label は、機器どうしを結ぶだけのネットワークを、線の横に書く文字。
type label struct {
	id   string
	text text
	w, h int
	box  rect
}

type edge struct {
	source, target string
	points         []pos
	uncertain      bool
}

type diagram struct {
	trunk         []*icon
	areas         []*area
	labels        []*label
	edges         []edge
	cloud         *icon
	width, height int
	unknown       bool
}

func grid(value int) int { return (value + 7) / 8 * 8 }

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

func (s style) measure(t text) (width, height int) {
	nameLine := (s.Typography.NameSize*14 + 9) / 10
	detailLine := (s.Typography.DetailSize*14 + 9) / 10
	for _, line := range t.names {
		w := textWidth(line, s.Typography.NameSize)
		if t.bold {
			w = w * 11 / 10
		}
		width = max(width, w)
		height += nameLine
	}
	for _, line := range t.details {
		width = max(width, textWidth(line, s.Typography.DetailSize))
		height += detailLine
	}
	if len(t.names) > 0 && len(t.details) > 0 {
		height += textGap
	}
	return width, height
}

// textGap は、名前と、その下の IP などの間を空ける幅。
const textGap = 2

// splitName は、名前を「（」の前で 2 行に分ける。横幅を抑えるため。
func splitName(name string) []string {
	if i := strings.Index(name, "（"); i > 0 {
		return []string{strings.TrimSpace(name[:i]), name[i:]}
	}
	return []string{name}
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

// address は、機器の名前の下に書くアドレス。unknown は書かず、線を破線にして示す。
func (s style) address(value any) string {
	if !s.Show.IP || value == "unknown" {
		return ""
	}
	return s.shown(value)
}

func (s style) deviceText(device labdata.Object, addresses []labdata.Object, primary string, networks map[string]labdata.Object) text {
	t := text{names: splitName(device["name"].(string))}
	if s.Show.Role && device["role"] != nil {
		t.details = append(t.details, s.shown(device["role"]))
	}
	switch device["status"] {
	case "planned":
		t.details = append(t.details, "導入予定")
	case "retired":
		t.details = append(t.details, "引退")
	}
	if primary == "" {
		// 幹の機器は、アドレスを 1 行に並べる。
		var known []string
		for _, address := range addresses {
			if value := s.address(address["ip"]); value != "" {
				known = append(known, value)
			}
		}
		if len(known) > 0 {
			t.details = append(t.details, strings.Join(known, " / "))
		}
		return t
	}
	for _, address := range addresses {
		if address["network"] == primary {
			if value := s.address(address["ip"]); value != "" {
				t.details = append(t.details, value)
			}
		}
	}
	// 端末がほかのネットワークにもつながるときは、そのネットワークを 1 行で書く。
	for _, address := range addresses {
		if network := address["network"].(string); network != primary {
			line := fmt.Sprint(networks[network]["name"])
			if value := s.address(address["ip"]); value != "" {
				line += " " + value
			}
			t.details = append(t.details, line)
		}
	}
	return t
}

func (s style) networkText(network labdata.Object, deviceNames map[string]string) text {
	name := network["name"].(string)
	if s.Show.VLAN && network["vlan"] != nil {
		name = "VLAN " + s.shown(network["vlan"]) + "  " + name
	}
	t := text{names: []string{name}, bold: true}
	var detail []string
	if s.Show.CIDR {
		detail = append(detail, network["cidr"].(string))
	}
	if s.Show.Gateway && network["gateway"] != nil {
		detail = append(detail, "GW "+s.shown(network["gateway"]))
	}
	if s.Show.DHCP && network["dhcp_server"] != nil {
		value := s.shown(network["dhcp_server"])
		if name := deviceNames[network["dhcp_server"].(string)]; name != "" {
			value = name
		}
		detail = append(detail, "DHCP "+value)
	}
	if len(detail) > 0 {
		t.details = []string{strings.Join(detail, "  ·  ")}
	}
	return t
}

func connectsNetworks(device labdata.Object) bool {
	return device["category"] == "router" || device["category"] == "switch"
}

// memberNetwork は、端末を入れる枠を選ぶ。ラボの内外が端末と同じネットワークを、
// addresses の順で先に選ぶ。
func memberNetwork(device labdata.Object, addresses []labdata.Object, networks map[string]labdata.Object) string {
	inside := device["in_lab"]
	for _, address := range addresses {
		network := address["network"].(string)
		if networks[network]["in_lab"] == inside {
			return network
		}
	}
	return addresses[0]["network"].(string)
}

func (s style) arrange(data labdata.Data) diagram {
	var plan diagram
	networks := make(map[string]labdata.Object)
	for _, network := range data.Networks {
		networks[network["id"].(string)] = network
	}
	addresses := make(map[string][]labdata.Object)
	for _, address := range data.Addresses {
		device := address["device"].(string)
		addresses[device] = append(addresses[device], address)
	}
	ipOf := func(device, network string) any {
		for _, address := range addresses[device] {
			if address["network"] == network {
				return address["ip"]
			}
		}
		return nil
	}

	// アドレスのない機器（引退した機器や導入予定の機器）は、つながっていないので描かない。
	icons := make(map[string]*icon)
	primary := make(map[string]string)
	deviceNames := make(map[string]string)
	var drawn []string
	for _, device := range data.Devices {
		id := device["id"].(string)
		deviceNames[id] = device["name"].(string)
		if len(addresses[id]) == 0 {
			continue
		}
		drawn = append(drawn, id)
		trunk := connectsNetworks(device)
		if !trunk {
			primary[id] = memberNetwork(device, addresses[id], networks)
		}
		shape, found := figures[fmt.Sprint(device["category"])]
		if !found {
			shape = figures["client"]
		}
		item := &icon{id: "device-" + id, figure: shape, aside: trunk, text: s.deviceText(device, addresses[id], primary[id], networks)}
		item.textW, item.textH = s.measure(item.text)
		icons[id] = item
	}

	// ネットワークごとに、端末と、ネットワークどうしをつなぐ機器を分ける。
	ends := make(map[string][]string)
	trunks := make(map[string][]string)
	for _, id := range drawn {
		if network, found := primary[id]; found {
			ends[network] = append(ends[network], id)
		}
	}
	for _, address := range data.Addresses {
		device, network := address["device"].(string), address["network"].(string)
		if icons[device] != nil && icons[device].aside && !slices.Contains(trunks[network], device) {
			trunks[network] = append(trunks[network], device)
		}
	}

	// インターネットの出口から、ネットワークを介してルーターとスイッチをたどる。
	nodes := make(map[string]*node)
	var order []*node
	var roots []*node
	grow := func(start string) {
		if nodes[start] != nil || icons[start] == nil || !icons[start].aside {
			return
		}
		root := &node{icon: icons[start], device: start}
		nodes[start] = root
		order = append(order, root)
		roots = append(roots, root)
		for queue := []*node{root}; len(queue) > 0; queue = queue[1:] {
			current := queue[0]
			for _, address := range addresses[current.device] {
				network := address["network"].(string)
				for _, other := range trunks[network] {
					if nodes[other] != nil {
						continue
					}
					child := &node{icon: icons[other], device: other, uplink: network}
					nodes[other] = child
					order = append(order, child)
					current.children = append(current.children, child)
					queue = append(queue, child)
				}
			}
		}
	}
	grow(data.InternetGateway)
	for _, id := range drawn {
		grow(id)
	}
	rank := make(map[string]int)
	for i, n := range order {
		rank[n.device] = i
		plan.trunk = append(plan.trunk, n.icon)
	}

	// 端末がなく、機器どうしを結ぶだけのネットワークは、線の横に文字で書く。
	labeled := make(map[string]bool)
	for _, n := range order {
		network := n.uplink
		if network == "" || labeled[network] || len(ends[network]) > 0 || len(trunks[network]) < 2 {
			continue
		}
		labeled[network] = true
		l := &label{id: "network-" + network, text: s.networkText(networks[network], deviceNames)}
		l.text.bold = false
		l.w, l.h = s.measure(l.text)
		l.w, l.h = l.w+beside, l.h+4
		n.label = l
		plan.labels = append(plan.labels, l)
	}

	// ほかのネットワークは枠で描く。線は、幹で最初に出てくる機器から引く。
	var orphans []*area
	colors := 0
	for _, network := range data.Networks {
		id := network["id"].(string)
		if labeled[id] {
			continue
		}
		a := &area{id: "network-" + id, network: id, text: s.networkText(network, deviceNames)}
		if network["in_lab"] == true {
			palette := s.Colors.Networks[colors%len(s.Colors.Networks)]
			a.fill, a.border = palette.Fill, palette.Border
			colors++
		} else {
			a.fill, a.border = s.Colors.OutsideFill, s.Colors.OutsideBorder
		}
		for _, device := range ends[id] {
			a.members = append(a.members, icons[device])
		}
		s.measureArea(a)
		plan.areas = append(plan.areas, a)
		var server *node
		for _, device := range trunks[id] {
			if server == nil || rank[device] < rank[server.device] {
				server = nodes[device]
			}
		}
		if server == nil {
			orphans = append(orphans, a)
		} else {
			server.areas = append(server.areas, a)
		}
	}

	padding, gap, rowGap := s.Layout.Padding, s.Layout.Gap, s.Layout.RowGap
	right, bottom := 0, 0
	x, y := padding, padding
	gateway := icons[data.InternetGateway]
	if gateway != nil {
		plan.cloud = &icon{id: internet, figure: cloud, aside: true, text: text{names: []string{"インターネット"}}}
		plan.cloud.textW, plan.cloud.textH = s.measure(plan.cloud.text)
		plan.cloud.box = rect{x: padding, y: padding, w: cloud.w, h: cloud.h}
		y += cloud.h + grid(rowGap*3/4)
	}
	for _, root := range roots {
		s.measureNode(root)
		left := x
		if root.icon == gateway {
			// 雲を出口の機器の真上に置き、線をまっすぐにする。
			left += max(0, cloud.w/2-root.anchor)
			plan.cloud.box.x = left + root.anchor - cloud.w/2
			right = max(right, plan.cloud.box.x+cloud.w+beside+plan.cloud.textW)
		}
		s.placeNode(root, left, y)
		right = max(right, left+root.w)
		bottom = max(bottom, y+root.h)
		x = right + 2*gap
	}
	if plan.cloud != nil {
		right = max(right, plan.cloud.box.x+cloud.w+beside+plan.cloud.textW)
		bottom = max(bottom, plan.cloud.box.y+cloud.h)
	}

	// 線を引く元の機器がない枠は、いちばん下に並べる。
	if len(orphans) > 0 {
		x, y = padding, bottom+rowGap
		height := 0
		for _, a := range orphans {
			height = max(height, a.box.h)
		}
		for _, a := range orphans {
			a.box.h = height
			s.placeArea(a, x, y)
			x += a.box.w + gap
			right = max(right, x-gap)
			bottom = max(bottom, y+a.box.h+4+a.textH)
		}
	}

	var connect func(*node)
	connect = func(n *node) {
		from := n.icon.box.centerX()
		busY := n.icon.box.y + iconRow + rowGap/2
		for _, a := range n.areas {
			uncertain := ipOf(n.device, a.network) == "unknown"
			if len(a.members) == 0 {
				plan.edges = append(plan.edges, s.route(edge{source: n.icon.id, target: a.id, uncertain: uncertain}, from, busY, a.box.centerX()))
			}
			for _, member := range a.members {
				device := strings.TrimPrefix(member.id, "device-")
				e := edge{source: n.icon.id, target: member.id, uncertain: uncertain || ipOf(device, a.network) == "unknown"}
				plan.edges = append(plan.edges, s.route(e, from, busY, member.box.centerX()))
			}
		}
		for _, child := range n.children {
			to := child.icon.box.centerX()
			e := edge{source: n.icon.id, target: child.icon.id,
				uncertain: ipOf(n.device, child.uplink) == "unknown" || ipOf(child.device, child.uplink) == "unknown"}
			plan.edges = append(plan.edges, s.route(e, from, busY, to))
			if l := child.label; l != nil {
				top := n.icon.box.y + iconRow
				if len(n.children) > 1 {
					top = busY
				}
				l.box = rect{x: to + beside, y: top + (child.icon.box.y-top-l.h)/2, w: l.w, h: l.h}
			}
			connect(child)
		}
	}
	if gateway != nil {
		plan.edges = append(plan.edges, edge{source: internet, target: gateway.id})
	}
	for _, root := range roots {
		connect(root)
	}
	for _, e := range plan.edges {
		plan.unknown = plan.unknown || e.uncertain
	}
	plan.width, plan.height = right+padding, bottom+padding
	return plan
}

func (s style) route(e edge, from, busY, to int) edge {
	if from != to && s.Lines.Routing == "orthogonal" {
		e.points = []pos{{from, busY}, {to, busY}}
	}
	return e
}

// measureArea は、端末を横 1 列に並べた枠の大きさを決める。名前と IP は、アイコンの下に書く。
func (s style) measureArea(a *area) {
	padding, gap := s.Layout.Padding, s.Layout.Gap
	slots := make([]int, len(a.members))
	inner, textH := 0, 0
	for i, member := range a.members {
		slots[i] = max(member.figure.w, member.textW)
		if i > 0 {
			inner += gap
		}
		inner += slots[i]
		textH = max(textH, member.textH)
	}
	width, height := s.measure(a.text)
	a.textH = height
	a.box = rect{w: grid(max(inner+2*padding, width+2*padding, 128))}
	top := padding + 8
	x := (a.box.w - inner) / 2
	for i, member := range a.members {
		member.inner = rect{x: x + (slots[i]-member.figure.w)/2, y: top + iconRow - member.figure.h, w: member.figure.w, h: member.figure.h}
		x += slots[i] + gap
	}
	a.box.h = grid(top + iconRow + 4 + textH + padding)
}

// measureNode は、機器の下に、枠と、その先の機器を横に並べる。
// 先の機器が 1 台なら、その真上に置いて幹をまっすぐにする。
// そうでなければ、並びの真ん中に置く。
func (s style) measureNode(n *node) {
	gap, rowGap := s.Layout.Gap, s.Layout.RowGap
	height := 0
	for _, a := range n.areas {
		height = max(height, a.box.h)
	}
	type block struct{ w, h, anchor int }
	var blocks []block
	for _, a := range n.areas {
		a.box.h = height
		blocks = append(blocks, block{a.box.w, a.box.h + 4 + a.textH, a.box.w / 2})
	}
	for _, child := range n.children {
		s.measureNode(child)
		blocks = append(blocks, block{child.w, child.h, child.anchor})
	}
	offsets := make([]int, len(blocks))
	rowW, rowH := 0, 0
	for i, b := range blocks {
		if i > 0 {
			rowW += gap
		}
		offsets[i] = rowW
		rowW += b.w
		rowH = max(rowH, b.h)
	}
	anchor := 0
	switch {
	case len(blocks) == 0:
	case len(n.children) == 1:
		i := len(n.areas)
		anchor = offsets[i] + blocks[i].anchor
	case len(blocks)%2 == 0:
		anchor = offsets[len(blocks)/2] - gap/2
	default:
		i := len(blocks) / 2
		anchor = offsets[i] + blocks[i].anchor
	}
	half := n.icon.figure.w / 2
	left := min(0, anchor-half)
	right := max(rowW, anchor+half+beside+n.icon.textW)
	for j, child := range n.children {
		if child.label != nil {
			i := len(n.areas) + j
			right = max(right, offsets[i]+blocks[i].anchor+beside+child.label.w)
		}
	}
	n.w, n.anchor = right-left, anchor-left
	n.offsets = make([]int, len(offsets))
	for i, offset := range offsets {
		n.offsets[i] = offset - left
	}
	// 線の横に書く文字が入りきらないときは、下の段までの間を広げる。
	// 枝分かれした線では、文字を横線より下に書く。
	n.gap = rowGap
	for _, child := range n.children {
		if child.label == nil {
			continue
		}
		if len(n.children) == 1 {
			n.gap = max(n.gap, grid(child.label.h+16))
		} else {
			n.gap = max(n.gap, grid(rowGap/2+child.label.h+8))
		}
	}
	n.h = iconRow
	if len(blocks) > 0 {
		n.h += n.gap + rowH
	}
}

func (s style) placeNode(n *node, x, y int) {
	shape := n.icon.figure
	n.icon.box = rect{x: x + n.anchor - shape.w/2, y: y + iconRow - shape.h, w: shape.w, h: shape.h}
	below := y + iconRow + n.gap
	for i, a := range n.areas {
		s.placeArea(a, x+n.offsets[i], below)
	}
	for j, child := range n.children {
		s.placeNode(child, x+n.offsets[len(n.areas)+j], below)
	}
}

func (s style) placeArea(a *area, x, y int) {
	a.box.x, a.box.y = x, y
	for _, member := range a.members {
		member.box = rect{x: x + member.inner.x, y: y + member.inner.y, w: member.inner.w, h: member.inner.h}
	}
}
