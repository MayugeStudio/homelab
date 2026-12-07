package topology

import (
	"encoding/xml"
	"fmt"
	"html"
	"strconv"
	"strings"

	"homelab/tools/internal/labdata"
)

const Path = "docs/diagrams/topology.drawio"

const (
	frames  = "1"
	objects = "layer-main"
	edges   = "layer-edges"
)

type geometry struct {
	X         int        `xml:"x,attr,omitempty"`
	Y         int        `xml:"y,attr,omitempty"`
	Width     int        `xml:"width,attr,omitempty"`
	Height    int        `xml:"height,attr,omitempty"`
	Relative  string     `xml:"relative,attr,omitempty"`
	As        string     `xml:"as,attr"`
	Points    *waypoints `xml:"Array,omitempty"`
	Endpoints []point    `xml:"mxPoint,omitempty"`
}

type point struct {
	X  int    `xml:"x,attr"`
	Y  int    `xml:"y,attr"`
	As string `xml:"as,attr,omitempty"`
}

type waypoints struct {
	As     string  `xml:"as,attr"`
	Points []point `xml:"mxPoint"`
}

type cell struct {
	ID       string    `xml:"id,attr"`
	Value    string    `xml:"value,attr,omitempty"`
	Style    string    `xml:"style,attr,omitempty"`
	Vertex   string    `xml:"vertex,attr,omitempty"`
	Edge     string    `xml:"edge,attr,omitempty"`
	Parent   string    `xml:"parent,attr,omitempty"`
	Source   string    `xml:"source,attr,omitempty"`
	Target   string    `xml:"target,attr,omitempty"`
	Geometry *geometry `xml:"mxGeometry,omitempty"`
}

type graph struct {
	DX         int    `xml:"dx,attr"`
	DY         int    `xml:"dy,attr"`
	Grid       int    `xml:"grid,attr"`
	GridSize   int    `xml:"gridSize,attr"`
	Page       int    `xml:"page,attr"`
	Background string `xml:"background,attr"`
	Cells      []cell `xml:"root>mxCell"`
}

type page struct {
	ID    string `xml:"id,attr"`
	Name  string `xml:"name,attr"`
	Graph graph  `xml:"mxGraphModel"`
}

type file struct {
	XMLName xml.Name `xml:"mxfile"`
	Host    string   `xml:"host,attr"`
	Page    page     `xml:"diagram"`
}

type drawing struct {
	style
	cells    []cell
	position map[string]rect
	parents  map[string]string
}

func Generate(root string, data labdata.Data) ([]byte, error) {
	settings, err := loadStyle(root)
	if err != nil {
		return nil, err
	}
	diagram := settings.arrange(data)
	d := drawing{style: settings, position: make(map[string]rect), parents: make(map[string]string), cells: []cell{
		{ID: "0"},
		{ID: frames, Value: "枠・凡例", Parent: "0"},
		{ID: objects, Value: "機器とネットワーク", Parent: "0"},
		{ID: edges, Value: "接続線", Parent: "0"},
	}}
	firstY := settings.Layout.Padding
	cloud := &box{id: internet, name: "インターネット"}
	if diagram.gateway != "" {
		cloud.area = settings.size(cloud, 192)
		cloud.area.h = max(cloud.area.h, 72)
		firstY += cloud.area.h + settings.Layout.RowGap
	}
	regions, width, bottom := settings.place(diagram, firstY)
	for _, region := range regions {
		d.addBox(region, objects, rect{})
	}
	if diagram.gateway != "" {
		d.addInternetEdge(cloud, diagram.gateway, firstY)
	}
	for _, link := range diagram.links {
		d.addEdge(link.device, link.network, link.uncertain)
	}
	if diagram.unknown && settings.Unknown.Dashed {
		d.addLegend(settings.Layout.Padding, grid(bottom-settings.Layout.RowGap/2))
	}
	model := graph{DX: width, DY: bottom, Grid: 1, GridSize: 8, Background: settings.Colors.Background, Cells: d.cells}
	output, err := xml.MarshalIndent(file{Host: "app.diagrams.net", Page: page{ID: "page-topology", Name: "ネットワーク構成", Graph: model}}, "", "  ")
	if err != nil {
		return nil, err
	}
	header := "<!-- 自動生成。編集は data/hardware.yml・data/network.yml・data/topology-style.yml へ。 -->\n"
	return append(append([]byte(header), output...), '\n'), nil
}

