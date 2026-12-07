package main

import (
	"bytes"
	"encoding/xml"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"homelab/tools/internal/labdata"
	"homelab/tools/internal/repo"
	"homelab/tools/internal/topology"
)

type xmlCell struct {
	ID       string      `xml:"id,attr"`
	Value    string      `xml:"value,attr"`
	Style    string      `xml:"style,attr"`
	Parent   string      `xml:"parent,attr"`
	Source   string      `xml:"source,attr"`
	Target   string      `xml:"target,attr"`
	Geometry xmlGeometry `xml:"mxGeometry"`
}

type xmlGeometry struct {
	X      int        `xml:"x,attr"`
	Y      int        `xml:"y,attr"`
	Width  int        `xml:"width,attr"`
	Height int        `xml:"height,attr"`
	Points []xmlPoint `xml:"Array>mxPoint"`
}

type xmlPoint struct {
	X int `xml:"x,attr"`
	Y int `xml:"y,attr"`
}

func parseDiagram(t *testing.T, data []byte) map[string]xmlCell {
	t.Helper()
	var parsed struct {
		XMLName xml.Name  `xml:"mxfile"`
		Cells   []xmlCell `xml:"diagram>mxGraphModel>root>mxCell"`
	}
	if err := xml.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Cells) == 0 {
		t.Fatal("図にセルがありません")
	}
	cells := make(map[string]xmlCell)
	for _, cell := range parsed.Cells {
		if _, duplicate := cells[cell.ID]; duplicate {
			t.Fatalf("セル ID が重複しています: %s", cell.ID)
		}
		cells[cell.ID] = cell
	}
	for _, cell := range cells {
		for _, reference := range []string{cell.Parent, cell.Source, cell.Target} {
			if _, found := cells[reference]; reference != "" && !found {
				t.Fatalf("参照先のセルがありません: %s", reference)
			}
		}
	}
	return cells
}

func TestTopologyFromDeclaredData(t *testing.T) {
	root := repo.Root()
	data, err := labdata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	first, err := topology.Generate(root, data)
	if err != nil {
		t.Fatal(err)
	}
	second, err := topology.Generate(root, data)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("同じ入力で生成結果が変わりました: %v", err)
	}
	if !bytes.HasPrefix(first, []byte("<!-- 自動生成。")) {
		t.Fatal("自動生成のコメントがありません")
	}
	cells := parseDiagram(t, first)
	connected := make(map[string]bool)
	for _, address := range data.Addresses {
		connected[address["device"].(string)] = true
	}
	for _, device := range data.Devices {
		id := device["id"].(string)
		if _, found := cells["device-"+id]; found != connected[id] {
			t.Errorf("アドレスのある機器だけを描きます: %s", id)
		}
	}
	for _, network := range data.Networks {
		if _, found := cells["network-"+network["id"].(string)]; !found {
			t.Errorf("図にネットワークがありません: %s", network["id"])
		}
	}
	for id, name := range map[string]string{"1": "枠・凡例", "layer-main": "機器とネットワーク", "layer-edges": "接続線"} {
		if cells[id].Value != name {
			t.Errorf("レイヤー %s がありません", name)
		}
	}
	assertLayout(t, cells)
}

func sampleTopology() labdata.Data {
	device := func(id, category string, inside bool) labdata.Object {
		return labdata.Object{"id": id, "name": id, "category": category, "in_lab": inside}
	}
	network := func(id, cidr string, inside bool) labdata.Object {
		return labdata.Object{"id": id, "name": id, "cidr": cidr, "in_lab": inside}
	}
	address := func(device, network, ip string) labdata.Object {
		return labdata.Object{"device": device, "network": network, "ip": ip}
	}
	return labdata.Data{
		InternetGateway: "gateway",
		Devices: []labdata.Object{
			device("peer", "client", false), device("gateway", "router", false), device("router", "router", true),
			device("switch", "switch", true), device("client", "client", true), device("server", "server", true),
			device("spare", "hypervisor", false),
		},
		Networks: []labdata.Object{
			network("wan", "192.0.2.0/24", false), network("transit", "198.51.100.0/24", true),
			network("users", "203.0.113.0/28", true), network("servers", "203.0.113.16/28", true),
		},
		Addresses: []labdata.Object{
			address("peer", "wan", "dhcp"), address("gateway", "wan", "192.0.2.1"),
			address("client", "wan", "dhcp"), address("client", "users", "dhcp"),
			address("router", "wan", "192.0.2.2"), address("router", "transit", "198.51.100.1"),
			address("switch", "transit", "198.51.100.2"), address("switch", "users", "unknown"),
			address("switch", "servers", "unknown"), address("server", "servers", "203.0.113.20"),
		},
	}
}

