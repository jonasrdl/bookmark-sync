package bookmark

import "time"

// MenuFolderTitle is the name of the folder that receives the bookmarks menu
// of the source when the destination has no bookmarks menu.
const MenuFolderTitle = "Bookmarks Menu"

// Addition describes a bookmark that a merge added to the destination.
type Addition struct {
	Path  string // folder path, e.g. "Toolbar/News"
	Title string
	URL   string
}

// Result summarizes a merge.
type Result struct {
	Added   []Addition
	Folders int // number of folders created
	Skipped int // bookmarks the destination does not support
}

// Options configure a merge.
type Options struct {
	// Accept reports whether the destination can store the given URL.
	// If nil, all URLs are accepted.
	Accept func(url string) bool
	// Now is used for nodes without a creation date. Defaults to time.Now.
	Now func() time.Time
}

// Merge adds all bookmarks of src that are missing in dst to dst. Bookmarks
// are identified by their (normalized) URL, so a bookmark that exists anywhere
// in dst is not added again. The folder structure of src is recreated; folders
// are matched by title. Nothing is ever removed from dst.
func Merge(dst, src *Tree, opts Options) Result {
	m := &merger{seen: map[string]bool{}, opts: opts}
	if m.opts.Now == nil {
		m.opts.Now = time.Now
	}
	for _, r := range dst.Roots() {
		Walk(r.Node, func(n *Node) {
			if !n.Folder {
				m.seen[NormalizeURL(n.URL)] = true
			}
		})
	}

	m.mergeRoot(dst.Toolbar, src.Toolbar, "Toolbar")
	if dst.Menu != nil {
		m.mergeRoot(dst.Menu, src.Menu, "Menu")
	} else if src.Menu != nil && dst.Other != nil {
		m.mergeAsFolder(dst.Other, src.Menu, MenuFolderTitle, "Other")
	}
	m.mergeRoot(dst.Other, src.Other, "Other")
	if dst.Mobile != nil {
		m.mergeRoot(dst.Mobile, src.Mobile, "Mobile")
	} else if src.Mobile != nil && dst.Other != nil {
		m.mergeRoot(dst.Other, src.Mobile, "Other")
	}
	return m.res
}

type merger struct {
	seen map[string]bool
	opts Options
	res  Result
}

func (m *merger) mergeRoot(dst, src *Node, path string) {
	if dst == nil || src == nil {
		return
	}
	m.mergeChildren(dst, src, path)
}

// mergeAsFolder merges src into a sub folder of dst with the given title.
func (m *merger) mergeAsFolder(dst, src *Node, title, path string) {
	target := findFolder(dst, title)
	created := target == nil
	if created {
		target = &Node{Title: title, Folder: true, Added: m.date(src.Added)}
	}
	m.mergeChildren(target, src, path+"/"+title)
	if created && len(target.Children) > 0 {
		dst.Children = append(dst.Children, target)
		dst.Changed = true
		m.res.Folders++
	}
}

func (m *merger) mergeChildren(dst, src *Node, path string) {
	for _, c := range src.Children {
		if c.Folder {
			m.mergeAsFolder(dst, c, c.Title, path)
			continue
		}
		if m.opts.Accept != nil && !m.opts.Accept(c.URL) {
			m.res.Skipped++
			continue
		}
		key := NormalizeURL(c.URL)
		if key == "" || m.seen[key] {
			continue
		}
		m.seen[key] = true
		dst.Children = append(dst.Children, &Node{Title: c.Title, URL: c.URL, Added: m.date(c.Added)})
		dst.Changed = true
		m.res.Added = append(m.res.Added, Addition{Path: path, Title: c.Title, URL: c.URL})
	}
}

func (m *merger) date(t time.Time) time.Time {
	if t.IsZero() {
		return m.opts.Now()
	}
	return t
}

func findFolder(parent *Node, title string) *Node {
	for _, c := range parent.Children {
		if c.Folder && c.Title == title {
			return c
		}
	}
	return nil
}
