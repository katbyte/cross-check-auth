package gate

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// The headers a proxy says the viewer's request in. Traefik and Caddy send the first of each pair themselves; nginx sends whatever its
// configuration sets, and the second is the name most write there.
var (
	methodHeaders  = []string{"X-Forwarded-Method", "X-Original-Method"}
	addressHeaders = []string{"X-Forwarded-Uri", "X-Original-Uri", "X-Original-Url"}
)

const forwardedFor = "X-Forwarded-For"

// original is the viewer's request, read out of the proxy's question about it. The proxy's own request to the gate says nothing of it: its path
// is the gate's and its method always GET. So when the proxy names no method or no address, that part is left empty, which matches no listed path,
// and said reports false.
func original(r *http.Request) (req *plugins.Request, said bool) {
	req = &plugins.Request{Method: first(r.Header, methodHeaders), Header: r.Header}

	address := first(r.Header, addressHeaders)
	if address != "" && !strings.HasPrefix(address, "/") {
		// a whole url: only what follows the host is wanted
		if u, err := url.Parse(address); err == nil && u.Host != "" {
			address = u.RequestURI()
		}
	}

	req.Path, req.Query, _ = strings.Cut(address, "?")

	return req, req.Method != "" && address != ""
}

// first is the first of the named headers that is set.
func first(h http.Header, names []string) string {
	for _, name := range names {
		if value := h.Get(name); value != "" {
			return value
		}
	}

	return ""
}

// caller is the address the viewer's request came from: the last address in X-Forwarded-For that is not one of the trusted proxies, since each
// proxy adds the address it heard from to the end and anything before that is the sender's own word. With none to go by it is whoever asked the
// gate.
func caller(r *http.Request, trusted []netip.Prefix) string {
	var chain []string
	for _, line := range r.Header.Values(forwardedFor) {
		for entry := range strings.SplitSeq(line, ",") {
			chain = append(chain, strings.TrimSpace(entry))
		}
	}

	for _, entry := range slices.Backward(chain) {
		address, err := netip.ParseAddr(entry)
		if err != nil {
			break
		}

		address = address.Unmap()
		if !within(address, trusted) {
			return address.String()
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

// within reports whether an address is in one of the ranges.
func within(address netip.Addr, ranges []netip.Prefix) bool {
	for _, r := range ranges {
		if r.Contains(address) {
			return true
		}
	}

	return false
}