func (d *drawing) addInternetEdge(cloud *box, gatewayID string, firstY int) {
	padding := d.Layout.Padding
	gateway := d.position[gatewayID]
	parent := d.parents[gatewayID]
	outside := d.position["zone-outside"]
	targetY := gateway.y + gateway.h/2
	routing := d.edgeStyle(false)
	cloud.area.x, cloud.area.y = padding, padding
	var points []point
	if network, found := d.position[parent]; found && d.parents[parent] == "zone-outside" {
		// 枠の左の余白を通れるときは、雲をその真上に置く。
		lane := network.x + min(8, padding/2)
		zoneLabelRight := outside.x + padding + textWidth("ラボの外", d.Typography.NameSize) + 8
		if lane > zoneLabelRight && lane-cloud.area.w/2 >= padding {
			cloud.area.x = grid(lane - cloud.area.w/2)
			if d.Lines.Routing == "orthogonal" || cloud.area.centerX() == lane {
				points = []point{{X: lane, Y: network.y - 16}, {X: lane, Y: targetY}}
			}
		}
	}
	if len(points) == 0 {
		// すべての枠の左外側を通り、出口の機器の高さで右へ曲がる。
		cloud.area.x = padding
		lane := padding - 8
		turnY := firstY - d.Layout.RowGap/2
		points = []point{{X: cloud.area.centerX(), Y: turnY}, {X: lane, Y: turnY}, {X: lane, Y: targetY}}
		routing = "noEdgeStyle=1;" + d.lineStyle(false)
	}
	d.addBox(cloud, objects, rect{})
	d.addEdge(internet, gatewayID, false)
	edge := &d.cells[len(d.cells)-1]
	edge.Style = routing + "exitX=0.5;exitY=1;entryX=0;entryY=0.5;"
	edge.Geometry.Points = &waypoints{As: "points", Points: points}
}

func (d *drawing) addBox(b *box, parent string, origin rect) {
	fill, stroke := d.Colors.DeviceFill, d.Colors.DeviceBorder
	shape := ""
	align := ""
	dashed := b.uncertain && d.Unknown.Dashed
	switch {
	case b.id == internet:
		fill, stroke = d.Colors.OutsideFill, d.Colors.Line
		shape = "ellipse;shape=cloud;"
	case b.id == "zone-outside":
		fill, stroke = d.Colors.OutsideFill, d.Colors.OutsideBorder
		align = d.containerStyle()
	case b.id == "zone-lab":
		fill, stroke = d.Colors.LabFill, d.Colors.LabBorder
		align = d.containerStyle()
		dashed = d.Lines.LabDashed
	case strings.HasPrefix(b.id, "network-"):
		fill, stroke = d.Colors.NetworkFill, d.Colors.NetworkBorder
		align = d.containerStyle()
	}
	style := fmt.Sprintf("rounded=%d;absoluteArcSize=1;arcSize=%d;whiteSpace=wrap;html=1;fillColor=%s;strokeColor=%s;strokeWidth=%d;dashed=%d;%s%s%s",
		on(d.Layout.CornerRadius > 0), d.Layout.CornerRadius, fill, stroke, d.Lines.FrameWidth, on(dashed), d.fontStyle(), shape, align)
	if dashed && stroke == "none" && b.uncertain {
		style += "strokeColor=" + d.Colors.Line + ";"
	}
	value := d.label(b)
	boxArea := b.area
	d.cells = append(d.cells, cell{ID: b.id, Value: value, Style: style, Vertex: "1", Parent: parent, Geometry: &geometry{
		X: boxArea.x, Y: boxArea.y, Width: boxArea.w, Height: boxArea.h, As: "geometry",
	}})
	boxArea.x += origin.x
	boxArea.y += origin.y
	d.position[b.id] = boxArea
	d.parents[b.id] = parent
	for _, child := range b.children {
		d.addBox(child, b.id, boxArea)
	}
}

