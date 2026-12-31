package mapsvg

import (
	"math"
	"strings"
	"testing"
)

func TestProjectCentreAndSymmetry(t *testing.T) {
	x, y := Project(0, 0)
	if math.Abs(x-Width/2) > 1e-9 || math.Abs(y-Height/2) > 1e-9 {
		t.Fatalf("(0,0) -> %.3f,%.3f", x, y)
	}
	xe, _ := Project(180, 0)
	xw, _ := Project(-180, 0)
	if math.Abs((xe-Width/2)+(xw-Width/2)) > 1e-6 {
		t.Error("east/west not symmetric")
	}
	_, yn := Project(0, 90)
	_, ys := Project(0, -90)
	if yn >= y || ys <= y {
		t.Error("north must be above the equator")
	}
}

func TestProjectFitsCanvas(t *testing.T) {
	for _, p := range [][2]float64{{-180, 0}, {180, 0}, {0, 90}, {0, -90}, {-180, 60}, {180, -60}} {
		x, y := Project(p[0], p[1])
		if x < -1 || x > Width+1 || y < -1 || y > Height+1 {
			t.Errorf("%v -> %.1f,%.1f outside canvas", p, x, y)
		}
	}
}

func TestBasePath(t *testing.T) {
	gj := `{"features":[
	 {"geometry":{"type":"Polygon","coordinates":[[[0,0],[10,0],[10,10],[0,0]]]}},
	 {"geometry":{"type":"MultiPolygon","coordinates":[[[[20,0],[30,0],[30,10],[20,0]]]]}},
	 {"geometry":{"type":"Point","coordinates":[1,1]}}]}`
	d, err := BasePath([]byte(gj))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(d, "M") != 2 || strings.Count(d, "Z") != 2 {
		t.Errorf("path = %s", d)
	}
	if _, err := BasePath([]byte("{")); err == nil {
		t.Error("want error for bad json")
	}
}

func TestRenderEscapesAndLinks(t *testing.T) {
	svg := Render("M0 0Z", []Marker{
		{Lon: 10, Lat: 10, Colour: "#f00", Glyph: "star", Title: `<b>"x"</b>`, Href: "/map?a=1&b=2"},
		{Lon: 20, Lat: 20, Colour: "#0f0", Glyph: "cross", Pending: true, Selected: true},
	}, "label")
	if strings.Contains(svg, "<b>") {
		t.Error("title not escaped")
	}
	if !strings.Contains(svg, `href="/map?a=1&amp;b=2"`) {
		t.Error("href not escaped")
	}
	if !strings.Contains(svg, `<g class="view">`) || !strings.Contains(svg, `data-x="`) || strings.Count(svg, `class="pt"`) != 2 {
		t.Error("zoom layer / marker positions missing")
	}
	if !strings.Contains(svg, "stroke-dasharray") || !strings.Contains(svg, `class="ring"`) {
		t.Error("pending/selected styling missing")
	}
}

func TestShapesAllGlyphs(t *testing.T) {
	for _, g := range []string{"circle", "square", "diamond", "triangle", "cross", "star", "unknown"} {
		if s := Shape(g, 10, 10, 5, "#000", "#fff", ""); !strings.HasPrefix(s, "<") {
			t.Errorf("%s: %q", g, s)
		}
	}
}

func TestRenderLinesDrawsArcsArrowsAndDashes(t *testing.T) {
	one := Line{Lon1: 0, Lat1: 0, Lon2: 40, Lat2: 20, Colour: "#aa0000", Title: "A → B", Href: "/map?hc=1"}
	two := Line{Lon1: 0, Lat1: 0, Lon2: 40, Lat2: 20, Colour: "#00aa00", Both: true, Pending: true}
	same := Line{Lon1: 5, Lat1: 5, Lon2: 5, Lat2: 5, Colour: "#000000"}
	out := RenderLines("", []Line{one, two, same}, nil, "map")
	if n := strings.Count(out, `class="conn"`); n != 2 {
		t.Fatalf("a line between two points of one place is not drawn; got %d", n)
	}
	if !strings.Contains(out, `<a class="ln" href="/map?hc=1">`) || !strings.Contains(out, `<g class="ln">`) {
		t.Fatal("a line with a link is an anchor")
	}
	if n := strings.Count(out, `class="pt arrow"`); n != 1 {
		t.Fatalf("only the one-way line has an arrowhead; got %d", n)
	}
	if n := strings.Count(out, `stroke-dasharray`); n != 1 {
		t.Fatalf("only the pending line is dashed; got %d", n)
	}
	if !strings.Contains(out, "<title>A → B</title>") || !strings.Contains(out, `vector-effect="non-scaling-stroke"`) {
		t.Fatal("tooltip and stroke")
	}
	if !strings.Contains(LineSwatch("#123456"), "#123456") {
		t.Fatal("swatch colour")
	}
}
