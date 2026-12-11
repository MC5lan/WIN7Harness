package tools

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"win7harness/internal/coreutil"
	"win7harness/internal/office/common"
	"win7harness/internal/office/vsdx"
)

func init() {
	register(Tool{
		Name: "visio_draw",
		Desc: "读写与绘制高标准 Visio 图纸（.vsdx/.vsd），支持泳道/架构布局、正交连接线、多页、SVG 预览及导出 PNG/PDF。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["probe","read","create","export"],"description":"操作类型：probe 检测本机 Visio，read 读取图纸结构，create 绘制高标准流程图/架构图/泳道图，export 导出 PNG/SVG/PDF"},
    "path":{"type":"string","description":"源图纸路径（read/export 时使用）"},
    "output_path":{"type":"string","description":"输出 .vsdx/.vsd 路径（create）或导出文件路径（export）"},
    "diagram_type":{"type":"string","enum":["flowchart","architecture","org","swimlane"],"description":"图表类型，默认 flowchart"},
    "direction":{"type":"string","enum":["TB","LR"],"description":"排版方向：TB 从上到下，LR 从左到右，默认 TB"},
    "page_name":{"type":"string","description":"Visio 页面名称（可选）"},
    "nodes":{"type":"array","description":"节点列表：{id, label, shape(process/start/end/decision/data/database/document/note/service/component), group, color}","items":{"type":"object"}},
    "edges":{"type":"array","description":"连线列表：{from, to, label, dashed}","items":{"type":"object"}},
    "groups":{"type":"array","description":"分组/泳道容器（可选）：{id, label, color, members}","items":{"type":"object"}},
    "pages":{"type":"array","description":"多页图纸数组（可选）：[{page_name,diagram_type,direction,nodes,edges,groups}]","items":{"type":"object"}},
    "auto_layout":{"type":"boolean","description":"保存前是否额外调用 Visio 自动重排，默认 false（使用确定性分层正交布局）"},
    "export_svg":{"type":"boolean","description":"create 后是否同步生成纯 Go .svg 预览图（默认 true，零依赖）"},
    "export_image":{"type":"boolean","description":"create 后是否尝试调用本机 Visio 导出同名 .png 预览图，默认 false"},
    "export_pdf":{"type":"boolean","description":"create 后是否尝试调用本机 Visio 导出同名 .pdf，默认 false"},
    "export_path":{"type":"string","description":"export 动作的目标文件（.png/.svg/.pdf）"}
  },
  "required":["action"]
}`,
		Run: runVisioDraw,
	})
}

type visioNodeSpec struct {
	ID    string
	Label string
	Shape string
	Group string
	Color string
}

type visioEdgeSpec struct {
	From   string
	To     string
	Label  string
	Dashed bool
}

type visioGroupSpec struct {
	ID      string
	Label   string
	Color   string
	Members []string
}

type visioDiagramSpec struct {
	DiagramType string
	Direction   string
	PageName    string
	AutoLayout  bool
	Nodes       []visioNodeSpec
	Edges       []visioEdgeSpec
	Groups      []visioGroupSpec
}

type visioJobXML struct {
	XMLName    xml.Name        `xml:"visio_job"`
	Action     string          `xml:"action"`
	InputPath  string          `xml:"input_path,omitempty"`
	OutputPath string          `xml:"output_path,omitempty"`
	PNGPath    string          `xml:"png_path,omitempty"`
	PDFPath    string          `xml:"pdf_path,omitempty"`
	PageName   string          `xml:"page_name,omitempty"`
	PageWidth  float64         `xml:"page_width,omitempty"`
	PageHeight float64         `xml:"page_height,omitempty"`
	AutoLayout int             `xml:"auto_layout,omitempty"`
	Groups     []visioGroupXML `xml:"groups>group,omitempty"`
	Nodes      []visioNodeXML  `xml:"nodes>node,omitempty"`
	Edges      []visioEdgeXML  `xml:"edges>edge,omitempty"`
}

type visioGroupXML struct {
	ID     string  `xml:"id"`
	Label  string  `xml:"label"`
	Fill   string  `xml:"fill"`
	Border string  `xml:"border"`
	X1     float64 `xml:"x1"`
	Y1     float64 `xml:"y1"`
	X2     float64 `xml:"x2"`
	Y2     float64 `xml:"y2"`
}

type visioNodeXML struct {
	ID     string  `xml:"id"`
	Label  string  `xml:"label"`
	Shape  string  `xml:"shape"`
	Fill   string  `xml:"fill"`
	Border string  `xml:"border"`
	PinX   float64 `xml:"pin_x"`
	PinY   float64 `xml:"pin_y"`
	Width  float64 `xml:"width"`
	Height float64 `xml:"height"`
}

type visioEdgeXML struct {
	From   string  `xml:"from"`
	To     string  `xml:"to"`
	Label  string  `xml:"label,omitempty"`
	Dashed int     `xml:"dashed,omitempty"`
	X1     float64 `xml:"x1"`
	Y1     float64 `xml:"y1"`
	X2     float64 `xml:"x2"`
	Y2     float64 `xml:"y2"`
}

func runVisioDraw(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "probe":
		return Result{Output: common.ProbeSuite(false).FormatReport(), Display: true, Title: "Visio 本机环境检测"}, nil

	case "read":
		p, err := prepareOfficeReadPath(ctx, Get(args, "path"), "读取 Visio 图纸")
		if err != nil {
			return Result{}, err
		}
		if strings.EqualFold(filepath.Ext(p), ".vsdx") {
			raw, rerr := os.ReadFile(p)
			if rerr != nil {
				return Result{}, rerr
			}
			txt, verr := coreutil.ExtractVSDXText(raw)
			if verr != nil {
				return Result{}, verr
			}
			return Result{Output: txt, Display: true, Title: "读取 Visio：" + filepath.Base(p)}, nil
		}
		out, err := runOfficeScript(ctx, visioPSScript, visioJobXML{Action: "read", InputPath: p}, 60*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "读取 Visio：" + filepath.Base(p)}, nil

	case "create":
		rawOut := firstNonBlank(Get(args, "output_path"), Get(args, "path"))
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".vsdx", "绘制 Visio 图纸")
		if err != nil {
			return Result{}, err
		}

		// Primary Pure-Go high-standard .vsdx + SVG path
		if strings.EqualFold(filepath.Ext(outPath), ".vsdx") {
			var dspec vsdx.DiagramSpec
			if raw, err := json.Marshal(args); err == nil {
				_ = json.Unmarshal(raw, &dspec)
			}
			if len(dspec.Pages) == 0 && len(dspec.Nodes) == 0 {
				return Result{}, fmt.Errorf("create 动作需要提供非空的 nodes 节点列表或 pages")
			}
			svgPath := ""
			if GetBool(args, "export_svg", true) {
				svgPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".svg"
			}
			res, _, err := vsdx.WriteDiagram(outPath, svgPath, dspec)
			if err != nil {
				return Result{}, err
			}
			var msg strings.Builder
			fmt.Fprintf(&msg, "已绘制 Visio 图纸：%s（%d 页，%d 节点，%d 连线）", res.OutputPath, res.Pages, res.Nodes, res.Edges)
			if res.SVGPath != "" {
				msg.WriteString("\n已同步生成纯 Go SVG 预览：" + res.SVGPath)
			}
			if ls := res.Lint.Summary(); ls != "" {
				msg.WriteString("\n\n" + ls)
			}
			wantPNG := GetBool(args, "export_image", false)
			wantPDF := GetBool(args, "export_pdf", false)
			if wantPNG || wantPDF {
				if common.ProbeSuite(false).Visio.Available {
					if wantPNG {
						pngOut := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".png"
						if _, cerr := runOfficeScript(ctx, visioPSScript, visioJobXML{Action: "export", InputPath: outPath, OutputPath: pngOut, PageName: dspec.PageName}, 90*time.Second); cerr == nil {
							msg.WriteString("\n已导出 PNG 预览：" + pngOut)
						}
					}
					if wantPDF {
						pdfOut := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
						if _, cerr := runOfficeScript(ctx, visioPSScript, visioJobXML{Action: "export", InputPath: outPath, OutputPath: pdfOut, PageName: dspec.PageName}, 90*time.Second); cerr == nil {
							msg.WriteString("\n已导出 PDF：" + pdfOut)
						}
					}
				} else {
					msg.WriteString("\n[提示] 本机未安装 Visio，已使用 SVG 预览替代 PNG/PDF。")
				}
			}
			return Result{Output: msg.String(), Display: true, Title: "已绘制 Visio：" + filepath.Base(outPath)}, nil
		}

		// Legacy .vsd path via Visio COM
		spec, err := parseVisioSpec(args)
		if err != nil {
			return Result{}, err
		}
		job := layoutVisioDiagram(spec)
		job.Action = "create"
		job.OutputPath = outPath
		if GetBool(args, "export_image", true) {
			job.PNGPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".png"
		}
		if GetBool(args, "export_pdf", false) {
			job.PDFPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".pdf"
		}
		out, err := runOfficeScript(ctx, visioPSScript, job, 120*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已绘制 Visio：" + filepath.Base(outPath)}, nil

	case "export":
		srcPath, err := prepareOfficeReadPath(ctx, Get(args, "path"), "读取 Visio 图纸以导出")
		if err != nil {
			return Result{}, err
		}
		rawOut := firstNonBlank(Get(args, "export_path"), Get(args, "output_path"))
		if rawOut == "" {
			rawOut = strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".png"
		}
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".png", "导出 Visio 图纸")
		if err != nil {
			return Result{}, err
		}
		out, err := runOfficeScript(ctx, visioPSScript, visioJobXML{
			Action:     "export",
			InputPath:  srcPath,
			OutputPath: outPath,
			PageName:   strings.TrimSpace(Get(args, "page_name")),
		}, 90*time.Second)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: out, Display: true, Title: "已导出 Visio：" + filepath.Base(outPath)}, nil

	default:
		return Result{}, fmt.Errorf("不支持的 visio_draw action=%q（支持 probe/read/create/export）", action)
	}
}

func parseVisioSpec(args map[string]interface{}) (visioDiagramSpec, error) {
	spec := visioDiagramSpec{
		DiagramType: strings.ToLower(firstNonBlank(Get(args, "diagram_type"), "flowchart")),
		Direction:   strings.ToUpper(firstNonBlank(Get(args, "direction"), "TB")),
		PageName:    strings.TrimSpace(Get(args, "page_name")),
		AutoLayout:  GetBool(args, "auto_layout", false),
	}
	if spec.Direction != "LR" {
		spec.Direction = "TB"
	}
	rawNodes, ok := args["nodes"].([]interface{})
	if !ok || len(rawNodes) == 0 {
		return spec, fmt.Errorf("create 动作需要提供非空的 nodes 节点列表")
	}
	seenIDs := map[string]bool{}
	for idx, item := range rawNodes {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		id := strings.TrimSpace(fmt.Sprint(m["id"]))
		if id == "" || id == "<nil>" {
			id = fmt.Sprintf("n%d", idx+1)
		}
		if seenIDs[id] {
			continue
		}
		seenIDs[id] = true
		label := strings.TrimSpace(fmt.Sprint(m["label"]))
		if label == "" || label == "<nil>" {
			label = id
		}
		shape := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["shape"])))
		if shape == "" || shape == "<nil>" {
			shape = "process"
		}
		grp := strings.TrimSpace(fmt.Sprint(m["group"]))
		if grp == "<nil>" {
			grp = ""
		}
		col := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["color"])))
		if col == "<nil>" {
			col = ""
		}
		spec.Nodes = append(spec.Nodes, visioNodeSpec{
			ID: id, Label: label, Shape: shape, Group: grp, Color: col,
		})
	}
	if len(spec.Nodes) == 0 {
		return spec, fmt.Errorf("未解析到有效节点")
	}

	if rawEdges, ok := args["edges"].([]interface{}); ok {
		for _, item := range rawEdges {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			from := strings.TrimSpace(fmt.Sprint(m["from"]))
			to := strings.TrimSpace(fmt.Sprint(m["to"]))
			if from == "" || to == "" || !seenIDs[from] || !seenIDs[to] {
				continue
			}
			lbl := strings.TrimSpace(fmt.Sprint(m["label"]))
			if lbl == "<nil>" {
				lbl = ""
			}
			dashed := false
			if b, ok := m["dashed"].(bool); ok {
				dashed = b
			}
			spec.Edges = append(spec.Edges, visioEdgeSpec{
				From: from, To: to, Label: lbl, Dashed: dashed,
			})
		}
	}

	if rawGroups, ok := args["groups"].([]interface{}); ok {
		for idx, item := range rawGroups {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			id := strings.TrimSpace(fmt.Sprint(m["id"]))
			if id == "" || id == "<nil>" {
				id = fmt.Sprintf("g%d", idx+1)
			}
			lbl := strings.TrimSpace(fmt.Sprint(m["label"]))
			if lbl == "" || lbl == "<nil>" {
				lbl = id
			}
			col := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["color"])))
			if col == "<nil>" {
				col = ""
			}
			var members []string
			if rm, ok := m["members"].([]interface{}); ok {
				for _, x := range rm {
					members = append(members, strings.TrimSpace(fmt.Sprint(x)))
				}
			}
			spec.Groups = append(spec.Groups, visioGroupSpec{
				ID: id, Label: lbl, Color: col, Members: members,
			})
		}
	}
	return spec, nil
}

// layoutVisioDiagram 纯 Go 确定性分层布局：计算每个节点在 Visio（英寸，左下角原点）中的坐标与页面尺寸。
func layoutVisioDiagram(spec visioDiagramSpec) visioJobXML {
	nCount := len(spec.Nodes)
	idxByID := make(map[string]int, nCount)
	adj := make([][]int, nCount)
	inDeg := make([]int, nCount)
	for i, n := range spec.Nodes {
		idxByID[n.ID] = i
	}
	for _, e := range spec.Edges {
		u, ok1 := idxByID[e.From]
		v, ok2 := idxByID[e.To]
		if ok1 && ok2 && u != v {
			adj[u] = append(adj[u], v)
			inDeg[v]++
		}
	}

	// 拓扑分层（有环时按队列剩余节点破环推进，保证不会死循环）。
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

	widths := make([]float64, nCount)
	heights := make([]float64, nCount)
	for i, n := range spec.Nodes {
		w, h := estimateVisioNodeSize(n.Label, n.Shape)
		widths[i] = w
		heights[i] = h
	}

	const gapX = 0.75
	const gapY = 0.70
	const margin = 1.0

	posX := make([]float64, nCount) // relative to top-left positive X
	posY := make([]float64, nCount) // relative to top-left positive Y downward

	totalW := 0.0
	totalH := 0.0

	if spec.Direction == "LR" {
		curX := margin
		for lv := 0; lv <= maxLayer; lv++ {
			idxs := layerNodes[lv]
			colW := 0.0
			colH := 0.0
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
	} else {
		curY := margin
		for lv := 0; lv <= maxLayer; lv++ {
			idxs := layerNodes[lv]
			rowH := 0.0
			rowW := 0.0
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
	}

	// 将每层居中对齐并转换成 Visio 左下角原点坐标系（Y 向上）。
	pageW := math.Max(11.69, totalW)
	pageH := math.Max(8.27, totalH)

	if spec.Direction == "TB" {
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

	nodesXML := make([]visioNodeXML, nCount)
	nodeCenter := make(map[string][2]float64, nCount)
	for i, n := range spec.Nodes {
		pinX := round2(posX[i])
		pinY := round2(pageH - posY[i])
		fill, border := visioColorPair(n.Color, n.Shape)
		nodesXML[i] = visioNodeXML{
			ID:     n.ID,
			Label:  n.Label,
			Shape:  n.Shape,
			Fill:   fill,
			Border: border,
			PinX:   pinX,
			PinY:   pinY,
			Width:  round2(widths[i]),
			Height: round2(heights[i]),
		}
		nodeCenter[n.ID] = [2]float64{pinX, pinY}
	}

	edgesXML := make([]visioEdgeXML, len(spec.Edges))
	for i, e := range spec.Edges {
		c1 := nodeCenter[e.From]
		c2 := nodeCenter[e.To]
		dashed := 0
		if e.Dashed {
			dashed = 1
		}
		edgesXML[i] = visioEdgeXML{
			From:   e.From,
			To:     e.To,
			Label:  e.Label,
			Dashed: dashed,
			X1:     c1[0],
			Y1:     c1[1],
			X2:     c2[0],
			Y2:     c2[1],
		}
	}

	groupsXML := buildVisioGroupsXML(spec, nodesXML)

	autoLay := 0
	if spec.AutoLayout {
		autoLay = 1
	}
	return visioJobXML{
		PageName:   spec.PageName,
		PageWidth:  round2(pageW),
		PageHeight: round2(pageH),
		AutoLayout: autoLay,
		Groups:     groupsXML,
		Nodes:      nodesXML,
		Edges:      edgesXML,
	}
}

func buildVisioGroupsXML(spec visioDiagramSpec, nodesXML []visioNodeXML) []visioGroupXML {
	if len(spec.Groups) == 0 {
		return nil
	}
	nodeByID := make(map[string]visioNodeXML, len(nodesXML))
	for _, n := range nodesXML {
		nodeByID[n.ID] = n
	}
	var out []visioGroupXML
	for _, g := range spec.Groups {
		members := append([]string{}, g.Members...)
		if len(members) == 0 {
			for _, n := range spec.Nodes {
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
		fill, border := visioColorPair(g.Color, "group")
		out = append(out, visioGroupXML{
			ID:     g.ID,
			Label:  g.Label,
			Fill:   fill,
			Border: border,
			X1:     round2(minX - 0.30),
			Y1:     round2(minY - 0.25),
			X2:     round2(maxX + 0.30),
			Y2:     round2(maxY + 0.45),
		})
	}
	return out
}

func estimateVisioNodeSize(label, shape string) (float64, float64) {
	lines := strings.Split(strings.ReplaceAll(label, "\r\n", "\n"), "\n")
	maxUnits := 0
	for _, ln := range lines {
		units := 0
		for _, r := range ln {
			if r > 0x7f {
				units += 2
			} else {
				units++
			}
		}
		if units > maxUnits {
			maxUnits = units
		}
	}
	if maxUnits == 0 {
		maxUnits = utf8.RuneCountInString(label)
	}
	w := math.Max(1.6, math.Min(3.4, 0.7+float64(maxUnits)*0.085))
	h := math.Max(0.65, 0.42+float64(len(lines))*0.24)
	if shape == "decision" {
		w = math.Max(w, 2.0)
		h = math.Max(h, 0.95)
	}
	return w, h
}

func visioColorPair(color, shape string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(color)) {
	case "blue":
		return "RGB(232,242,254)", "RGB(43,108,176)"
	case "green", "teal":
		return "RGB(230,247,241)", "RGB(26,127,100)"
	case "amber", "yellow", "orange":
		return "RGB(254,245,224)", "RGB(183,121,31)"
	case "red", "coral":
		return "RGB(254,235,235)", "RGB(197,48,48)"
	case "purple":
		return "RGB(243,238,255)", "RGB(107,70,193)"
	case "gray":
		return "RGB(242,244,247)", "RGB(100,116,139)"
	}
	switch shape {
	case "start", "end":
		return "RGB(230,247,241)", "RGB(26,127,100)"
	case "decision":
		return "RGB(254,245,224)", "RGB(183,121,31)"
	case "database":
		return "RGB(243,238,255)", "RGB(107,70,193)"
	case "note":
		return "RGB(255,251,224)", "RGB(180,145,40)"
	case "group":
		return "RGB(248,250,252)", "RGB(148,163,184)"
	default:
		return "RGB(232,242,254)", "RGB(43,108,176)"
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

const visioPSScript = `param([string]$XmlPath, [string]$OutPath, [string]$PidPath)
$ErrorActionPreference = "Stop"

function Write-Out([string]$Text) {
  [System.IO.File]::WriteAllText($OutPath, $Text, [System.Text.Encoding]::UTF8)
}

$xml = New-Object System.Xml.XmlDocument
$xml.Load($XmlPath)
$job = $xml.visio_job
$action = [string]$job.action

$vis = $null
$doc = $null
$stencil = $null

function Release-Com($obj) {
  if ($obj -ne $null) {
    try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($obj) } catch {}
  }
}