func generateTopology(t *testing.T, root string, data labdata.Data) map[string]xmlCell {
	t.Helper()
	result, err := topology.Generate(root, data)
	if err != nil {
		t.Fatal(err)
	}
	return parseDiagram(t, result)
}

func TestTopologyLayout(t *testing.T) {
	cells := generateTopology(t, newFixture(t).root, sampleTopology())
	// 端末はネットワークの枠に入れ、ネットワークどうしをつなぐ機器は枠の外に置く。
	for id, parent := range map[string]string{
		"device-peer": "network-wan", "device-client": "network-users", "device-server": "network-servers",
		"device-gateway": "layer-main", "device-router": "layer-main", "device-switch": "layer-main",
	} {
		if cells[id].Parent != parent {
			t.Errorf("%s の置き場所が違います: %s", id, cells[id].Parent)
		}
	}
	if _, found := cells["device-spare"]; found {
		t.Error("アドレスのない機器を描いています")
	}
	if transit := cells["network-transit"]; !strings.HasPrefix(transit.Style, "text;") || !strings.Contains(transit.Value, "198.51.100.0/24") {
		t.Errorf("機器どうしを結ぶだけのネットワークを、線の横に書いていません: %v", transit)
	}
	for _, id := range []string{"network-wan", "network-users", "network-servers"} {
		if !strings.Contains(cells[id].Style, "container=1") {
			t.Errorf("%s を枠で描いていません", id)
		}
	}
	if client := cells["device-client"].Value; !strings.Contains(client, "DHCP<br>wan DHCP") {
		t.Errorf("端末のもう 1 つの接続先がありません: %s", client)
	}
	if value := cells["device-switch"].Value; !strings.Contains(value, "198.51.100.2") || strings.Contains(value, "要確認") {
		t.Errorf("確かめたアドレスだけを書きます: %s", value)
	}
	lines := make(map[[2]string]bool)
	for _, cell := range cells {
		if cell.Source != "" {
			lines[[2]string{cell.Source, cell.Target}] = strings.Contains(cell.Style, "dashed=1")
		}
	}
	want := map[[2]string]bool{
		{"internet", "device-gateway"}: false, {"device-gateway", "device-peer"}: false,
		{"device-gateway", "device-router"}: false, {"device-router", "device-switch"}: false,
		{"device-switch", "device-client"}: true, {"device-switch", "device-server"}: true,
	}
	if !maps.Equal(lines, want) {
		t.Errorf("線が違います。true は破線\n得た値: %v\n期待値: %v", lines, want)
	}
	ordered := []string{"internet", "device-gateway", "device-router", "device-switch", "network-users"}
	for i := 0; i+1 < len(ordered); i++ {
		upper, lower := absoluteGeometry(cells, ordered[i]), absoluteGeometry(cells, ordered[i+1])
		if upper.Y+upper.Height >= lower.Y {
			t.Errorf("接続をたどる順に、上から並んでいません: %s, %s", ordered[i], ordered[i+1])
		}
	}
	if cells["legend-unknown-label"].Value != "要確認" {
		t.Error("破線の凡例がありません")
	}
	assertLayout(t, cells)
}

// インターネットから幹の機器までは、名前の長さによらず、まっすぐな 1 本の線で結ぶ。
func TestTopologyTrunkIsStraight(t *testing.T) {
	root := newFixture(t).root
	trunk := []string{"internet", "device-gateway", "device-router", "device-switch"}
	for length := 1; length <= 30; length++ {
		data := sampleTopology()
		for _, device := range data.Devices {
			if device["id"] == "router" {
				device["name"] = strings.Repeat("あ", length)
			}
		}
		cells := generateTopology(t, root, data)
		for i := 0; i+1 < len(trunk); i++ {
			upper, lower := absoluteGeometry(cells, trunk[i]), absoluteGeometry(cells, trunk[i+1])
			if 2*upper.X+upper.Width != 2*lower.X+lower.Width {
				t.Errorf("名前の長さ %d: %s と %s の中心がずれています", length, trunk[i], trunk[i+1])
			}
			if edge := cells["line-"+trunk[i]+"-"+trunk[i+1]]; len(edge.Geometry.Points) > 0 {
				t.Errorf("名前の長さ %d: %s の線が折れ曲がります", length, edge.ID)
			}
		}
		assertLayout(t, cells)
	}
}

