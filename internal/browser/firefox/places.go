package firefox

import (
	"net/url"
	"strings"
)

// urlHash computes the value Firefox stores in moz_places.url_hash. It is the
// equivalent of Firefox's hash() SQL function (HashURL in
// toolkit/components/places/Helpers.cpp): the upper 16 of 48 bits hold the
// hash of the scheme, the lower 32 bits the hash of the URL.
func urlHash(u string) int64 {
	const maxCharsToHash = 1500
	strHash := hashString(u[:min(len(u), maxCharsToHash)])
	head := u[:min(len(u), 50)]
	i := strings.IndexByte(head, ':')
	if i < 0 {
		return int64(strHash)
	}
	prefixHash := uint64(hashString(head[:i]) & 0xFFFF)
	return int64(prefixHash<<32 + uint64(strHash)) //nolint:gosec // at most 48 bits
}

// hashString is PlacesHashString from toolkit/components/places/Helpers.cpp:
// mozilla::AddToHash applied to every byte of s.
func hashString(s string) uint32 {
	const goldenRatio = 0x9E3779B9
	var h uint32
	for i := 0; i < len(s); i++ {
		h = goldenRatio * ((h<<5 | h>>27) ^ uint32(s[i]))
	}
	return h
}

// revHost returns the reversed host name followed by a dot, as stored in
// moz_places.rev_host ("www.example.com" -> "moc.elpmaxe.www.").
func revHost(u string) string {
	host := ""
	if parsed, err := url.Parse(u); err == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	r := []rune(host)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r) + "."
}

// origin returns prefix and host of a URL as stored in moz_origins, e.g.
// ("https://", "www.example.com:8080").
func origin(u string) (prefix, host string) {
	i := strings.IndexByte(u, ':')
	if i < 0 {
		return "", ""
	}
	prefix = u[:i+1]
	if strings.HasPrefix(u[i+1:], "//") {
		prefix = u[:i+3]
		if strings.HasPrefix(u[i+3:], "/") && strings.EqualFold(u[:i], "file") {
			prefix = u[:i+4]
		}
	}
	if parsed, err := url.Parse(u); err == nil {
		host = strings.ToLower(parsed.Host)
	}
	return prefix, host
}