function Create-VisioApp() {
  $before = @{}
  foreach ($p in (Get-Process -Name "VISIO" -ErrorAction SilentlyContinue)) { $before[$p.Id] = $true }
  try {
    $app = New-Object -ComObject Visio.InvisibleApp
  } catch {
    $app = New-Object -ComObject Visio.Application
    try { $app.Visible = $false } catch {}
  }
  if ($PidPath -ne "") {
    $newPids = @()
    foreach ($p in (Get-Process -Name "VISIO" -ErrorAction SilentlyContinue)) {
      if (-not $before.ContainsKey($p.Id)) { $newPids += [string]$p.Id }
    }
    if ($newPids.Count -gt 0) {
      [System.IO.File]::WriteAllText($PidPath, ($newPids -join [Environment]::NewLine), [System.Text.Encoding]::UTF8)
    }
  }
  try { $app.AlertResponse = 1 } catch {}
  return $app
}

try {
  $vis = Create-VisioApp

  if ($action -eq "probe") {
    Write-Out ("Visio COM 可用，版本: " + $vis.Version)
    exit 0
  }

  if ($action -eq "read") {
    $doc = $vis.Documents.OpenEx([string]$job.input_path, 2) # visOpenRO
    $sb = New-Object System.Text.StringBuilder
    foreach ($pg in $doc.Pages) {
      [void]$sb.AppendLine("## 页面：" + $pg.Name)
      [void]$sb.AppendLine("")
      [void]$sb.AppendLine("### 节点与文本")
      foreach ($sh in $pg.Shapes) {
        $t = ([string]$sh.Text).Trim()
        if ($t -ne "") {
          [void]$sb.AppendLine("- #" + $sh.ID + " (" + $sh.Name + "): " + ($t -replace "\r?\n", " "))
        }
      }
      if ($pg.Connects.Count -gt 0) {
        [void]$sb.AppendLine("")
        [void]$sb.AppendLine("### 连接关系")
        foreach ($cn in $pg.Connects) {
          [void]$sb.AppendLine("- " + $cn.FromSheet.Name + "." + $cn.FromCell.Name + " -> " + $cn.ToSheet.Name + " (" + $cn.ToSheet.Text.Trim() + ")")
        }
      }
      [void]$sb.AppendLine("")
    }
    Write-Out $sb.ToString().Trim()
    exit 0
  }

  if ($action -eq "export") {
    $doc = $vis.Documents.OpenEx([string]$job.input_path, 2)
    $outFile = [string]$job.output_path
    $ext = [System.IO.Path]::GetExtension($outFile).ToLower()
    if ($ext -eq ".pdf") {
      $doc.ExportAsFixedFormat(1, $outFile, 1, 0) # visFixedFormatPDF
    } else {
      $pg = $doc.Pages.Item(1)
      $wantPage = [string]$job.page_name
      if ($wantPage -ne "") {
        foreach ($cand in $doc.Pages) {
          if ($cand.Name -eq $wantPage) { $pg = $cand; break }
        }
      }
      $pg.Export($outFile)
    }
    Write-Out ("已导出 Visio: " + $outFile)
    exit 0
  }

  if ($action -eq "create") {
    $doc = $vis.Documents.Add("")
    $pg = $doc.Pages.Item(1)
    if ([string]$job.page_name -ne "") { try { $pg.Name = [string]$job.page_name } catch {} }
    try {
      $pg.PageSheet.CellsU("PageWidth").FormulaU = ([string]$job.page_width) + " in"
      $pg.PageSheet.CellsU("PageHeight").FormulaU = ([string]$job.page_height) + " in"
    } catch {}

    # 1) 分组容器（置于底层）
    if ($job.groups -ne $null) {
      foreach ($g in $job.groups.group) {
        $gs = $pg.DrawRectangle([double]$g.x1, [double]$g.y1, [double]$g.x2, [double]$g.y2)
        $gs.Text = [string]$g.label
        try {
          $gs.CellsU("FillForegnd").FormulaU = [string]$g.fill
          $gs.CellsU("LineColor").FormulaU = [string]$g.border
          $gs.CellsU("LinePattern").FormulaU = "2"
          $gs.CellsU("Rounding").FormulaU = "0.08 in"
          $gs.CellsU("VerticalAlign").FormulaU = "0"
          $gs.CellsU("Para.HorzAlign").FormulaU = "0"
          $gs.CellsU("Char.Style").FormulaU = "1"
          $gs.CellsU("Char.Size").FormulaU = "10 pt"
          $gs.SendToBack()
        } catch {}
      }
    }

    # 2) 节点形状
    $shapeMap = @{}
    foreach ($n in $job.nodes.node) {
      $cx = [double]$n.pin_x; $cy = [double]$n.pin_y
      $w = [double]$n.width; $h = [double]$n.height
      $x1 = $cx - $w / 2.0; $y1 = $cy - $h / 2.0
      $x2 = $cx + $w / 2.0; $y2 = $cy + $h / 2.0
      $kind = [string]$n.shape
      if ($kind -eq "decision") {
        $pts = [double[]]@($cx, $y2, $x2, $cy, $cx, $y1, $x1, $cy, $cx, $y2)
        $sh = $pg.DrawPolyline($pts, 0)
      } else {
        $sh = $pg.DrawRectangle($x1, $y1, $x2, $y2)
        try {
          if ($kind -eq "start" -or $kind -eq "end") {
            $sh.CellsU("Rounding").FormulaU = "0.28 in"
          } elseif ($kind -eq "process" -or $kind -eq "data" -or $kind -eq "database") {
            $sh.CellsU("Rounding").FormulaU = "0.06 in"
          }
        } catch {}
      }
      $sh.Text = [string]$n.label
      try {
        $sh.CellsU("FillForegnd").FormulaU = [string]$n.fill
        $sh.CellsU("LineColor").FormulaU = [string]$n.border
        $sh.CellsU("LineWeight").FormulaU = "1 pt"
        $sh.CellsU("Char.Size").FormulaU = "10 pt"
      } catch {}
      $shapeMap[[string]$n.id] = $sh
    }

    # 3) 尝试加载内置动态连接线模具；失败时自动退回带箭头直线，确保 100% 成功。
    $connMaster = $null
    foreach ($stName in @("CONNEC_M.VSSX", "CONNEC_M.VSS", "CONNEC_U.VSSX", "CONNEC_U.VSS")) {
      try {
        $stencil = $vis.Documents.OpenEx($stName, 68) # visOpenRO + visOpenHidden
        $connMaster = $stencil.Masters.ItemU("Dynamic connector")
        if ($connMaster -ne $null) { break }
      } catch {}
    }

    if ($job.edges -ne $null) {
      foreach ($e in $job.edges.edge) {
        $s1 = $shapeMap[[string]$e.from]
        $s2 = $shapeMap[[string]$e.to]
        $cn = $null
        if ($connMaster -ne $null -and $s1 -ne $null -and $s2 -ne $null) {
          try {
            $cn = $pg.Drop($connMaster, 0, 0)
            $cn.CellsU("BeginX").GlueTo($s1.CellsU("PinX"))
            $cn.CellsU("EndX").GlueTo($s2.CellsU("PinX"))
          } catch { $cn = $null }
        }
        if ($cn -eq $null) {
          $cn = $pg.DrawLine([double]$e.x1, [double]$e.y1, [double]$e.x2, [double]$e.y2)
        }
        try {
          $cn.CellsU("EndArrow").FormulaU = "4"
          $cn.CellsU("LineColor").FormulaU = "RGB(71,85,105)"
          $cn.CellsU("LineWeight").FormulaU = "1 pt"
          if ([string]$e.dashed -eq "1") { $cn.CellsU("LinePattern").FormulaU = "2" }
          if ([string]$e.label -ne "") {
            $cn.Text = [string]$e.label
            $cn.CellsU("Char.Size").FormulaU = "9 pt"
          }
        } catch {}
      }
    }

    if ([string]$job.auto_layout -eq "1") {
      try { $pg.Layout() } catch {}
    }

    $doc.SaveAs([string]$job.output_path)
    $msg = "已生成 Visio 图纸: " + [string]$job.output_path
    if ([string]$job.png_path -ne "") {
      $pg.Export([string]$job.png_path)
      $msg += [Environment]::NewLine + "已导出预览图: " + [string]$job.png_path
    }
    if ([string]$job.pdf_path -ne "") {
      $doc.ExportAsFixedFormat(1, [string]$job.pdf_path, 1, 0)
      $msg += [Environment]::NewLine + "已同时导出 PDF: " + [string]$job.pdf_path
    }
    Write-Out $msg
    exit 0
  }

  throw ("未知 action: " + $action)
} catch {
  Write-Out ("ERROR: " + $_.Exception.Message)
  exit 1
} finally {
  if ($stencil -ne $null) {
    try { $stencil.Close() } catch {}
    Release-Com $stencil
  }
  if ($doc -ne $null) {
    try { $doc.Saved = $true; $doc.Close() } catch {}
    Release-Com $doc
  }
  if ($vis -ne $null) {
    try { $vis.Quit() } catch {}
    Release-Com $vis
  }
  [GC]::Collect()
  [GC]::WaitForPendingFinalizers()
}
`
