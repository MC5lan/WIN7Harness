package vsdx

import (
	"fmt"
	"strings"
)

const svgDPI = 96.0

// RenderSVG renders a LayoutPage into a clean, standalone vector SVG preview
// (converting Visio bottom-left inches to SVG top-left pixels).
func RenderSVG(lp LayoutPage) string {
	wPx := lp.PageWidth * svgDPI
	hPx := lp.PageHeight * svgDPI
	toX := func(in float64) float64 { return in * svgDPI }
	toY := func(in float64) float64 { return (lp.PageHeight - in) * svgDPI }

	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" style="background:#FFFFFF;font-family:'Microsoft YaHei',sans-serif">`, wPx, hPx, wPx, hPx))
	b.WriteString(`<defs><marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" fill="#475569"/></marker></defs>`)

	// 1. Groups / Swimlanes
	for _, g := range lp.Groups {
		x := toX(g.X1)
		y := toY(g.Y2)
		w := (g.X2 - g.X1) * svgDPI
		h := (g.Y2 - g.Y1) * svgDPI
		dash := `stroke-dasharray="6 4"`
		if g.IsSwimlane {
			dash = ""
		}
		b.WriteString(fmt.Sprintf(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="%s" stroke="%s" stroke-width="1.5" %s/>`, x, y, w, h, g.Fill, g.Border, dash))
		b.WriteString(fmt.Sprintf(`<text x="%.1f" y="%.1f" font-size="13" font-weight="bold" fill="#334155">`, x+12, y+22))
		writeEscaped(&b, g.Label)
		b.WriteString(`</text>`)
	}

	// 2. Edges
	for _, e := range lp.Edges {
		if len(e.Waypoints) < 2 {
			continue
		}
		var pts []string
		for _, pt := range e.Waypoints {
			pts = append(pts, fmt.Sprintf("%.1f,%.1f", toX(pt.X), toY(pt.Y)))
		}
		dash := ""
		if e.Dashed {
			dash = ` stroke-dasharray="5 4"`
		}
		b.WriteString(fmt.Sprintf(`<polyline points="%s" fill="none" stroke="#475569" stroke-width="1.6"%s marker-end="url(#arrow)"/>`, strings.Join(pts, " "), dash))
		if strings.TrimSpace(e.Label) != "" {
			mid := e.Waypoints[len(e.Waypoints)/2]
			if len(e.Waypoints) == 2 {
				mid = Point{(e.Waypoints[0].X + e.Waypoints[1].X) / 2, (e.Waypoints[0].Y + e.Waypoints[1].Y) / 2}
			}
			mx, my := toX(mid.X), toY(mid.Y)
			b.WriteString(fmt.Sprintf(`<rect x="%.1f" y="%.1f" width="54" height="18" rx="4" fill="#FFFFFF" opacity="0.9"/>`, mx-27, my-9))
			b.WriteString(fmt.Sprintf(`<text x="%.1f" y="%.1f" font-size="11" text-anchor="middle" fill="#334155">`, mx, my+4))
			writeEscaped(&b, e.Label)
			b.WriteString(`</text>`)
		}
	}

	// 3. Nodes
	for _, n := range lp.Nodes {
		cx := toX(n.PinX)
		cy := toY(n.PinY)
		w := n.Width * svgDPI
		h := n.Height * svgDPI
		x := cx - w/2
		y := cy - h/2
		switch n.Shape {
		case "decision":
			b.WriteString(fmt.Sprintf(`<polygon points="%.1f,%.1f %.1f,%.1f %.1f,%.1f %.1f,%.1f" fill="%s" stroke="%s" stroke-width="1.8"/>`, cx, y, x+w, cy, cx, y+h, x, cy, n.Fill, n.Border))
		case "start", "end":
			b.WriteString(fmt.Sprintf(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="%.1f" fill="%s" stroke="%s" stroke-width="1.8"/>`, x, y, w, h, h/2, n.Fill, n.Border))
		default:
			b.WriteString(fmt.Sprintf(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="%s" stroke="%s" stroke-width="1.8"/>`, x, y, w, h, n.Fill, n.Border))
		}
		b.WriteString(fmt.Sprintf(`<text x="%.1f" y="%.1f" font-size="13" text-anchor="middle" dominant-baseline="middle" fill="#1E293B">`, cx, cy))
		writeEscaped(&b, n.Label)
		b.WriteString(`</text>`)
	}

	b.WriteString(`</svg>`)
	return b.String()
}