// 1 台の機器の先に、機器どうしを結ぶネットワークが枝分かれしても、文字と線が重ならない。
func TestTopologyBranches(t *testing.T) {
	root := newFixture(t).root
	for branches := 2; branches <= 3; branches++ {
		data := sampleTopology()
		for i := 2; i <= branches; i++ {
			id := strconv.Itoa(i)
			data.Devices = append(data.Devices,
				labdata.Object{"id": "switch" + id, "name": "switch" + id, "category": "switch", "in_lab": true},
				labdata.Object{"id": "client" + id, "name": "client" + id, "category": "client", "in_lab": true})
			data.Networks = append(data.Networks,
				labdata.Object{"id": "transit" + id, "name": "transit" + id, "cidr": "198.51.100." + id + "/32", "in_lab": true},
				labdata.Object{"id": "users" + id, "name": "users" + id, "cidr": "203.0.113." + id + "/32", "in_lab": true})
			data.Addresses = append(data.Addresses,
				labdata.Object{"device": "router", "network": "transit" + id, "ip": "198.51.100." + id},
				labdata.Object{"device": "switch" + id, "network": "transit" + id, "ip": "unknown"},
				labdata.Object{"device": "switch" + id, "network": "users" + id, "ip": "203.0.113." + id},
				labdata.Object{"device": "client" + id, "network": "users" + id, "ip": "dhcp"})
		}
		cells := generateTopology(t, root, data)
		for i := 2; i <= branches; i++ {
			id := strconv.Itoa(i)
			if label := cells["network-transit"+id]; !strings.HasPrefix(label.Style, "text;") {
				t.Errorf("枝 %d 本: transit%s を線の横に書いていません", branches, id)
			}
			if edge := cells["line-device-router-device-switch"+id]; !strings.Contains(edge.Style, "dashed=1") {
				t.Errorf("枝 %d 本: 確かめていない接続が破線になっていません: %s", branches, edge.ID)
			}
		}
		assertLayout(t, cells)
	}
}

func TestTopologyMemberNetworkUsesAddressOrder(t *testing.T) {
	root := newFixture(t).root
	for _, inside := range []bool{false, true} {
		data := sampleTopology()
		data.Networks[0]["in_lab"] = true
		for _, device := range data.Devices {
			if device["id"] == "client" {
				device["in_lab"] = inside
			}
		}
		cells := generateTopology(t, root, data)
		if parent := cells["device-client"].Parent; parent != "network-wan" {
			t.Errorf("in_lab=%v: addresses の先頭の枠を使っていません: %s", inside, parent)
		}
	}
}

