package chromium

import (
	"crypto/md5" //nolint:gosec // Chromium uses MD5 for the bookmarks checksum
	"encoding/binary"
	"encoding/hex"
	"hash"
	"unicode/utf16"
)

// checksum computes the checksum Chromium stores in the Bookmarks file. It is
// an MD5 over the ID, the UTF-16 title and the type (and URL) of every node in
// depth-first order, starting with the bookmarks bar, then the other and the
// mobile bookmarks.
type checksum struct {
	h hash.Hash
}

func newChecksum() *checksum {
	return &checksum{h: md5.New()} //nolint:gosec // see import
}

func (c *checksum) urlNode(id, title, url string) {
	c.str(id)
	c.title(title)
	c.str("url")
	c.str(url)
}

func (c *checksum) folderNode(id, title string) {
	c.str(id)
	c.title(title)
	c.str("folder")
}

func (c *checksum) str(s string) {
	_, _ = c.h.Write([]byte(s))
}

func (c *checksum) title(s string) {
	units := utf16.Encode([]rune(s))
	buf := make([]byte, 2*len(units))
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2*i:], u)
	}
	_, _ = c.h.Write(buf)
}

func (c *checksum) String() string {
	return hex.EncodeToString(c.h.Sum(nil))
}
