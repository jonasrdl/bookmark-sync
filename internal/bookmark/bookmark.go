package bookmark

import (
	"net/url"
	"strings"
	"time"
)

type Node struct {
	Title    string
	URL      string
	Folder   bool
	Children []*Node
	Added    time.Time

	ID      string
	Changed bool
	Native  any
}

func (n *Node) IsNew() bool { return n.ID == "" }

type Tree struct {
	Toolbar *Node
	Menu    *Node
	Other   *Node
	Mobile  *Node
}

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

type NamedRoot struct {
	Name string
	Node *Node
}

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

func Walk(n *Node, fn func(*Node)) {
	if n == nil {
		return
	}
	fn(n)
	for _, c := range n.Children {
		Walk(c, fn)
	}
}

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
