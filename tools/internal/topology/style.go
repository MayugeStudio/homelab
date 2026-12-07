package topology

import (
	"errors"
	"strings"

	"homelab/tools/internal/labdata"
)

const stylePath = "data/topology-style.yml"

type style struct {
	Colors struct {
		Background    string
		Text          string
		Detail        string
		DeviceFill    string `yaml:"device_fill"`
		DeviceBorder  string `yaml:"device_border"`
		OutsideFill   string `yaml:"outside_fill"`
		OutsideBorder string `yaml:"outside_border"`
		LabFill       string `yaml:"lab_fill"`
		LabBorder     string `yaml:"lab_border"`
		NetworkFill   string `yaml:"network_fill"`
		NetworkBorder string `yaml:"network_border"`
		Line          string
	}
	Typography struct {
		FontFamily string `yaml:"font_family"`
		NameSize   int    `yaml:"name_size"`
		DetailSize int    `yaml:"detail_size"`
	}
	Layout struct {
		Padding      int
		Gap          int
		RowGap       int `yaml:"row_gap"`
		CornerRadius int `yaml:"corner_radius"`
	}
	Lines struct {
		Routing    string
		Width      int
		FrameWidth int  `yaml:"frame_width"`
		LabDashed  bool `yaml:"lab_dashed"`
	}
	Show    struct{ IP, CIDR, VLAN, Gateway, DHCP, Role bool }
	Unknown struct {
		Label  string
		Dashed bool
	}
}

func loadStyle(root string) (style, error) {
	var settings style
	value, yaml, err := labdata.ReadYAML(root, stylePath)
	if err != nil {
		return settings, err
	}
	if messages := labdata.ValidateSchema(root, stylePath, "topology-style", value); len(messages) > 0 {
		return settings, errors.New(strings.Join(messages, "\n"))
	}
	if err := yaml.Decode(&settings); err != nil {
		return settings, errors.New(stylePath + ": 見た目の設定を読み込めません")
	}
	settings.Layout.Padding = grid(settings.Layout.Padding)
	settings.Layout.Gap = grid(settings.Layout.Gap)
	settings.Layout.RowGap = grid(settings.Layout.RowGap)
	return settings, nil
}
