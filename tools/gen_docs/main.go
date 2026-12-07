package main

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"homelab/tools/internal/cli"
	"homelab/tools/internal/labdata"
	"homelab/tools/internal/repo"
	"homelab/tools/internal/topology"
)

//go:embed *.md.tmpl
var markdown embed.FS

var templates = template.Must(template.New("").Funcs(template.FuncMap{"cell": cell}).ParseFS(markdown, "*.md.tmpl"))

func cell(value any) string {
	switch value {
	case nil:
		return "—"
	case "unknown":
		return "要確認"
	case true:
		return "ラボ内"
	case false:
		return "ラボ外"
	}
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "\\\\", "|", "\\|", "\r\n", "<br>", "\n", "<br>", "\r", "<br>").Replace(fmt.Sprint(value))
}

type deviceStatus struct {
	Label   string
	Devices []labdata.Object
}

type hardwarePage struct {
	Total, Unknown int
	Breakdown      string
	Statuses       []*deviceStatus
}

func hardwareDocument(data labdata.Data) hardwarePage {
	active := &deviceStatus{Label: "稼働中"}
	planned := &deviceStatus{Label: "導入予定"}
	retired := &deviceStatus{Label: "引退"}
	statuses := map[string]*deviceStatus{"active": active, "planned": planned, "retired": retired}
	page := hardwarePage{Total: len(data.Devices), Statuses: []*deviceStatus{active, planned, retired}}
	for _, device := range data.Devices {
		status := statuses[device["status"].(string)]
		status.Devices = append(status.Devices, device)
		for _, value := range device {
			if value == "unknown" {
				page.Unknown++
			}
		}
	}
	var counts []string
	for _, status := range page.Statuses {
		counts = append(counts, fmt.Sprintf("%s %d 台", status.Label, len(status.Devices)))
	}
	page.Breakdown = strings.Join(counts, "、")
	return page
}

type networkSection struct {
	Network   labdata.Object
	DHCP      any
	Addresses []labdata.Object
}

type networkPage struct {
	Networks []*networkSection
	Names    map[string]string
}

func networkDocument(data labdata.Data) networkPage {
	page := networkPage{Names: make(map[string]string)}
	sections := make(map[string]*networkSection)
	for _, device := range data.Devices {
		page.Names[device["id"].(string)] = device["name"].(string)
	}
	for _, network := range data.Networks {
		section := &networkSection{Network: network, DHCP: network["dhcp_server"]}
		if server, ok := section.DHCP.(string); ok {
			if name, exists := page.Names[server]; exists {
				section.DHCP = name
			}
		}
		page.Networks = append(page.Networks, section)
		sections[network["id"].(string)] = section
	}
	for _, address := range data.Addresses {
		section := sections[address["network"].(string)]
		section.Addresses = append(section.Addresses, address)
	}
	return page
}

func generate(root string, check bool) ([]string, error) {
	data, err := labdata.Load(root)
	if err != nil {
		return nil, err
	}
	type output struct {
		path  string
		bytes []byte
	}
	var outputs []output
	for _, document := range []struct {
		name string
		page any
	}{
		{"hbom.md", hardwareDocument(data)}, {"ip-plan.md", networkDocument(data)},
	} {
		var content bytes.Buffer
		if err := templates.ExecuteTemplate(&content, document.name+".tmpl", document.page); err != nil {
			return nil, err
		}
		outputs = append(outputs, output{"docs/generated/" + document.name, content.Bytes()})
	}
	diagram, err := topology.Generate(root, data)
	if err != nil {
		return nil, err
	}
	outputs = append(outputs, output{topology.Path, diagram})
	var differences []string
	for _, file := range outputs {
		path := filepath.Join(root, file.path)
		if check {
			current, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) && repo.IsFile(path) {
				return nil, err
			}
			if err != nil || !bytes.Equal(current, file.bytes) {
				differences = append(differences, file.path)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(path, file.bytes, 0644); err != nil {
				return nil, err
			}
		}
	}
	return differences, nil
}

func main() {
	command := cli.Command{Name: "gen_docs", Description: "正本から Markdown と構成図を生成する", Options: []cli.Option{{Name: "--check", Help: "生成済みのファイルとの差分を調べる"}}}
	args, code := command.Parse(os.Args[1:], os.Stdout, os.Stderr)
	if code >= 0 {
		os.Exit(code)
	}
	differences, err := generate(repo.Root(), args.Flags["--check"])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, path := range differences {
		fmt.Fprintf(os.Stderr, "生成結果と異なります: %s\n", path)
	}
	if len(differences) > 0 {
		os.Exit(1)
	}
}
