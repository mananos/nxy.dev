package pi

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// What a tool of the web does, as the extension tells it: a tool may have another
// name.
const (
	webFetch  = "fetch"
	webStored = "stored" // reads what a search or a page already brought
	webEnable = "enable" // turns the tools on
)

// fetches reports whether the call reads pages.
func fetches(p permissionRequest) bool {
	return p.Web == webFetch || p.Web == "" && p.Tool == "fetch_content"
}

// ofTheWeb reports whether the call is of a tool of the web.
func ofTheWeb(p permissionRequest) bool { return p.Web != "" || slices.Contains(webTools, p.Tool) }

// lookupHost tells the addresses of a name; a test answers it by itself.
var lookupHost = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// lookupWait is how long a name is looked up. One that takes longer is left to
// the extension, which looks it up again before connecting.
const lookupWait = 2 * time.Second

// webBlocked says why a tool of the web cannot run, or "" if it can: it only
// reads public http and https addresses, and takes no proxy of the model. Of one
// of this PC or of the local network it also gives what the step tells. Only what
// is written is looked at: namedLocal looks up the names.
func webBlocked(w *words.Words, p permissionRequest) (string, *chat.Web) {
	var in map[string]any
	if json.Unmarshal(p.Input, &in) != nil {
		return w.Say("pi.web.blocked.unknown"), nil
	}
	// false and "" ask for none
	if proxy := in["proxy"]; proxy != nil && proxy != false && proxy != "" {
		return w.Say("pi.web.blocked.proxy"), nil
	}
	if !fetches(p) {
		return "", nil
	}
	for _, raw := range fetched(in) {
		switch why, _ := unreachable(raw); why {
		case notWeb:
			return w.Say("pi.web.blocked.address", "url", strconv.Quote(raw)), nil
		case notPublic:
			return localAddress(w, raw)
		case notNamed:
			return w.Say("pi.web.blocked.name", "url", strconv.Quote(raw)), nil
		}
	}
	return "", nil
}

// localAddress is what is said and told of an address that leads here.
func localAddress(w *words.Words, raw string) (string, *chat.Web) {
	return w.Say("pi.web.blocked.local", "url", strconv.Quote(raw)),
		&chat.Web{Pages: []chat.Page{{URL: raw}}, Reason: chat.WebLocal}
}

// namedLocal says why a call to read pages cannot run by where its names lead,
// or "" if it can. It is only asked of one that is going to run: looking a name
// up already tells it to whoever answers for it.
func namedLocal(w *words.Words, p permissionRequest) (string, *chat.Web) {
	var in map[string]any
	if !fetches(p) || json.Unmarshal(p.Input, &in) != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupWait)
	defer cancel()
	for _, raw := range fetched(in) {
		_, name := unreachable(raw)
		if name == "" {
			continue
		}
		addresses, err := lookupHost(ctx, name)
		if err == nil && slices.ContainsFunc(addresses, func(a netip.Addr) bool { return !public(a) }) {
			return localAddress(w, raw)
		}
	}
	return "", nil
}

// fetched are the addresses a call to read pages names.
func fetched(in map[string]any) []string {
	var out []string
	add := func(v any) {
		if text, ok := v.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	for _, key := range []string{"url", "urls"} {
		if list, ok := in[key].([]any); ok {
			for _, v := range list {
				add(v)
			}
			continue
		}
		add(in[key])
	}
	return out
}

// reason is why an address is not read.
type reason int

const (
	reachable reason = iota
	notWeb           // not http or https
	notPublic        // of this PC, of the local network or reserved
	notNamed         // a name that may be taken for another
)

// unreachable says why that address is not read, by how it is written. Of one
// that may be read it gives the name that is still to be looked up, if it has one.
func unreachable(raw string) (reason, string) {
	// what a browser drops or takes as another thing changes where it goes
	head, _, _ := strings.Cut(raw, "?")
	head, _, _ = strings.Cut(head, "#")
	if strings.ContainsFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f }) || strings.Contains(head, `\`) {
		return notWeb, ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return notWeb, ""
	}
	host := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		address, err := netip.ParseAddr(host)
		if err != nil || !public(address) {
			return notPublic, ""
		}
		return reachable, ""
	}
	host, ok := plainName(host)
	if !ok {
		return notNamed, ""
	}
	host = strings.TrimSuffix(host, ".")
	labels := strings.Split(host, ".")
	if slices.Contains(labels, "") {
		return notWeb, ""
	}
	if _, number := ipNumber(labels[len(labels)-1]); number {
		if address, ok := ipv4(labels); !ok || !public(address) {
			return notPublic, ""
		}
		return reachable, ""
	}
	// one without a dot is of the local network, as are these
	if len(labels) == 1 || slices.Contains(localEndings, labels[len(labels)-1]) || strings.HasSuffix(host, ".home.arpa") {
		return notPublic, ""
	}
	return reachable, host
}

var localEndings = []string{"localhost", "local", "localdomain", "internal", "intranet", "lan", "home", "corp"}

// plainName is the host in lower case, if a browser takes it as it is written.
// Out of ASCII only the accented letters of Latin-1 are: others may stand for
// ASCII ones, and then it is another host.
func plainName(host string) (string, bool) {
	ok := !strings.ContainsFunc(host, func(r rune) bool {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return false
		case r >= 0xC0 && r <= 0xFF && r != 0xD7 && r != 0xF7:
			return false
		}
		return true
	})
	return strings.ToLower(host), ok
}

// ipNumber reads a part of an IPv4 address as a browser does: decimal, octal
// after a 0 or hexadecimal after a 0x. number says it is written as one, even if
// it is too big.
func ipNumber(s string) (n uint64, number bool) {
	digits, base := s, 10
	switch {
	case strings.HasPrefix(s, "0x"):
		digits, base = s[2:], 16
		if digits == "" {
			return 0, true
		}
	case len(s) > 1 && s[0] == '0':
		digits, base = s[1:], 8
	}
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(digits, base, 64)
	if err == nil {
		return n, true
	}
	// 09 and 99999999999999999999 are still numbers, which give no address
	all := !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	return 1 << 63, all
}

// ipv4 is the address of up to four parts, the last one covering the rest.
func ipv4(labels []string) (netip.Addr, bool) {
	if len(labels) > 4 {
		return netip.Addr{}, false
	}
	var all uint64
	for i, label := range labels {
		n, ok := ipNumber(label)
		limit := uint64(1) << 8
		if i == len(labels)-1 {
			limit = 1 << (8 * (5 - len(labels)))
		}
		if !ok || n >= limit {
			return netip.Addr{}, false
		}
		if i == len(labels)-1 {
			all += n
		} else {
			all += n << (8 * (3 - i))
		}
	}
	return netip.AddrFrom4([4]byte{byte(all >> 24), byte(all >> 16), byte(all >> 8), byte(all)}), true
}

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, p := range list {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

var (
	// reserved are the IPv4 that are not of the internet
	reserved = prefixes("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4")
	// of IPv6 only the global unicast is public, without the ones that are
	// reserved or carry an IPv4 inside
	global  = netip.MustParsePrefix("2000::/3")
	special = prefixes("2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20")
)

// public reports whether the address is of the internet.
func public(a netip.Addr) bool {
	if a.Zone() != "" {
		return false
	}
	a = a.Unmap()
	in := func(p netip.Prefix) bool { return p.Contains(a) }
	if a.Is4() {
		return !slices.ContainsFunc(reserved, in)
	}
	return global.Contains(a) && !slices.ContainsFunc(special, in)
}
