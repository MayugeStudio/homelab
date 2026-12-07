package topology

import (
	"encoding/xml"
	"fmt"
	"html"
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
	cells []cell
}

func Generate(root string, data labdata.Data) ([]byte, error) {
	settings, err := loadStyle(root)
	if err != nil {
		return nil, err
	}
	plan := settings.arrange(data)
	d := drawing{style: settings, cells: []cell{
		{ID: "0"},
		{ID: frames, Value: "枠・凡例", Parent: "0"},
		{ID: objects, Value: "機器とネットワーク", Parent: "0"},
		{ID: edges, Value: "接続線", Parent: "0"},
	}}
	for _, a := range plan.areas {
		d.addArea(a)
	}
	for _, item := range plan.trunk {
		d.addIcon(item, objects, item.box)
	}
	if plan.cloud != nil {
		d.addIcon(plan.cloud, objects, plan.cloud.box)
	}
	for _, l := range plan.labels {
		d.cells = append(d.cells, cell{ID: l.id, Value: d.html(l.text), Vertex: "1", Parent: objects,
			Style:    "text;html=1;align=left;verticalAlign=middle;whiteSpace=nowrap;spacing=0;" + d.fontStyle(),
			Geometry: &geometry{X: l.box.x, Y: l.box.y, Width: l.box.w, Height: l.box.h, As: "geometry"}})
	}
	for _, e := range plan.edges {
		d.addEdge(e)
	}
	height := plan.height
	if plan.unknown && settings.Unknown.Dashed {
		height = d.addLegend(settings.Layout.Padding, plan.height)
	}
	model := graph{DX: plan.width, DY: height, Grid: 1, GridSize: 8, Background: settings.Colors.Background, Cells: d.cells}
	output, err := xml.MarshalIndent(file{Host: "app.diagrams.net", Page: page{ID: "page-topology", Name: "ネットワーク構成", Graph: model}}, "", "  ")
	if err != nil {
		return nil, err
	}
	header := "<!-- 自動生成。編集は data/hardware.yml・data/network.yml・data/topology-style.yml へ。 -->\n"
	return append(append([]byte(header), output...), '\n'), nil
}