func TestTopologyGatewayAndRouting(t *testing.T) {
	f := newFixture(t)
	const path = "data/topology-style.yml"
	base := string(read(t, f.root, path))
	for _, config := range []struct {
		name, gateway, routing string
		side                   bool
	}{
		{"outside", "gateway", "orthogonal", false},
		{"straight", "gateway", "straight", false},
		{"inside", "router", "orthogonal", false},
		{"switch", "switch", "orthogonal", false},
		{"side", "gateway", "orthogonal", true},
		{"switch-side", "switch", "orthogonal", true},
		{"member", "client", "orthogonal", false},
		{"none", "", "orthogonal", false},
	} {
		t.Run(config.name, func(t *testing.T) {
			write(t, f.root, path, []byte(strings.Replace(base, "routing: orthogonal", "routing: "+config.routing, 1)))
			data := sampleTopology()
			data.InternetGateway = config.gateway
			if config.side {
				// ラボの外のネットワークを、幹のいちばん下のスイッチだけにつなぐ。
				data.Networks = append(data.Networks, labdata.Object{"id": "side", "name": "side", "cidr": "203.0.113.32/28", "in_lab": false})
				data.Addresses = append(data.Addresses, labdata.Object{"device": "switch", "network": "side", "ip": "203.0.113.33"})
			}
			cells := generateTopology(t, f.root, data)
			if _, found := cells["internet"]; found != (config.gateway != "") {
				t.Fatal("インターネットの雲の有無が違います")
			}
			if _, found := cells["line-device-switch-network-side"]; config.side && (!found || !strings.Contains(cells["network-side"].Style, "container=1")) {
				t.Fatal("スイッチから、ラボの外のネットワークの枠へ線を引いていません")
			}
			for _, cell := range cells {
				if cell.Source == "internet" && cell.Target != "device-"+config.gateway {
					t.Errorf("インターネットからの線の先が違います: %s", cell.Target)
				}
				if cell.Source != "" && config.routing == "straight" && (len(cell.Geometry.Points) > 0 || !strings.Contains(cell.Style, "noEdgeStyle=1")) {
					t.Errorf("直線の設定が線に反映されていません: %s", cell.ID)
				}
			}
			// 端末を出口にしたときは、雲から端末への線を draw.io に任せる。
			if config.gateway != "client" {
				assertLayout(t, cells)
			}
		})
	}
}

func absoluteGeometry(cells map[string]xmlCell, id string) xmlGeometry {
	area := cells[id].Geometry
	for parent := cells[id].Parent; parent != ""; parent = cells[parent].Parent {
		area.X += cells[parent].Geometry.X
		area.Y += cells[parent].Geometry.Y
	}
	return area
}

// assertLayout は、線がほかのアイコンや文字の上を通らないことと、
// 枠どうし・アイコンどうしが重ならず、アイコンが枠からはみ出さないことを確かめる。
func assertLayout(t *testing.T, cells map[string]xmlCell) {
	t.Helper()
	overlap := func(a, b xmlGeometry) bool {
		return a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
	}
	obstacles := make(map[string]xmlGeometry)
	frames := make(map[string]xmlGeometry)
	for id, cell := range cells {
		switch {
		case strings.Contains(cell.Style, "container=1"):
			frames[id] = absoluteGeometry(cells, id)
		case strings.HasPrefix(id, "device-"), strings.HasPrefix(id, "network-"), id == "internet":
			obstacles[id] = absoluteGeometry(cells, id)
		}
	}
	for _, group := range []map[string]xmlGeometry{obstacles, frames} {
		ids := slices.Sorted(maps.Keys(group))
		for i := range ids {
			for _, other := range ids[i+1:] {
				if overlap(group[ids[i]], group[other]) {
					t.Errorf("%s と %s が重なります", ids[i], other)
				}
			}
		}
	}
	for id, cell := range cells {
		if frame, found := frames[cell.Parent]; found {
			g := cell.Geometry
			if g.X < 0 || g.Y < 0 || g.X+g.Width > frame.Width || g.Y+g.Height > frame.Height {
				t.Errorf("%s が枠 %s からはみ出します", id, cell.Parent)
			}
		}
	}
	for _, edge := range cells {
		if edge.Source == "" || strings.Contains(edge.Style, "noEdgeStyle=1") {
			continue
		}
		source, target := absoluteGeometry(cells, edge.Source), absoluteGeometry(cells, edge.Target)
		path := append([]xmlPoint{{source.X + source.Width/2, source.Y + source.Height}}, edge.Geometry.Points...)
		path = append(path, xmlPoint{target.X + target.Width/2, target.Y})
		for i := 0; i+1 < len(path); i++ {
			a, b := path[i], path[i+1]
			if a.X != b.X && a.Y != b.Y {
				t.Errorf("%s の線が斜めになります（%v から %v）", edge.ID, a, b)
				continue
			}
			for id, box := range obstacles {
				if id != edge.Source && id != edge.Target &&
					min(a.X, b.X) < box.X+box.Width && max(a.X, b.X) > box.X && min(a.Y, b.Y) < box.Y+box.Height && max(a.Y, b.Y) > box.Y {
					t.Errorf("%s の線が %s と重なります", edge.ID, id)
				}
			}
		}
	}
}

