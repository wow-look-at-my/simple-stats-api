package api

import (
	"strconv"
	"strings"

	"stats-api/internal/metrics"
)

// metricTree groups metrics into a nested structure by their '/'-separated
// paths. It is built once per request and rendered into both the data response
// and the JSON schema, so the two cannot drift. Numeric path segments
// (e.g. gpu/0/...) form arrays; everything else forms objects.
type nodeKind int

const (
	kindObject nodeKind = iota
	kindArray
	kindLeaf
)

type treeNode struct {
	kind     nodeKind
	children map[string]*treeNode // kindObject
	items    []*treeNode          // kindArray
	metric   metrics.Metric       // kindLeaf
}

func newObjectNode() *treeNode {
	return &treeNode{kind: kindObject, children: map[string]*treeNode{}}
}

// buildTree assembles a metricTree rooted at an object node.
func buildTree(all []metrics.Metric) *treeNode {
	root := newObjectNode()
	for _, m := range all {
		root.insert(strings.Split(m.Path(), "/"), m)
	}
	return root
}

func (n *treeNode) insert(parts []string, m metrics.Metric) {
	if len(parts) == 1 {
		n.children[parts[0]] = &treeNode{kind: kindLeaf, metric: m}
		return
	}

	key := parts[0]
	if isNumeric(parts[1]) {
		arr, ok := n.children[key]
		if !ok || arr.kind != kindArray {
			arr = &treeNode{kind: kindArray}
			n.children[key] = arr
		}
		idx := parseInt(parts[1])
		for len(arr.items) <= idx {
			arr.items = append(arr.items, newObjectNode())
		}
		if len(parts) == 2 {
			// The numeric segment is the last one, so the element is the metric
			// itself (a/0) rather than an object of metrics (a/0/b).
			arr.items[idx] = &treeNode{kind: kindLeaf, metric: m}
			return
		}
		arr.items[idx].insert(parts[2:], m)
		return
	}

	obj, ok := n.children[key]
	if !ok || obj.kind != kindObject {
		obj = newObjectNode()
		n.children[key] = obj
	}
	obj.insert(parts[1:], m)
}

// renderData produces the JSON data value for this node. historyCap < 0
// keeps every retained sample; otherwise each history array is cut to at
// most historyCap entries (newest first, so the cut drops the oldest).
func (n *treeNode) renderData(historyCap int) interface{} {
	switch n.kind {
	case kindLeaf:
		j := n.metric.ToJSON()
		if historyCap >= 0 && len(j.History) > historyCap {
			j.History = j.History[:historyCap]
		}
		return j
	case kindArray:
		arr := make([]interface{}, len(n.items))
		for i, it := range n.items {
			arr[i] = it.renderData(historyCap)
		}
		return arr
	default:
		obj := make(map[string]interface{}, len(n.children))
		for k, c := range n.children {
			obj[k] = c.renderData(historyCap)
		}
		return obj
	}
}

// renderSchema produces the JSON Schema fragment for this node. Array item
// properties are the union across all elements (all GPUs share a shape).
func (n *treeNode) renderSchema() map[string]interface{} {
	switch n.kind {
	case kindLeaf:
		return metricJSONSchema
	case kindArray:
		props := map[string]interface{}{}
		for _, it := range n.items {
			if it.kind == kindLeaf {
				return map[string]interface{}{"type": "array", "items": metricJSONSchema}
			}
			for k, c := range it.children {
				props[k] = c.renderSchema()
			}
		}
		return map[string]interface{}{
			"type": "array",
			"items": map[string]interface{}{
				"type":                 "object",
				"additionalProperties": false,
				"properties":           props,
			},
		}
	default:
		props := map[string]interface{}{}
		for k, c := range n.children {
			props[k] = c.renderSchema()
		}
		return map[string]interface{}{
			"type":                 "object",
			"additionalProperties": false,
			"properties":           props,
		}
	}
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func parseInt(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
