package coreutil

import (
	"win7harness/internal/office/vsdx"
)

// VSDXNode / VSDXEdge 是纯 Go 生成基础 Visio 图纸的输入。
type VSDXNode struct {
	ID    string
	Label string
	X     float64 // 英寸
	Y     float64
	W     float64
	H     float64
	Color string
}

type VSDXEdge struct {
	From string
	To   string
}

// WriteVSDX 生成合法的高标准 .vsdx（含几何图形与 1D 连接线），不依赖 Visio/COM。
func WriteVSDX(path, pageName string, nodes []VSDXNode, edges []VSDXEdge) error {
	vNodes := make([]vsdx.NodeSpec, len(nodes))
	for i, n := range nodes {
		vNodes[i] = vsdx.NodeSpec{
			ID:    n.ID,
			Label: n.Label,
			Color: n.Color,
		}
	}
	vEdges := make([]vsdx.EdgeSpec, len(edges))
	for i, e := range edges {
		vEdges[i] = vsdx.EdgeSpec{
			From: e.From,
			To:   e.To,
		}
	}
	_, _, err := vsdx.WriteDiagram(path, "", vsdx.DiagramSpec{
		PageName: pageName,
		Nodes:    vNodes,
		Edges:    vEdges,
	})
	return err
}
