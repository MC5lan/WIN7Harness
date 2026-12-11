package vsdx

import "math"

// routeOrthogonal computes clean Manhattan orthogonal waypoints between src and dst
// in Visio bottom-left inches so connectors exit/enter node borders cleanly.
func routeOrthogonal(src, dst LayoutNode, dir string) []Point {
	if dir == "LR" {
		sx := src.PinX + src.Width/2
		sy := src.PinY
		tx := dst.PinX - dst.Width/2
		ty := dst.PinY

		// Backward / loop edge
		if dst.PinX <= src.PinX {
			sb := src.PinY - src.Height/2
			tb := dst.PinY - dst.Height/2
			chanY := math.Min(sb, tb) - 0.45
			return []Point{
				{src.PinX, sb},
				{src.PinX, chanY},
				{dst.PinX, chanY},
				{dst.PinX, tb},
			}
		}
		if math.Abs(sy-ty) < 0.05 {
			return []Point{{sx, sy}, {tx, ty}}
		}
		midX := round2((sx + tx) / 2)
		return []Point{
			{sx, sy},
			{midX, sy},
			{midX, ty},
			{tx, ty},
		}
	}

	// TB (top-to-bottom: higher Y -> lower Y in Visio coordinates)
	sx := src.PinX
	sy := src.PinY - src.Height/2
	tx := dst.PinX
	ty := dst.PinY + dst.Height/2

	// Backward / loop edge (dst is above or at same level as src)
	if dst.PinY >= src.PinY {
		sr := src.PinX + src.Width/2
		tr := dst.PinX + dst.Width/2
		chanX := math.Max(sr, tr) + 0.55
		return []Point{
			{sr, src.PinY},
			{chanX, src.PinY},
			{chanX, dst.PinY},
			{tr, dst.PinY},
		}
	}
	if math.Abs(sx-tx) < 0.05 {
		return []Point{{sx, sy}, {tx, ty}}
	}
	midY := round2((sy + ty) / 2)
	return []Point{
		{sx, sy},
		{sx, midY},
		{tx, midY},
		{tx, ty},
	}
}
