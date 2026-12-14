package api

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// validateRequestPath refuses a request path that could reach another endpoint than the one the
// caller meant: a path that does not start with "/", a "." or ".." segment (also percent-encoded),
// or a fragment, backslash or control character (also percent-encoded), or literal whitespace
// (an escaped space, %20, is a legitimate value). A query string is split off at the first "?"
// and not checked.
func validateRequestPath(path string) error {
	p := path
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("invalid request path %q: must start with /", path)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || r == '#' || r == '\\' || unicode.IsSpace(r) {
			return fmt.Errorf("invalid request path %q: forbidden character %q", path, r)
		}
	}
	for _, seg := range strings.Split(p, "/") {
		dec, err := url.PathUnescape(seg)
		if err != nil {
			return fmt.Errorf("invalid request path %q: segment %q is not valid percent-encoding", path, seg)
		}
		if dec == "." || dec == ".." {
			return fmt.Errorf("invalid request path %q: dot segment", path)
		}
		for _, r := range dec {
			if r < 0x20 || r == 0x7f || r == '#' || r == '\\' {
				return fmt.Errorf("invalid request path %q: forbidden character %q", path, r)
			}
		}
	}
	return nil
}