func TestTopologySettingsAndCheck(t *testing.T) {
	f := newFixture(t)
	f.network["internet_gateway"] = "sample-router"
	f.network["networks"] = append(f.network["networks"].([]labdata.Object),
		labdata.Object{"id": "sample-side", "name": "別のネットワーク", "cidr": "198.51.100.0/24", "gateway": nil, "dhcp_server": nil, "vlan": 50, "in_lab": true})
	f.network["addresses"] = append(f.network["addresses"].([]labdata.Object),
		labdata.Object{"device": "sample-router", "network": "sample-side", "ip": "unknown"})
	f.save(t)
	const stylePath = "data/topology-style.yml"
	defaults := read(t, f.root, stylePath)
	if _, err := generate(f.root, false); err != nil {
		t.Fatal(err)
	}
	write(t, f.root, topology.Path, []byte("stale\n"))
	differences, err := generate(f.root, true)
	if err != nil || !slices.Equal(differences, []string{topology.Path}) {
		t.Fatalf("%v %v", differences, err)
	}
	if !bytes.Equal(read(t, f.root, topology.Path), []byte("stale\n")) {
		t.Error("--check が図を書き換えました")
	}
	for _, invalid := range []struct{ from, to, message string }{
		{"name_size: 12", "name_size: 0", "data/topology-style.yml: typography.name_size: 下限を下回っています"},
		{"  networks:\n    - fill: \"#F2F8E6\"\n      border: \"#86B26E\"\n    - fill: \"#FCEEE4\"\n      border: \"#E08A56\"\n", "  networks: []\n",
			"data/topology-style.yml: colors.networks: 項目が足りません"},
	} {
		changed := bytes.Replace(defaults, []byte(invalid.from), []byte(invalid.to), 1)
		if bytes.Equal(changed, defaults) {
			t.Fatalf("試験用の設定を書き換えられません: %s", invalid.from)
		}
		write(t, f.root, stylePath, changed)
		_, err = generate(f.root, false)
		expectErrors(t, err, invalid.message)
		if !bytes.Equal(read(t, f.root, topology.Path), []byte("stale\n")) {
			t.Error("設定の検査が失敗した後に図を書き換えました")
		}
	}
	for _, dashed := range []bool{true, false} {
		replacements := []string{"ip: true", "ip: false", "vlan: true", "vlan: false", "routing: orthogonal", "routing: straight",
			"label: 要確認", "label: 未調査", "icon: \"#6A4C9C\"", "icon: \"#123456\""}
		if !dashed {
			replacements = append(replacements, "\n  dashed: true", "\n  dashed: false")
		}
		write(t, f.root, stylePath, []byte(strings.NewReplacer(replacements...).Replace(string(defaults))))
		if _, err := generate(f.root, false); err != nil {
			t.Fatal(err)
		}
		cells := parseDiagram(t, read(t, f.root, topology.Path))
		if cell := cells["device-sample-router"]; !strings.Contains(cell.Style, "fillColor=#123456") || strings.Contains(cell.Value, "192.0.2.1") {
			t.Errorf("変更した色と IP の表示が図に反映されていません: %v", cell)
		}
		if cell := cells["network-sample-side"]; strings.Contains(cell.Value, "VLAN") || strings.Contains(cell.Value, "DHCP") || strings.Contains(cell.Value, "GW ") {
			t.Errorf("非表示の項目が図にあります: %v", cell)
		}
		edge := cells["line-device-sample-router-network-sample-side"]
		if strings.Contains(edge.Style, "dashed=1") != dashed || !strings.Contains(edge.Style, "noEdgeStyle=1") {
			t.Errorf("dashed=%v: 変更した線種が図に反映されていません: %v", dashed, edge)
		}
		if legend, found := cells["legend-unknown-label"]; found != dashed || (dashed && legend.Value != "未調査") {
			t.Errorf("dashed=%v: 凡例が設定と合いません: %v", dashed, legend)
		}
	}
}

func TestInternetGatewayReferencesDeclaredDevice(t *testing.T) {
	f := newFixture(t)
	f.network["internet_gateway"] = "missing"
	f.save(t)
	_, err := labdata.Load(f.root)
	expectErrors(t, err, "internet_gateway が機器一覧にありません")
	f.network["internet_gateway"] = nil
	f.save(t)
	if _, err := labdata.Load(f.root); err != nil {
		t.Fatal(err)
	}
}
