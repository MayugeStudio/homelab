package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
	"homelab/tools/internal/labdata"
	"homelab/tools/internal/repo"
)

type fixture struct {
	root                         string
	hardware, network, inventory labdata.Object
}

const fixtureTopologyStyle = `colors:
  background: "#FFFFFF"
  text: "#222222"
  detail: "#525B56"
  icon: "#6A4C9C"
  line: "#4472C4"
  outside_fill: "#EEEEEE"
  outside_border: none
  networks:
    - fill: "#F2F8E6"
      border: "#86B26E"
    - fill: "#FCEEE4"
      border: "#E08A56"
typography:
  font_family: "sans-serif"
  name_size: 12
  detail_size: 10
layout:
  padding: 16
  gap: 24
  row_gap: 64
  corner_radius: 8
lines:
  routing: orthogonal
  width: 1
  frame_width: 1
show:
  ip: true
  cidr: true
  vlan: true
  gateway: true
  dhcp: true
  role: false
unknown:
  label: 要確認
  dashed: true
`

func write(t *testing.T, root, path string, content []byte) {
	t.Helper()
	file := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content, 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"hardware", "network", "inventory", "topology-style"} {
		path := "data/schema/" + name + ".json"
		write(t, root, path, read(t, repo.Root(), path))
	}
	write(t, root, "data/topology-style.yml", []byte(fixtureTopologyStyle))
	return fixture{
		root: root,
		hardware: labdata.Object{"devices": []labdata.Object{{
			"id": "sample-router", "name": "試験機 | A", "category": "router", "role": "試験用",
			"vendor": "unknown", "model": "unknown", "cpu": nil, "memory": nil, "storage": nil,
			"interfaces": "unknown", "os": "unknown", "status": "active", "in_lab": true,
		}}},
		network: labdata.Object{
			"networks": []labdata.Object{{"id": "sample-net", "name": "試験 LAN", "cidr": "192.0.2.0/24", "vlan": nil,
				"gateway": "192.0.2.1", "dhcp_server": "sample-router", "in_lab": true}},
			"addresses": []labdata.Object{{"device": "sample-router", "network": "sample-net", "ip": "192.0.2.1"}},
		},
		inventory: labdata.Object{"all": labdata.Object{"children": labdata.Object{"ios": labdata.Object{"hosts": labdata.Object{
			"sample-router": labdata.Object{"ansible_host": "192.0.2.1"},
		}}}}},
	}
}

func (f fixture) save(t *testing.T) {
	t.Helper()
	for path, data := range map[string]labdata.Object{"data/hardware.yml": f.hardware, "data/network.yml": f.network, "inventory/hosts.yml": f.inventory} {
		content, err := yaml.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		write(t, f.root, path, content)
	}
}

func expectErrors(t *testing.T, err error, messages ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("検査が通った")
	}
	for _, message := range messages {
		if !strings.Contains(err.Error(), message) {
			t.Errorf("%q がありません: %v", message, err)
		}
	}
}

func TestValidateAndGenerate(t *testing.T) {
	f := newFixture(t)
	f.save(t)
	data, err := labdata.Load(f.root)
	if err != nil {
		t.Fatal(err)
	}
	expected := labdata.Data{Devices: f.hardware["devices"].([]labdata.Object), Networks: f.network["networks"].([]labdata.Object), Addresses: f.network["addresses"].([]labdata.Object)}
	if !reflect.DeepEqual(data, expected) {
		t.Fatalf("%#v", data)
	}
	generateAndCompare := func(check bool, expected ...string) {
		t.Helper()
		differences, err := generate(f.root, check)
		if err != nil || !reflect.DeepEqual(differences, expected) {
			t.Fatalf("差分 %v、エラー %v", differences, err)
		}
	}
	generateAndCompare(false)
	const hbom = "docs/generated/hbom.md"
	const plan = "docs/generated/ip-plan.md"
	original := [][]byte{read(t, f.root, hbom), read(t, f.root, plan)}
	for _, content := range original {
		if !bytes.HasSuffix(content, []byte{'\n'}) || bytes.ContainsRune(content, '\r') {
			t.Fatal("改行が LF ではありません")
		}
	}
	for _, text := range []string{"要確認 **4 件**", "試験機 \\| A"} {
		if !bytes.Contains(original[0], []byte(text)) {
			t.Fatalf("%q がありません", text)
		}
	}
	generateAndCompare(true)
	generateAndCompare(false)
	for i, path := range []string{hbom, plan} {
		if !bytes.Equal(original[i], read(t, f.root, path)) {
			t.Fatalf("%s の内容が変わりました", path)
		}
	}
	stale := []byte("stale\n")
	write(t, f.root, plan, stale)
	generateAndCompare(true, plan)
	if !bytes.Equal(stale, read(t, f.root, plan)) {
		t.Fatal("--check がファイルを書き換えました")
	}
}

