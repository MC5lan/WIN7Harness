package vsdx

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"win7harness/internal/office/common"
)

// LayoutPageSpec computes deterministic, crossing-minimized coordinates (Visio
// inches, bottom-left origin) and orthogonal connector routes for one page.
func LayoutPageSpec(ps PageSpec) LayoutPage {
	dir := strings.ToUpper(strings.TrimSpace(ps.Direction))
	if dir != "LR" {
		dir = "TB"
	}
	diagType := strings.ToLower(strings.TrimSpace(ps.DiagramType))
	if diagType == "" {
		diagType = "flowchart"
	}
	pageName := strings.TrimSpace(ps.PageName)
	if pageName == "" {
		pageName = "Page-1"
	}

	nCount := len(ps.Nodes)
	idxByID := make(map[string]int, nCount)
	adj := make([][]int, nCount)
	revAdj := make([][]int, nCount)
	inDeg := make([]int, nCount)
	for i, n := range ps.Nodes {
		idxByID[n.ID] = i
	}
	for _, e := range ps.Edges {
		u, ok1 := idxByID[e.From]
		v, ok2 := idxByID[e.To]
		if ok1 && ok2 && u != v {
			adj[u] = append(adj[u], v)
			revAdj[v] = append(revAdj[v], u)
			inDeg[v]++
		}
	}

	// Topological layering (safe on cycles)
	layer := make([]int, nCount)
	visited := make([]bool, nCount)
	queue := make([]int, 0, nCount)
	for i := 0; i < nCount; i++ {
		if inDeg[i] == 0 {
			queue = append(queue, i)
			visited[i] = true
		}
	}
	for len(queue) < nCount {
		progressed := false
		for head := 0; head < len(queue); head++ {
			u := queue[head]
			for _, v := range adj[u] {
				if !visited[v] && layer[v] < layer[u]+1 {
					layer[v] = layer[u] + 1
				}
				inDeg[v]--
				if inDeg[v] <= 0 && !visited[v] {
					visited[v] = true
					queue = append(queue, v)
					progressed = true
				}
			}
		}
		if len(queue) == nCount {
			break
		}
		if !progressed {
			for i := 0; i < nCount; i++ {
				if !visited[i] {
					visited[i] = true
					queue = append(queue, i)
					break
				}
			}
		}
	}

	maxLayer := 0
	layerNodes := map[int][]int{}
	for i := 0; i < nCount; i++ {
		if layer[i] > maxLayer {
			maxLayer = layer[i]
		}
		layerNodes[layer[i]] = append(layerNodes[layer[i]], i)
	}

	// Barycenter crossing minimization (3 sweeps)
	orderInLayer := make([]int, nCount)
	updateOrder := func() {
		for lv := 0; lv <= maxLayer; lv++ {
			for pos, idx := range layerNodes[lv] {
				orderInLayer[idx] = pos
			}
		}
	}
	updateOrder()
	for sweep := 0; sweep < 3; sweep++ {
		for lv := 1; lv <= maxLayer; lv++ {
			idxs := layerNodes[lv]
			sort.SliceStable(idxs, func(a, b int) bool {
				return barycenter(idxs[a], revAdj, orderInLayer) < barycenter(idxs[b], revAdj, orderInLayer)
			})
			updateOrder()
		}
		for lv := maxLayer - 1; lv >= 0; lv-- {
			idxs := layerNodes[lv]
			sort.SliceStable(idxs, func(a, b int) bool {
				return barycenter(idxs[a], adj, orderInLayer) < barycenter(idxs[b], adj, orderInLayer)
			})
			updateOrder()
		}
	}

	widths := make([]float64, nCount)
	heights := make([]float64, nCount)
	for i, n := range ps.Nodes {
		widths[i], heights[i] = estimateNodeSize(n.Label, n.Shape)
	}

	posX := make([]float64, nCount) // top-left relative X
	posY := make([]float64, nCount) // top-left relative Y downward
	var totalW, totalH float64
	var layoutGroups []LayoutGroup

	isSwimlane := diagType == "swimlane" && len(ps.Groups) > 0
	if isSwimlane {
		posX, posY, totalW, totalH, layoutGroups = layoutSwimlanes(ps, dir, layer, maxLayer, layerNodes, widths, heights)
	} else {
		posX, posY, totalW, totalH = layoutStandard(dir, maxLayer, layerNodes, widths, heights)
	}

	pageW := math.Max(11.69, round2(totalW))
	pageH := math.Max(8.27, round2(totalH))

	// Center TB layers when not in swimlane mode
	if !isSwimlane && dir == "TB" {
		for lv := 0; lv <= maxLayer; lv++ {
			idxs := layerNodes[lv]
			if len(idxs) == 0 {
				continue
			}
			minX, maxX := posX[idxs[0]]-widths[idxs[0]]/2, posX[idxs[0]]+widths[idxs[0]]/2
			for _, idx := range idxs[1:] {
				if posX[idx]-widths[idx]/2 < minX {
					minX = posX[idx] - widths[idx]/2
				}
				if posX[idx]+widths[idx]/2 > maxX {
					maxX = posX[idx] + widths[idx]/2
				}
			}
			shift := (pageW-(maxX-minX))/2 - minX
			for _, idx := range idxs {
				posX[idx] += shift
			}
		}
	}

	// Assign ShapeIDs: groups first (bottom z-order), then nodes, then edges
	nextID := 1
	if isSwimlane {
		// Convert swimlane Y coordinates to Visio bottom-left origin
		for i := range layoutGroups {
			layoutGroups[i].ShapeID = nextID
			nextID++
			topY := layoutGroups[i].Y1
			botY := layoutGroups[i].Y2
			layoutGroups[i].Y1 = round2(pageH - botY)
			layoutGroups[i].Y2 = round2(pageH - topY)
		}
	} else {
		// Reserve IDs for standard groups after computing node positions
		nextID += len(ps.Groups)
	}

	lNodes := make([]LayoutNode, nCount)
	nodeByID := make(map[string]LayoutNode, nCount)
	for i, n := range ps.Nodes {
		fill, border := colorPair(n.Color, n.Shape)
		ln := LayoutNode{
			ShapeID: nextID,
			ID:      n.ID,
			Label:   n.Label,
			Shape:   strings.ToLower(strings.TrimSpace(n.Shape)),
			Fill:    fill,
			Border:  border,
			PinX:    round2(posX[i]),
			PinY:    round2(pageH - posY[i]),
			Width:   round2(widths[i]),
			Height:  round2(heights[i]),
		}
		if ln.Shape == "" {
			ln.Shape = "process"
		}
		nextID++
		lNodes[i] = ln
		nodeByID[ln.ID] = ln
	}

	if !isSwimlane && len(ps.Groups) > 0 {
		layoutGroups = buildStandardGroups(ps, lNodes, nodeByID)
		for i := range layoutGroups {
			layoutGroups[i].ShapeID = i + 1
		}
	}

	// Orthogonal Manhattan routing for edges
	lEdges := make([]LayoutEdge, 0, len(ps.Edges))
	for _, e := range ps.Edges {
		src, ok1 := nodeByID[e.From]
		dst, ok2 := nodeByID[e.To]
		if !ok1 || !ok2 {
			continue
		}
		wps := routeOrthogonal(src, dst, dir)
		lEdges = append(lEdges, LayoutEdge{
			ShapeID:   nextID,
			FromID:    src.ShapeID,
			ToID:      dst.ShapeID,
			From:      e.From,
			To:        e.To,
			Label:     e.Label,
			Dashed:    e.Dashed,
			Waypoints: wps,
		})
		nextID++
	}

	return LayoutPage{
		Name:       pageName,
		Direction:  dir,
		PageWidth:  pageW,
		PageHeight: pageH,
		Groups:     layoutGroups,
		Nodes:      lNodes,
		Edges:      lEdges,
	}
}

