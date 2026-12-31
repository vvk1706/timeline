// Package mapsvg renders the Earth map as server-side SVG (spec section 5, 12).
// Projection: Equal Earth. No JavaScript, no map library.
package mapsvg

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"strings"
)

// Equal Earth constants (Šavrič, Patterson, Jenny 2018).
const (
	a1 = 1.340264
	a2 = -0.081106
	a3 = 0.000893
	a4 = 0.003796
)

// Canvas size. Equal Earth is 5.4132 wide and 2.6346 high in unit space.
const (
	Width  = 1000.0
	Height = 487.0
	scale  = Width / 5.4132
)

// Project converts lon/lat in degrees to canvas coordinates.
func Project(lon, lat float64) (x, y float64) {
	l := lon * math.Pi / 180
	p := lat * math.Pi / 180
	th := math.Asin(math.Sqrt(3) / 2 * math.Sin(p))
	t2 := th * th
	t6 := t2 * t2 * t2
	x = 2 * math.Sqrt(3) * l * math.Cos(th) / (3 * (9*a4*t6*t2 + 7*a3*t6 + 3*a2*t2 + a1))
	y = th * (a1 + a2*t2 + a3*t6 + a4*t6*t2)
	return Width/2 + x*scale, Height/2 - y*scale
}

type geometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

type collection struct {
	Features []struct {
		Geometry geometry `json:"geometry"`
	} `json:"features"`
}

// BasePath turns a GeoJSON country layer into one SVG path (1 decimal).
func BasePath(geojson []byte) (string, error) {
	var fc collection
	if err := json.Unmarshal(geojson, &fc); err != nil {
		return "", err
	}
	var b strings.Builder
	ring := func(r [][]float64) {
		for i, pt := range r {
			if len(pt) < 2 {
				continue
			}
			x, y := Project(pt[0], pt[1])
			c := 'L'
			if i == 0 {
				c = 'M'
			}
			fmt.Fprintf(&b, "%c%.1f %.1f", c, x, y)
		}
		b.WriteByte('Z')
	}
	for _, f := range fc.Features {
		switch f.Geometry.Type {
		case "Polygon":
			var rings [][][]float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &rings); err != nil {
				return "", err
			}
			for _, r := range rings {
				ring(r)
			}
		case "MultiPolygon":
			var polys [][][][]float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &polys); err != nil {
				return "", err
			}
			for _, p := range polys {
				for _, r := range p {
					ring(r)
				}
			}
		}
	}
	return b.String(), nil
}

// Marker is one cohort drawn on the map.
type Marker struct {
	Lon, Lat float64
	Colour   string
	Glyph    string
	Title    string // native tooltip
	Href     string // optional link
	Pending  bool   // candidate awaiting review: hollow, dashed
	Selected bool
	EditID   int     // non-zero: a double-click opens the edit window of this cohort
	Size     float64 // radius; 0 = default
}

// Line is one connection drawn between two cohorts (v0.7): a slightly curved arc
// from the first point to the second, with an arrowhead in the middle when the
// connection is one-way.
type Line struct {
	Lon1, Lat1 float64 // the from cohort
	Lon2, Lat2 float64 // the to cohort
	Colour     string
	Title      string // native tooltip
	Href       string // optional link
	Both       bool   // two-way: no arrowhead
	Pending    bool   // waits for review: dashed
	Selected   bool
}

// lineSVG draws one connection. The arc bends by 18% of its length, so two lines between
// the same pair in opposite directions do not hide each other. The arrowhead is a "pt"
// group like a marker: static/map.js keeps it the same size on screen when zooming.
func lineSVG(l Line) string {
	x1, y1 := Project(l.Lon1, l.Lat1)
	x2, y2 := Project(l.Lon2, l.Lat2)
	dx, dy := x2-x1, y2-y1
	if math.Hypot(dx, dy) < 1 {
		return "" // both ends at one point: nothing to draw
	}
	cx, cy := (x1+x2)/2-dy*0.18, (y1+y2)/2+dx*0.18
	d := fmt.Sprintf("M%.1f %.1fQ%.1f %.1f %.1f %.1f", x1, y1, cx, cy, x2, y2)
	width, extra := 2.0, ""
	if l.Selected {
		width = 3.5
	}
	if l.Pending {
		extra = ` stroke-dasharray="6 4"`
	}
	var b strings.Builder
	b.WriteString(`<`)
	if l.Href != "" {
		fmt.Fprintf(&b, `a class="ln" href="%s"`, html.EscapeString(l.Href))
	} else {
		b.WriteString(`g class="ln"`)
	}
	b.WriteString(`>`)
	fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(l.Title))
	fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="transparent" stroke-width="10" vector-effect="non-scaling-stroke"/>`, d)
	fmt.Fprintf(&b, `<path class="conn" d="%s" fill="none" stroke="%s" stroke-width="%.1f" vector-effect="non-scaling-stroke"%s/>`,
		d, html.EscapeString(l.Colour), width, extra)
	if !l.Both {
		mx, my := 0.25*x1+0.5*cx+0.25*x2, 0.25*y1+0.5*cy+0.25*y2
		angle := math.Atan2(dy, dx) * 180 / math.Pi
		fmt.Fprintf(&b, `<g class="pt arrow" data-x="%.1f" data-y="%.1f" transform="translate(%.1f %.1f)"><g transform="rotate(%.1f)"><polygon points="5,0 -4,-3.6 -4,3.6" fill="%s" stroke="#ffffff" stroke-width=".8"/></g></g>`,
			mx, my, mx, my, angle, html.EscapeString(l.Colour))
	}
	if l.Href != "" {
		b.WriteString(`</a>`)
	} else {
		b.WriteString(`</g>`)
	}
	return b.String()
}

// Shape returns the SVG element of a glyph centred on (x, y) with radius r.
func Shape(glyph string, x, y, r float64, fill, stroke string, extra string) string {
	attrs := fmt.Sprintf(`fill="%s" stroke="%s" %s`, fill, stroke, extra)
	switch glyph {
	case "square":
		return fmt.Sprintf(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" %s/>`, x-r, y-r, 2*r, 2*r, attrs)
	case "diamond":
		return poly([][2]float64{{x, y - r*1.3}, {x + r*1.3, y}, {x, y + r*1.3}, {x - r*1.3, y}}, attrs)
	case "triangle":
		return poly([][2]float64{{x, y - r*1.2}, {x + r*1.15, y + r}, {x - r*1.15, y + r}}, attrs)
	case "cross":
		w := r * 0.45
		return poly([][2]float64{
			{x - w, y - r}, {x + w, y - r}, {x + w, y - w}, {x + r, y - w}, {x + r, y + w}, {x + w, y + w},
			{x + w, y + r}, {x - w, y + r}, {x - w, y + w}, {x - r, y + w}, {x - r, y - w}, {x - w, y - w},
		}, attrs)
	case "star":
		pts := make([][2]float64, 10)
		for i := range pts {
			rad := r * 1.35
			if i%2 == 1 {
				rad *= 0.45
			}
			ang := -math.Pi/2 + float64(i)*math.Pi/5
			pts[i] = [2]float64{x + rad*math.Cos(ang), y + rad*math.Sin(ang)}
		}
		return poly(pts, attrs)
	default:
		return fmt.Sprintf(`<circle cx="%.1f" cy="%.1f" r="%.1f" %s/>`, x, y, r, attrs)
	}
}