func TestSemanticErrors(t *testing.T) {
	f := newFixture(t)
	devices := f.hardware["devices"].([]labdata.Object)
	f.hardware["devices"] = append(devices, devices[0])
	networks := f.network["networks"].([]labdata.Object)
	networks[0]["gateway"], networks[0]["dhcp_server"] = "198.51.100.1", "missing"
	f.network["networks"] = append(networks, networks[0])
	f.network["addresses"] = append(f.network["addresses"].([]labdata.Object),
		labdata.Object{"device": "ghost", "network": "absent", "ip": "192.0.2.1"},
		labdata.Object{"device": "sample-router", "network": "sample-net", "ip": "198.51.100.1"})
	hosts := f.inventory["all"].(labdata.Object)["children"].(labdata.Object)["ios"].(labdata.Object)["hosts"].(labdata.Object)
	hosts["missing"] = labdata.Object{"ansible_host": "203.0.113.1"}
	f.save(t)
	_, err := generate(f.root, false)
	if _, stat := os.Stat(filepath.Join(f.root, "docs")); !os.IsNotExist(stat) {
		t.Fatal("出力が作られました")
	}
	expectErrors(t, err, "機器 ID が重複", "ネットワーク sample-net の ID が重複", "ゲートウェイが CIDR の範囲外",
		"DHCP サーバーが機器一覧にありません", "機器が存在しません", "ネットワークが存在しません",
		"固定 IP が重複", "IP アドレスが CIDR の範囲外", "が機器一覧にありません", "ansible_host が固定 IP と一致しません")
}

func TestSchemaAndDuplicateKeys(t *testing.T) {
	f := newFixture(t)
	f.hardware["devices"].([]labdata.Object)[0]["in_lab"] = "unknown"
	f.save(t)
	_, err := labdata.Load(f.root)
	expectErrors(t, err, "in_lab: 値の型")
	write(t, f.root, "inventory/hosts.yml", []byte("all: {}\nall: {}\n"))
	_, err = labdata.Load(f.root)
	expectErrors(t, err, "2 行目のキーが重複")
}

func TestYAML11Numbers(t *testing.T) {
	f := newFixture(t)
	f.save(t)
	network := string(read(t, f.root, "data/network.yml"))
	for _, value := range []string{"1e1", "1.0e1", "0o12", "08"} {
		t.Run(value, func(t *testing.T) {
			write(t, f.root, "data/network.yml", []byte(strings.Replace(network, "vlan: null", "vlan: "+value, 1)))
			decoded, _, err := labdata.ReadYAML(f.root, "data/network.yml")
			if err != nil {
				t.Fatal(err)
			}
			net := decoded.(labdata.Object)["networks"].([]any)[0].(labdata.Object)
			if net["vlan"] != value {
				t.Fatalf("vlan = %#v、期待値 %q", net["vlan"], value)
			}
			_, err = labdata.Load(f.root)
			expectErrors(t, err, "networks.0.vlan: スキーマと一致しません")
		})
	}
	for _, value := range []string{"10", "012", "0xA", "1.0e+1", "!!float 1e1"} {
		t.Run(value, func(t *testing.T) {
			write(t, f.root, "data/network.yml", []byte(strings.Replace(network, "vlan: null", "vlan: "+value, 1)))
			if _, err := labdata.Load(f.root); err != nil {
				t.Fatal(err)
			}
		})
	}
	// YAML 1.1 では 60 進数の数になる値は、引用符で囲むか、10 進数で書いてもらう。
	line := strings.Count(network[:strings.Index(network, "vlan: null")], "\n") + 1
	for _, value := range []string{"1:30", "1:30.5", "-1:30", "190:20:30", "12:30:00", "1:5", "1_2:30", "0:30.5"} {
		t.Run(value, func(t *testing.T) {
			write(t, f.root, "data/network.yml", []byte(strings.Replace(network, "vlan: null", "vlan: "+value, 1)))
			_, err := labdata.Load(f.root)
			expectErrors(t, err, "data/network.yml: "+strconv.Itoa(line)+" 行目の "+value+" は 60 進数の数とも読めます")
		})
	}
	// 60 進数の形に合わない値と、引用符やタグで文字列にした値は、文字列のまま読む。
	for value, text := range map[string]string{"01:30": "01:30", "1:60": "1:60", "0:30": "0:30", `"1:30"`: "1:30", "!!str 1:30": "1:30"} {
		t.Run(value, func(t *testing.T) {
			write(t, f.root, "data/network.yml", []byte(strings.Replace(network, "vlan: null", "vlan: "+value, 1)))
			decoded, _, err := labdata.ReadYAML(f.root, "data/network.yml")
			if err != nil {
				t.Fatal(err)
			}
			if vlan := decoded.(labdata.Object)["networks"].([]any)[0].(labdata.Object)["vlan"]; vlan != text {
				t.Fatalf("vlan = %#v、期待値 %q", vlan, text)
			}
		})
	}
}

func TestBadCIDRAndIP(t *testing.T) {
	f := newFixture(t)
	f.network["networks"].([]labdata.Object)[0]["cidr"] = "192.0.2.1/24"
	f.network["addresses"].([]labdata.Object)[0]["ip"] = "要確認"
	f.save(t)
	_, err := labdata.Load(f.root)
	expectErrors(t, err, "CIDR は IPv4", "dhcp、unknown、または IPv4")
}