func barycenter(idx int, neighbors [][]int, order []int) float64 {
	ns := neighbors[idx]
	if len(ns) == 0 {
		return float64(order[idx])
	}
	sum := 0.0
	for _, n := range ns {
		sum += float64(order[n])
	}
	return sum / float64(len(ns))
}

func layoutStandard(dir string, maxLayer int, layerNodes map[int][]int, widths, heights []float64) (posX, posY []float64, totalW, totalH float64) {
	nCount := len(widths)
	posX = make([]float64, nCount)
	posY = make([]float64, nCount)
	const gapX, gapY, margin = 0.85, 0.75, 1.0

	if dir == "LR" {
		curX := margin
		for lv := 0; lv <= maxLayer; lv++ {
			idxs := layerNodes[lv]
			colW, colH := 0.0, 0.0
			for j, idx := range idxs {
				if widths[idx] > colW {
					colW = widths[idx]
				}
				colH += heights[idx]
				if j > 0 {
					colH += gapY
				}
			}
			if colH > totalH {
				totalH = colH
			}
			curY := margin
			for _, idx := range idxs {
				posX[idx] = curX + colW/2
				posY[idx] = curY + heights[idx]/2
				curY += heights[idx] + gapY
			}
			curX += colW + gapX
		}
		totalW = curX - gapX + margin
		totalH += margin * 2
		return
	}

	curY := margin
	for lv := 0; lv <= maxLayer; lv++ {
		idxs := layerNodes[lv]
		rowH, rowW := 0.0, 0.0
		for j, idx := range idxs {
			if heights[idx] > rowH {
				rowH = heights[idx]
			}
			rowW += widths[idx]
			if j > 0 {
				rowW += gapX
			}
		}
		if rowW > totalW {
			totalW = rowW
		}
		curX := margin
		for _, idx := range idxs {
			posX[idx] = curX + widths[idx]/2
			posY[idx] = curY + rowH/2
			curX += widths[idx] + gapX
		}
		curY += rowH + gapY
	}
	totalW += margin * 2
	totalH = curY - gapY + margin
	return
}

