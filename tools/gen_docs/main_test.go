package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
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
	for _, name := range []string{"hardware", "network", "inventory"} {
		path := "data/schema/" + name + ".json"
		write(t, root, path, read(t, repo.Root(), path))
	}
	for _, path := range []string{"data/topology-style.yml", "data/schema/topology-style.json"} {
		write(t, root, path, read(t, repo.Root(), path))
	}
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

func TestBadCIDRAndIP(t *testing.T) {
	f := newFixture(t)
	f.network["networks"].([]labdata.Object)[0]["cidr"] = "192.0.2.1/24"
	f.network["addresses"].([]labdata.Object)[0]["ip"] = "要確認"
	f.save(t)
	_, err := labdata.Load(f.root)
	expectErrors(t, err, "CIDR は IPv4", "dhcp、unknown、または IPv4")
}