func poly(pts [][2]float64, attrs string) string {
	var b strings.Builder
	b.WriteString(`<polygon points="`)
	for i, p := range pts {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%.1f,%.1f", p[0], p[1])
	}
	fmt.Fprintf(&b, `" %s/>`, attrs)
	return b.String()
}

// Swatch is a small inline legend icon for a category.
func Swatch(glyph, colour string) string {
	return `<svg class="swatch" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">` +
		Shape(glyph, 8, 8, 5, colour, "#ffffff", `stroke-width="1"`) + `</svg>`
}

// LineSwatch is a small inline legend icon for a connection category: a short line with an arrowhead.
func LineSwatch(colour string) string {
	c := html.EscapeString(colour)
	return `<svg class="swatch" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">` +
		`<path d="M1 12Q8 4 13 6" fill="none" stroke="` + c + `" stroke-width="2"/>` +
		`<polygon points="15,6.5 10.5,3.5 10,8.5" fill="` + c + `"/></svg>`
}

// Render draws the base map and the markers as one inline SVG document.
// Zooming and panning are progressive enhancement (static/map.js).
func Render(basePath string, markers []Marker, label string) string {
	return RenderLines(basePath, nil, markers, label)
}

// RenderLines is Render with connection lines drawn between the land and the markers.
func RenderLines(basePath string, lines []Line, markers []Marker, label string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="map" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s" xmlns="http://www.w3.org/2000/svg">`,
		Width, Height, html.EscapeString(label))
	b.WriteString(`<rect class="ocean" width="1000" height="487"/>`)
	// "view" is the layer static/map.js pans and zooms. Each marker is drawn at
	// the origin of its own group so the script can keep it a constant size.
	b.WriteString(`<g class="view">`)
	fmt.Fprintf(&b, `<path class="land" d="%s"/>`, basePath)
	for _, l := range lines {
		b.WriteString(lineSVG(l))
	}
	for _, m := range markers {
		x, y := Project(m.Lon, m.Lat)
		r := m.Size
		if r == 0 {
			r = 5
		}
		var el string
		switch {
		case m.Pending:
			el = Shape(m.Glyph, 0, 0, r, "#ffffff", m.Colour, `stroke-width="2" stroke-dasharray="2.5 1.5" class="pending"`)
		default:
			el = Shape(m.Glyph, 0, 0, r, m.Colour, "#ffffff", `stroke-width="1.2" class="marker"`)
		}
		if m.Selected {
			el = fmt.Sprintf(`<circle class="ring" cx="0" cy="0" r="%.1f" fill="none"/>`, r+5) + el
		}
		el = "<title>" + html.EscapeString(m.Title) + "</title>" + el
		pos := fmt.Sprintf(`class="pt" data-x="%.1f" data-y="%.1f" transform="translate(%.1f %.1f)"`, x, y, x, y)
		if m.EditID != 0 {
			pos += fmt.Sprintf(` data-edit="cohort" data-key="%d"`, m.EditID)
		}
		if m.Href != "" {
			el = fmt.Sprintf(`<a %s href="%s">%s</a>`, pos, html.EscapeString(m.Href), el)
		} else {
			el = fmt.Sprintf(`<g %s>%s</g>`, pos, el)
		}
		b.WriteString(el)
	}
	b.WriteString(`</g>`)
	b.WriteString(`</svg>`)
	return b.String()
}