func layoutSwimlanes(ps PageSpec, dir string, layer []int, maxLayer int, layerNodes map[int][]int, widths, heights []float64) (posX, posY []float64, totalW, totalH float64, groups []LayoutGroup) {
	nCount := len(ps.Nodes)
	posX = make([]float64, nCount)
	posY = make([]float64, nCount)

	nodeLane := make([]int, nCount)
	for i := range nodeLane {
		nodeLane[i] = -1
	}
	laneIndexByID := map[string]int{}
	for li, g := range ps.Groups {
		laneIndexByID[g.ID] = li
	}
	for i, n := range ps.Nodes {
		if li, ok := laneIndexByID[n.Group]; ok {
			nodeLane[i] = li
		}
	}
	for li, g := range ps.Groups {
		for _, m := range g.Members {
			for i, n := range ps.Nodes {
				if n.ID == m {
					nodeLane[i] = li
				}
			}
		}
	}
	for i := range nodeLane {
		if nodeLane[i] < 0 {
			nodeLane[i] = 0
		}
	}

	const margin = 0.8
	const lanePad = 0.45
	const headerSz = 0.55
	const gap = 0.75

	if dir == "LR" {
		// Horizontal swimlanes stacked top-to-bottom
		colWidths := make([]float64, maxLayer+1)
		for lv := 0; lv <= maxLayer; lv++ {
			for _, idx := range layerNodes[lv] {
				if widths[idx] > colWidths[lv] {
					colWidths[lv] = widths[idx]
				}
			}
			if colWidths[lv] < 1.6 {
				colWidths[lv] = 1.6
			}
		}
		colX := make([]float64, maxLayer+1)
		curX := margin + headerSz + 0.4
		for lv := 0; lv <= maxLayer; lv++ {
			colX[lv] = curX + colWidths[lv]/2
			curX += colWidths[lv] + gap
		}
		totalW = curX - gap + lanePad + margin

		curY := margin
		for li, g := range ps.Groups {
			maxInCell := 1
			cellNodes := map[int][]int{}
			maxH := 0.8
			for lv := 0; lv <= maxLayer; lv++ {
				for _, idx := range layerNodes[lv] {
					if nodeLane[idx] == li {
						cellNodes[lv] = append(cellNodes[lv], idx)
						if heights[idx] > maxH {
							maxH = heights[idx]
						}
					}
				}
				if len(cellNodes[lv]) > maxInCell {
					maxInCell = len(cellNodes[lv])
				}
			}
			laneH := float64(maxInCell)*maxH + float64(maxInCell-1)*0.35 + lanePad*2
			if laneH < 1.8 {
				laneH = 1.8
			}
			for lv := 0; lv <= maxLayer; lv++ {
				nodes := cellNodes[lv]
				for k, idx := range nodes {
					posX[idx] = colX[lv]
					posY[idx] = curY + lanePad + maxH/2 + float64(k)*(maxH+0.35)
				}
			}
			fill, border := colorPair(g.Color, "group")
			groups = append(groups, LayoutGroup{
				ID: g.ID, Label: g.Label, Fill: fill, Border: border,
				IsSwimlane: true, Horizontal: true,
				X1: round2(margin), Y1: round2(curY), X2: round2(totalW - margin), Y2: round2(curY + laneH),
			})
			curY += laneH
		}
		totalH = curY + margin
		return
	}

	// TB: Vertical swimlanes side-by-side
	rowHeights := make([]float64, maxLayer+1)
	for lv := 0; lv <= maxLayer; lv++ {
		for _, idx := range layerNodes[lv] {
			if heights[idx] > rowHeights[lv] {
				rowHeights[lv] = heights[idx]
			}
		}
		if rowHeights[lv] < 0.7 {
			rowHeights[lv] = 0.7
		}
	}
	rowY := make([]float64, maxLayer+1)
	curY := margin + headerSz + 0.4
	for lv := 0; lv <= maxLayer; lv++ {
		rowY[lv] = curY + rowHeights[lv]/2
		curY += rowHeights[lv] + gap
	}
	totalH = curY - gap + lanePad + margin

	curX := margin
	for li, g := range ps.Groups {
		maxInCell := 1
		cellNodes := map[int][]int{}
		maxW := 1.8
		for lv := 0; lv <= maxLayer; lv++ {
			for _, idx := range layerNodes[lv] {
				if nodeLane[idx] == li {
					cellNodes[lv] = append(cellNodes[lv], idx)
					if widths[idx] > maxW {
						maxW = widths[idx]
					}
				}
			}
			if len(cellNodes[lv]) > maxInCell {
				maxInCell = len(cellNodes[lv])
			}
		}
		laneW := float64(maxInCell)*maxW + float64(maxInCell-1)*0.35 + lanePad*2
		if laneW < 2.6 {
			laneW = 2.6
		}
		for lv := 0; lv <= maxLayer; lv++ {
			nodes := cellNodes[lv]
			for k, idx := range nodes {
				posX[idx] = curX + lanePad + maxW/2 + float64(k)*(maxW+0.35)
				posY[idx] = rowY[lv]
			}
		}
		fill, border := colorPair(g.Color, "group")
		groups = append(groups, LayoutGroup{
			ID: g.ID, Label: g.Label, Fill: fill, Border: border,
			IsSwimlane: true, Horizontal: false,
			X1: round2(curX), Y1: round2(margin), X2: round2(curX + laneW), Y2: round2(totalH - margin),
		})
		curX += laneW
	}
	totalW = curX + margin
	return
}

