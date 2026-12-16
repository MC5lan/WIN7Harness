// Package vsdx provides a pure-Go high-standard Visio (.vsdx) diagramming
// engine with 10 vector shape geometries, 1D orthogonal connectors, swimlane
// and barycenter layered layouts, multi-page support, and pure-Go SVG preview.
package vsdx

import "win7harness/internal/office/common"

// DiagramSpec is the declarative specification for a single- or multi-page Visio diagram.
type DiagramSpec struct {
	DiagramType string      `json:"diagram_type,omitempty"` // flowchart | architecture | org | swimlane
	Direction   string      `json:"direction,omitempty"`    // TB | LR
	PageName    string      `json:"page_name,omitempty"`
	Nodes       []NodeSpec  `json:"nodes,omitempty"`
	Edges       []EdgeSpec  `json:"edges,omitempty"`
	Groups      []GroupSpec `json:"groups,omitempty"`
	Pages       []PageSpec  `json:"pages,omitempty"`
}

// PageSpec defines one page in a multi-page Visio diagram.
type PageSpec struct {
	PageName    string      `json:"page_name,omitempty"`
	DiagramType string      `json:"diagram_type,omitempty"`
	Direction   string      `json:"direction,omitempty"`
	Nodes       []NodeSpec  `json:"nodes"`
	Edges       []EdgeSpec  `json:"edges,omitempty"`
	Groups      []GroupSpec `json:"groups,omitempty"`
}

// NodeSpec defines a diagram node.
type NodeSpec struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Shape string `json:"shape,omitempty"` // process | start | end | decision | data | database | document | note | service | component
	Group string `json:"group,omitempty"`
	Color string `json:"color,omitempty"`
}

// EdgeSpec defines a directed connector between two nodes.
type EdgeSpec struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Label  string `json:"label,omitempty"`
	Dashed bool   `json:"dashed,omitempty"`
}

// GroupSpec defines a container or swimlane.
type GroupSpec struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Color   string   `json:"color,omitempty"`
	Members []string `json:"members,omitempty"`
}

// Point is a 2D coordinate in Visio inches (bottom-left origin).
type Point struct {
	X float64
	Y float64
}

// LayoutPage holds computed geometry for one Visio page.
type LayoutPage struct {
	Name       string
	Direction  string
	PageWidth  float64
	PageHeight float64
	Groups     []LayoutGroup
	Nodes      []LayoutNode
	Edges      []LayoutEdge
}

// LayoutGroup holds computed bounds for a group/swimlane container.
type LayoutGroup struct {
	ShapeID    int
	ID         string
	Label      string
	Fill       string
	Border     string
	IsSwimlane bool
	Horizontal bool
	X1, Y1     float64
	X2, Y2     float64
}

// LayoutNode holds computed center/size and shape ID for a node.
type LayoutNode struct {
	ShapeID int
	ID      string
	Label   string
	Shape   string
	Fill    string
	Border  string
	PinX    float64
	PinY    float64
	Width   float64
	Height  float64
}

// LayoutEdge holds computed orthogonal waypoints and connector shape ID.
type LayoutEdge struct {
	ShapeID   int
	FromID    int
	ToID      int
	From      string
	To        string
	Label     string
	Dashed    bool
	Waypoints []Point
}

// BuildResult summarizes the generated .vsdx file and optional SVG preview.
type BuildResult struct {
	OutputPath string            `json:"output_path"`
	SVGPath    string            `json:"svg_path,omitempty"`
	Pages      int               `json:"pages"`
	Nodes      int               `json:"nodes"`
	Edges      int               `json:"edges"`
	Lint       common.LintReport `json:"lint"`
}
