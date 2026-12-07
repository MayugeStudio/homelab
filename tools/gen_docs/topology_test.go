package main

import (
	"bytes"
	"encoding/xml"
	"maps"
	"math"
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
	for _, item := range []struct {
		prefix string
		fields []labdata.Object
	}{{"device-", data.Devices}, {"network-", data.Networks}} {
		for _, value := range item.fields {
			id := item.prefix + value["id"].(string)
			if _, found := cells[id]; !found {
				t.Errorf("図にセルがありません: %s", id)
			}
		}
	}
	for id, name := range map[string]string{"1": "枠・凡例", "layer-main": "機器とネットワーク", "layer-edges": "接続線"} {
		if cells[id].Value != name {
			t.Errorf("レイヤー %s がありません", name)
		}
	}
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

func TestTopologyMultihomedDevice(t *testing.T) {
	cells := generateTopology(t, newFixture(t).root, sampleTopology())
	if cells["device-gateway"].Parent != "network-wan" || cells["device-switch"].Parent != "zone-lab" ||
		cells["network-wan"].Parent != "zone-outside" || cells["device-spare"].Parent != "zone-outside" ||
		cells["device-client"].Parent != "network-users" {
		t.Error("機器またはネットワークの枠が違います")
	}
	client := cells["device-client"].Value
	if !strings.Contains(client, "wan  DHCP") || !strings.Contains(client, "users  DHCP") {
		t.Errorf("端末の接続先がありません: %s", client)
	}
	var uncertain []string
	internetConnected := false
	for _, cell := range cells {
		if cell.Source == "internet" && cell.Target == "device-gateway" {
			internetConnected = true
		}
		if cell.Source == "device-switch" && strings.Contains(cell.Style, "dashed=1") {
			uncertain = append(uncertain, cell.Target)
		}
		if cell.Source == "device-client" || cell.Target == "device-client" {
			t.Errorf("端末の接続が線で描かれています: %s", cell.ID)
		}
	}
	slices.Sort(uncertain)
	if !internetConnected || !slices.Equal(uncertain, []string{"network-servers", "network-users"}) {
		t.Fatalf("インターネットへの接続または未確認の接続が違います: %v", uncertain)
	}
	if !strings.Contains(cells["device-switch"].Value, "要確認") || strings.Contains(cells["network-servers"].Value, "DHCP") {
		t.Error("unknown と null の表示が違います")
	}
	ordered := []string{"network-wan", "device-router", "network-transit", "device-switch", "network-users"}
	for i := 0; i+1 < len(ordered); i++ {
		upper, lower := absoluteGeometry(cells, ordered[i]), absoluteGeometry(cells, ordered[i+1])
		if upper.Y+upper.Height >= lower.Y {
			t.Errorf("接続をたどる順に並んでいません: %s, %s", ordered[i], ordered[i+1])
		}
	}
	assertClearConnections(t, cells, 16, "")
}

// 縦に並ぶ箱を結ぶ線は、箱の幅によらず、折れ曲がらずにまっすぐ通る。
func TestTopologyStackedLinesAreStraight(t *testing.T) {
	root := newFixture(t).root
	stacked := map[[2]string]bool{
		{"device-router", "network-wan"}: true, {"device-router", "network-transit"}: true,
		{"device-switch", "network-transit"}: true,
	}
	for length := 1; length <= 30; length++ {
		data := sampleTopology()
		for _, device := range data.Devices {
			if device["id"] == "router" {
				device["name"] = strings.Repeat("あ", length)
			}
		}
		cells := generateTopology(t, root, data)
		found := 0
		for _, edge := range cells {
			if !stacked[[2]string{edge.Source, edge.Target}] {
				continue
			}
			found++
			start, end := edgeX(t, cells, edge, edge.Source, "exit"), edgeX(t, cells, edge, edge.Target, "entry")
			if math.Abs(start-end) > 0.01 {
				t.Errorf("名前の長さ %d: %s → %s の線が曲がります（%.2f と %.2f）", length, edge.Source, edge.Target, start, end)
			}
		}
		if found != len(stacked) {
			t.Fatalf("名前の長さ %d: 縦に並ぶ線が %d 本しかありません", length, found)
		}
	}
}

func edgeX(t *testing.T, cells map[string]xmlCell, edge xmlCell, id, key string) float64 {
	t.Helper()
	area := absoluteGeometry(cells, id)
	_, rest, _ := strings.Cut(edge.Style, key+"X=")
	value, _, _ := strings.Cut(rest, ";")
	ratio, err := strconv.ParseFloat(value, 64)
	if err != nil {
		t.Fatalf("%s の接続位置を読めません: %s", edge.ID, edge.Style)
	}
	return float64(area.X) + float64(area.Width)*ratio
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

func TestTopologyInternetRoute(t *testing.T) {
	f := newFixture(t)
	const path = "data/topology-style.yml"
	base := string(read(t, f.root, path))
	for _, config := range []struct {
		name, gateway, routing string
		padding                int
	}{
		{"outside", "gateway", "orthogonal", 16},
		{"straight", "gateway", "straight", 8},
		{"inside", "router", "orthogonal", 16},
		{"inside-member", "client", "straight", 8},
	} {
		t.Run(config.name, func(t *testing.T) {
			settings := strings.NewReplacer("routing: orthogonal", "routing: "+config.routing,
				"padding: 16", "padding: "+strconv.Itoa(config.padding)).Replace(base)
			write(t, f.root, path, []byte(settings))
			data := sampleTopology()
			data.InternetGateway = config.gateway
			cells := generateTopology(t, f.root, data)
			if config.gateway == "gateway" && cells["device-gateway"].Geometry.X >= cells["device-peer"].Geometry.X {
				t.Error("出口の機器が枠の先頭にありません")
			}
			if config.name == "inside" || config.name == "inside-member" {
				for _, edge := range cells {
					if edge.Source == "internet" {
						outside := absoluteGeometry(cells, "zone-outside")
						assertClearRoute(t, cells, edge, map[string]xmlGeometry{"zone-outside": outside})
					}
				}
			}
			assertClearConnections(t, cells, config.padding, "internet")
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

func assertClearConnections(t *testing.T, cells map[string]xmlCell, padding int, source string) {
	t.Helper()
	obstacles := make(map[string]xmlGeometry)
	for id, cell := range cells {
		area := absoluteGeometry(cells, id)
		switch {
		case strings.HasPrefix(id, "device-"):
			obstacles[id] = area
		case strings.HasPrefix(id, "network-"), strings.HasPrefix(id, "zone-"):
			// 試験の名前はセル ID と同じ。枠の見出しの幅と高さには余裕を持たせる。
			area.X += padding - 2
			area.Y += padding / 2
			area.Width = 12 * len(strings.SplitN(id, "-", 2)[1])
			area.Height = 18
			obstacles[id] = area
			if strings.HasPrefix(id, "network-") {
				obstacles[id+"-frame"] = absoluteGeometry(cells, cell.ID)
			}
		}
	}
	for _, edge := range cells {
		if edge.Source == "" || edge.Target == "" || (source != "" && edge.Source != source) {
			continue
		}
		clearance := maps.Clone(obstacles)
		for _, terminal := range []string{edge.Source, edge.Target} {
			delete(clearance, terminal)
			// 端点の属する枠に線が入るのは正常。枠の見出しは検査に残す。
			delete(clearance, cells[terminal].Parent+"-frame")
			delete(clearance, terminal+"-frame")
		}
		assertClearRoute(t, cells, edge, clearance)
	}
}

func assertClearRoute(t *testing.T, cells map[string]xmlCell, edge xmlCell, obstacles map[string]xmlGeometry) {
	t.Helper()
	port := func(id, key string) xmlPoint {
		area := absoluteGeometry(cells, id)
		ratio := func(axis string) float64 {
			_, rest, _ := strings.Cut(edge.Style, key+axis+"=")
			value, _, _ := strings.Cut(rest, ";")
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatalf("%s の接続位置を読めません: %s", edge.ID, edge.Style)
			}
			return n
		}
		return xmlPoint{area.X + int(float64(area.Width)*ratio("X")), area.Y + int(float64(area.Height)*ratio("Y"))}
	}
	start, end := port(edge.Source, "exit"), port(edge.Target, "entry")
	points := []xmlPoint{start}
	if len(edge.Geometry.Points) > 0 {
		points = append(points, edge.Geometry.Points...)
	}
	points = append(points, end)
	for i := 0; i+1 < len(points); i++ {
		a, b := points[i], points[i+1]
		// 折れ点のない直交線は、Draw.io が通りうる端点間の範囲を検査する。
		for id, box := range obstacles {
			if min(a.X, b.X) < box.X+box.Width && max(a.X, b.X) > box.X &&
				min(a.Y, b.Y) < box.Y+box.Height && max(a.Y, b.Y) > box.Y {
				t.Errorf("%s → %s の線が %s と重なります", edge.Source, edge.Target, id)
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
	invalid := bytes.Replace(defaults, []byte("name_size: 12"), []byte("name_size: 0"), 1)
	write(t, f.root, stylePath, invalid)
	_, err = generate(f.root, false)
	expectErrors(t, err, "data/topology-style.yml: typography.name_size: 下限を下回っています")
	if !bytes.Equal(read(t, f.root, topology.Path), []byte("stale\n")) {
		t.Error("設定の検査が失敗した後に図を書き換えました")
	}
	settings := strings.NewReplacer("ip: true", "ip: false", "vlan: true", "vlan: false",
		"routing: orthogonal", "routing: straight", "label: 要確認", "label: 未調査", "\n  dashed: true", "\n  dashed: false",
		"device_fill: \"#FFFFFF\"", "device_fill: \"#E0FBFF\"").Replace(string(defaults))
	write(t, f.root, stylePath, []byte(settings))
	if _, err := generate(f.root, false); err != nil {
		t.Fatal(err)
	}
	cells := parseDiagram(t, read(t, f.root, topology.Path))
	if cell := cells["device-sample-router"]; !strings.Contains(cell.Style, "fillColor=#E0FBFF") ||
		strings.Contains(cell.Value, "192.0.2.1") || !strings.Contains(cell.Value, "未調査") {
		t.Errorf("変更した色、IP の表示、未確認の表示名が図に反映されていません: %v", cell)
	}
	if cell := cells["network-sample-side"]; strings.Contains(cell.Value, "VLAN") || strings.Contains(cell.Value, "DHCP") || strings.Contains(cell.Value, "GW ") {
		t.Errorf("非表示の項目が図にあります: %v", cell)
	}
	for _, cell := range cells {
		if cell.Target == "network-sample-side" && (strings.Contains(cell.Style, "dashed=1") || !strings.Contains(cell.Style, "noEdgeStyle=1")) {
			t.Errorf("変更した線種が図に反映されていません: %v", cell)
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