func on(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (d *drawing) fontStyle() string {
	return fmt.Sprintf("fontFamily=%s;fontSize=%d;fontColor=%s;", d.Typography.FontFamily, d.Typography.NameSize, d.Colors.Text)
}

func (d *drawing) html(t text) string {
	join := func(lines []string) string {
		escaped := make([]string, len(lines))
		for i, line := range lines {
			escaped[i] = html.EscapeString(line)
		}
		return strings.Join(escaped, "<br>")
	}
	weight := 400
	if t.bold {
		weight = 700
	}
	margin := ""
	if len(t.details) > 0 {
		margin = fmt.Sprintf(";margin-bottom:%dpx", textGap)
	}
	var value strings.Builder
	fmt.Fprintf(&value, "<div style=\"font-weight:%d;line-height:1.4%s\">%s</div>", weight, margin, join(t.names))
	if len(t.details) > 0 {
		fmt.Fprintf(&value, "<div style=\"font-size:%dpx;color:%s;line-height:1.4\">%s</div>", d.Typography.DetailSize, d.Colors.Detail, join(t.details))
	}
	return value.String()
}

// addArea は、ネットワークの枠を描く。名前と範囲は枠の下に書く。
func (d *drawing) addArea(a *area) {
	style := fmt.Sprintf("rounded=%d;absoluteArcSize=1;arcSize=%d;whiteSpace=wrap;html=1;fillColor=%s;strokeColor=%s;strokeWidth=%d;"+
		"container=1;collapsible=0;recursiveResize=0;verticalLabelPosition=bottom;verticalAlign=top;align=center;spacingTop=0;%s",
		on(d.Layout.CornerRadius > 0), d.Layout.CornerRadius, a.fill, a.border, d.Lines.FrameWidth, d.fontStyle())
	d.cells = append(d.cells, cell{ID: a.id, Value: d.html(a.text), Style: style, Vertex: "1", Parent: objects,
		Geometry: &geometry{X: a.box.x, Y: a.box.y, Width: a.box.w, Height: a.box.h, As: "geometry"}})
	for _, member := range a.members {
		d.addIcon(member, a.id, member.inner)
	}
}

// addIcon は、機器のアイコンを描く。幹の機器は名前を右に、端末は下に書く。
func (d *drawing) addIcon(item *icon, parent string, at rect) {
	position := "verticalLabelPosition=bottom;verticalAlign=top;labelPosition=center;align=center;spacingTop=0;"
	if item.aside {
		position = fmt.Sprintf("labelPosition=right;verticalLabelPosition=middle;align=left;verticalAlign=middle;spacingLeft=%d;", beside-2)
	}
	fill, stroke := d.Colors.Icon, d.Colors.Background
	if item.id == internet {
		fill, stroke = d.Colors.Background, d.Colors.Icon
	}
	style := "sketch=0;html=1;aspect=fixed;pointerEvents=1;" + item.figure.shape +
		"fillColor=" + fill + ";strokeColor=" + stroke + ";" + position + d.fontStyle()
	d.cells = append(d.cells, cell{ID: item.id, Value: d.html(item.text), Style: style, Vertex: "1", Parent: parent,
		Geometry: &geometry{X: at.x, Y: at.y, Width: at.w, Height: at.h, As: "geometry"}})
}

func (d *drawing) lineStyle(unknown bool) string {
	routing := "edgeStyle=orthogonalEdgeStyle;orthogonalLoop=1;jettySize=auto;"
	if d.Lines.Routing == "straight" {
		routing = "noEdgeStyle=1;"
	}
	return routing + fmt.Sprintf("rounded=0;html=1;endArrow=none;endFill=0;strokeColor=%s;strokeWidth=%d;dashed=%d;",
		d.Colors.Line, d.Lines.Width, on(unknown && d.Unknown.Dashed))
}

// addEdge は、上の機器の下端の中央から、下の機器の上端の中央へ線を引く。
func (d *drawing) addEdge(e edge) {
	shape := &geometry{Relative: "1", As: "geometry"}
	if len(e.points) > 0 {
		shape.Points = &waypoints{As: "points"}
		for _, p := range e.points {
			shape.Points.Points = append(shape.Points.Points, point{X: p.x, Y: p.y})
		}
	}
	d.cells = append(d.cells, cell{
		ID: "line-" + e.source + "-" + e.target, Style: d.lineStyle(e.uncertain) + "exitX=0.5;exitY=1;exitDx=0;exitDy=0;entryX=0.5;entryY=0;entryDx=0;entryDy=0;",
		Edge: "1", Parent: edges, Source: e.source, Target: e.target, Geometry: shape,
	})
}

// addLegend は、破線の意味を図の左下に書く。凡例の下端を返す。
func (d *drawing) addLegend(x, y int) int {
	height := grid(d.Typography.NameSize*2 + 8)
	lineY := y + height/2
	d.cells = append(d.cells,
		cell{ID: "legend-unknown-line", Parent: frames, Edge: "1", Style: d.lineStyle(true),
			Geometry: &geometry{Relative: "1", As: "geometry", Endpoints: []point{{X: x, Y: lineY, As: "sourcePoint"}, {X: x + 32, Y: lineY, As: "targetPoint"}}}},
		cell{ID: "legend-unknown-label", Value: html.EscapeString(d.Unknown.Label), Parent: frames, Vertex: "1",
			Style:    "text;align=left;verticalAlign=middle;html=1;" + d.fontStyle(),
			Geometry: &geometry{X: x + 40, Y: y, Width: grid(textWidth(d.Unknown.Label, d.Typography.NameSize) + 16), Height: height, As: "geometry"}},
	)
	return y + height + d.Layout.Padding
}
