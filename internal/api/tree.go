// nodeKind classifies a tree node.

package api

import (
	"strconv"
	"strings"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// nodeKind classifies a tree node. A numeric path segment forms an array element.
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

// buildTree groups metrics by path. The data response and the schema both
// render from it, so they cannot drift.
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
			// A trailing numeric segment makes the element the metric itself.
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

// renderData produces the JSON data value. A negative historyCap keeps every
// sample; otherwise each history array keeps at most historyCap newest entries.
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

// renderSchema produces the JSON Schema fragment. Array items take the union of every element's properties.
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
