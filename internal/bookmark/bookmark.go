// Package bookmark contains the browser independent bookmark model and the
// logic to merge one bookmark tree into another.
package bookmark

import (
	"net/url"
	"strings"
	"time"
)

// Node is a single bookmark or folder.
type Node struct {
	Title    string
	URL      string // empty for folders
	Folder   bool
	Children []*Node
	Added    time.Time

	// ID is the browser specific identifier of the node. It is empty for
	// nodes that were created by a merge and do not exist in the browser yet.
	ID string
	// Changed is set by a merge on existing folders that received new children.
	Changed bool
	// Native holds browser specific data that is needed to write an existing
	// node back without losing information.
	Native any
}

// IsNew reports whether the node does not exist in the browser yet.
func (n *Node) IsNew() bool { return n.ID == "" }

// Tree holds the root folders of a browser's bookmarks.
type Tree struct {
	Toolbar *Node
	// Menu is the bookmarks menu. It is nil for browsers without one.
	Menu   *Node
	Other  *Node
	Mobile *Node
}

// Roots returns all non-nil root folders together with a display name.
func (t *Tree) Roots() []NamedRoot {
	var roots []NamedRoot
	for _, r := range []NamedRoot{
		{"Toolbar", t.Toolbar},
		{"Menu", t.Menu},
		{"Other", t.Other},
		{"Mobile", t.Mobile},
	} {
		if r.Node != nil {
			roots = append(roots, r)
		}
	}
	return roots
}

// NamedRoot is a root folder with a display name.
type NamedRoot struct {
	Name string
	Node *Node
}

// Count returns the number of bookmarks (not folders) in the tree.
func (t *Tree) Count() int {
	n := 0
	for _, r := range t.Roots() {
		Walk(r.Node, func(node *Node) {
			if !node.Folder {
				n++
			}
		})
	}
	return n
}

// Walk calls fn for n and all of its descendants in depth-first order.
func Walk(n *Node, fn func(*Node)) {
	if n == nil {
		return
	}
	fn(n)
	for _, c := range n.Children {
		Walk(c, fn)
	}
}

// NormalizeURL returns a key that identifies a URL for duplicate detection.
// Scheme and host are compared case-insensitively and an empty path equals "/".
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return raw
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if u.Host != "" && u.Path == "" && u.RawPath == "" {
		u.Path = "/"
	}
	return u.String()
}
