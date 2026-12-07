package main

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strings"
	"testing"

	"homelab/tools/internal/labdata"
	"homelab/tools/internal/repo"
	"homelab/tools/internal/topology"
)

type xmlCell struct {
	ID       string `xml:"id,attr"`
	Value    string `xml:"value,attr"`
	Style    string `xml:"style,attr"`
	Parent   string `xml:"parent,attr"`
	Source   string `xml:"source,attr"`
	Target   string `xml:"target,attr"`
	Geometry struct {
		Y      int `xml:"y,attr"`
		Height int `xml:"height,attr"`
	} `xml:"mxGeometry"`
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
			if !strings.Contains(cells[id].Value, value["name"].(string)) {
				t.Errorf("図に名前がありません: %s", id)
			}
		}
	}
	for id, name := range map[string]string{"1": "枠・凡例", "layer-main": "機器とネットワーク", "layer-edges": "接続線"} {
		if cells[id].Value != name {
			t.Errorf("レイヤー %s がありません", name)
		}
	}
	if cells["device-home-router"].Parent != "network-home-lan" || cells["device-c3560"].Parent != "zone-lab" ||
		cells["network-home-lan"].Parent != "zone-outside" || cells["device-proxmox-next"].Parent != "zone-outside" {
		t.Error("機器またはネットワークの枠が違います")
	}
	var uncertain []string
	internetConnected := false
	for _, cell := range cells {
		if cell.Source == "internet" && cell.Target == "device-home-router" {
			internetConnected = true
		}
		if cell.Source == "device-c3560" && strings.Contains(cell.Style, "dashed=1") {
			uncertain = append(uncertain, cell.Target)
		}
	}
	slices.Sort(uncertain)
	if !internetConnected || !slices.Equal(uncertain, []string{"network-clients", "network-servers"}) {
		t.Fatalf("インターネットへの接続または未確認の接続が違います: %v", uncertain)
	}
	if !strings.Contains(cells["device-c3560"].Value, "要確認") || strings.Contains(cells["network-servers"].Value, "DHCP") {
		t.Error("unknown と null の表示が違います")
	}
	for _, row := range []struct{ upper, lower string }{
		{"device-mikrotik-hex", "network-transit"}, {"network-transit", "device-c3560"}, {"device-c3560", "network-clients"},
	} {
		upper, lower := cells[row.upper].Geometry, cells[row.lower].Geometry
		if upper.Y+upper.Height >= lower.Y {
			t.Errorf("接続をたどる順に並んでいません: %v", row)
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