func on(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (d *drawing) containerStyle() string {
	return fmt.Sprintf("container=1;collapsible=0;recursiveResize=0;verticalAlign=top;align=left;spacingTop=%d;spacingLeft=%d;", d.Layout.Padding/2, d.Layout.Padding-2)
}

func (d *drawing) fontStyle() string {
	return fmt.Sprintf("fontFamily=%s;fontSize=%d;fontColor=%s;", d.Typography.FontFamily, d.Typography.NameSize, d.Colors.Text)
}

func (d *drawing) label(b *box) string {
	escape := func(value string) string { return strings.ReplaceAll(html.EscapeString(value), "\n", "<br>") }
	var value strings.Builder
	margin := ""
	if len(b.detail) > 0 {
		margin = ";margin-bottom:5px"
	}
	fmt.Fprintf(&value, "<div style=\"font-weight:700;line-height:1.4%s\">%s</div>", margin, escape(b.name))
	if len(b.detail) > 0 {
		fmt.Fprintf(&value, "<div style=\"font-size:%dpx;color:%s;line-height:1.4\">%s</div>", d.Typography.DetailSize, d.Colors.Detail, escape(strings.Join(b.detail, "\n")))
	}
	return value.String()
}

func (d *drawing) edgeStyle(unknown bool) string {
	routing := "noEdgeStyle=1;"
	if d.Lines.Routing == "orthogonal" {
		routing = "edgeStyle=orthogonalEdgeStyle;orthogonalLoop=1;jettySize=auto;"
	}
	return routing + d.lineStyle(unknown)
}

func (d *drawing) lineStyle(unknown bool) string {
	return fmt.Sprintf("rounded=%d;endArrow=none;endFill=0;strokeColor=%s;strokeWidth=%d;dashed=%d;",
		on(d.Layout.CornerRadius > 0), d.Colors.Line, d.Lines.Width, on(unknown && d.Unknown.Dashed))
}

func sideX(from, to rect) string {
	switch {
	case to.centerX() < from.x:
		return "0.25"
	case to.centerX() > from.x+from.w:
		return "0.75"
	default:
		return "0.5"
	}
}

func ports(source, target rect) string {
	below, above := source.y+source.h <= target.y, target.y+target.h <= source.y
	if (below || above) && within(source, target.centerX()) && within(target, source.centerX()) {
		// 上下に重なる箱どうしは、同じ x から縦にまっすぐ結ぶ。
		// 中心がずれていても、折れ曲がりを作らない。
		x := (source.centerX() + target.centerX()) / 2
		exitY, entryY := "1", "0"
		if above {
			exitY, entryY = "0", "1"
		}
		return "exitX=" + ratio(x-source.x, source.w) + ";exitY=" + exitY + ";entryX=" + ratio(x-target.x, target.w) + ";entryY=" + entryY + ";"
	}
	switch {
	case source.y+source.h <= target.y:
		return "exitX=" + sideX(source, target) + ";exitY=1;entryX=" + sideX(target, source) + ";entryY=0;"
	case target.y+target.h <= source.y:
		return "exitX=" + sideX(source, target) + ";exitY=0;entryX=" + sideX(target, source) + ";entryY=1;"
	case source.x <= target.x:
		return "exitX=1;exitY=0.5;entryX=0;entryY=0.5;"
	default:
		return "exitX=0;exitY=0.5;entryX=1;entryY=0.5;"
	}
}

func within(r rect, x int) bool { return r.x < x && x < r.x+r.w }

func ratio(offset, length int) string {
	return strconv.FormatFloat(float64(offset)/float64(length), 'f', -1, 64)
}

func (d *drawing) addEdge(source, target string, unknown bool) {
	d.cells = append(d.cells, cell{
		ID: fmt.Sprintf("connection-%d", len(d.cells)), Style: d.edgeStyle(unknown) + ports(d.position[source], d.position[target]),
		Edge: "1", Parent: edges, Source: source, Target: target, Geometry: &geometry{Relative: "1", As: "geometry"},
	})
}

func (d *drawing) addLegend(x, y int) {
	height := grid(d.Typography.NameSize*2 + 8)
	lineY := y + height/2
	labelWidth := grid(textWidth(d.Unknown.Label, d.Typography.NameSize) + 16)
	legendLabel := func(id, value string, x, width int) cell {
		return cell{ID: id, Value: html.EscapeString(value), Parent: frames, Vertex: "1",
			Style: "text;align=left;html=1;" + d.fontStyle(), Geometry: &geometry{X: x, Y: y, Width: width, Height: height, As: "geometry"}}
	}
	d.cells = append(d.cells,
		cell{ID: "legend-unknown-line", Parent: frames, Edge: "1", Style: d.edgeStyle(true),
			Geometry: &geometry{Relative: "1", As: "geometry", Endpoints: []point{{X: x, Y: lineY, As: "sourcePoint"}, {X: x + 32, Y: lineY, As: "targetPoint"}}}},
		legendLabel("legend-unknown-label", d.Unknown.Label, x+40, labelWidth),
	)
	if _, labExists := d.position["zone-lab"]; labExists {
		x += labelWidth + 64
		d.cells = append(d.cells,
			cell{ID: "legend-lab-fill", Parent: frames, Vertex: "1",
				Style:    fmt.Sprintf("rounded=%d;absoluteArcSize=1;arcSize=%d;fillColor=%s;strokeColor=%s;dashed=%d;", on(d.Layout.CornerRadius > 0), d.Layout.CornerRadius, d.Colors.LabFill, d.Colors.LabBorder, on(d.Lines.LabDashed)),
				Geometry: &geometry{X: x, Y: lineY - 8, Width: 24, Height: 16, As: "geometry"}},
			legendLabel("legend-lab-label", "ラボの範囲", x+32, grid(d.Typography.NameSize*5+16)),
		)
	}
}