func buildStandardGroups(ps PageSpec, lNodes []LayoutNode, nodeByID map[string]LayoutNode) []LayoutGroup {
	var out []LayoutGroup
	for _, g := range ps.Groups {
		members := append([]string{}, g.Members...)
		if len(members) == 0 {
			for _, n := range ps.Nodes {
				if n.Group == g.ID {
					members = append(members, n.ID)
				}
			}
		}
		first := true
		var minX, minY, maxX, maxY float64
		for _, mid := range members {
			n, ok := nodeByID[mid]
			if !ok {
				continue
			}
			lx, rx := n.PinX-n.Width/2, n.PinX+n.Width/2
			by, ty := n.PinY-n.Height/2, n.PinY+n.Height/2
			if first {
				minX, maxX, minY, maxY = lx, rx, by, ty
				first = false
			} else {
				if lx < minX {
					minX = lx
				}
				if rx > maxX {
					maxX = rx
				}
				if by < minY {
					minY = by
				}
				if ty > maxY {
					maxY = ty
				}
			}
		}
		if first {
			continue
		}
		fill, border := colorPair(g.Color, "group")
		out = append(out, LayoutGroup{
			ID: g.ID, Label: g.Label, Fill: fill, Border: border,
			X1: round2(minX - 0.30), Y1: round2(minY - 0.25),
			X2: round2(maxX + 0.30), Y2: round2(maxY + 0.45),
		})
	}
	return out
}

func estimateNodeSize(label, shape string) (float64, float64) {
	lines := strings.Split(strings.ReplaceAll(label, "\r\n", "\n"), "\n")
	maxUnits := 0.0
	for _, ln := range lines {
		u := common.CJKDisplayWidth(ln)
		if u > maxUnits {
			maxUnits = u
		}
	}
	if maxUnits == 0 {
		maxUnits = float64(utf8.RuneCountInString(label))
	}
	w := math.Max(1.65, math.Min(3.4, 0.7+maxUnits*0.09))
	h := math.Max(0.65, 0.42+float64(len(lines))*0.24)
	if strings.EqualFold(shape, "decision") {
		w = math.Max(w, 2.05)
		h = math.Max(h, 0.98)
	}
	if strings.EqualFold(shape, "database") {
		h = math.Max(h, 0.85)
	}
	return w, h
}

func colorPair(color, shape string) (fill, border string) {
	switch strings.ToLower(strings.TrimSpace(color)) {
	case "blue":
		return "#E8F2FE", "#2B6CB0"
	case "green", "teal":
		return "#E6F7F1", "#1A7F64"
	case "amber", "yellow", "orange":
		return "#FEF5E0", "#B7791F"
	case "red", "coral":
		return "#FEEBEB", "#C53030"
	case "purple":
		return "#F3EEFF", "#6B46C1"
	case "gray":
		return "#F2F4F7", "#64748B"
	}
	switch strings.ToLower(strings.TrimSpace(shape)) {
	case "start", "end":
		return "#E6F7F1", "#1A7F64"
	case "decision":
		return "#FEF5E0", "#B7791F"
	case "database":
		return "#F3EEFF", "#6B46C1"
	case "note":
		return "#FFFBE0", "#B49128"
	case "service", "component":
		return "#E0F2FE", "#0284C7"
	case "group":
		return "#F8FAFC", "#94A3B8"
	default:
		return "#E8F2FE", "#2B6CB0"
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
