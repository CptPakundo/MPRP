package core

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ---- streams: a name from a web address, without its key or sign-in -----------------------------------------
//
// A web address often carries a secret: a signed query ("?token=..."), or "user:password@" before the server. Players
// build names from addresses in different ways (whole or the last part, decoded or not), so every reader passes the
// name and the address through here before the name reaches the status, a catalog or the log.

var (
	reWebAddr = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	// reNameKey is a name with a query or fragment behind it, for when the address is not known ("Sample.mkv?token=x").
	// It needs an ending or a name without spaces before it, and a name=value pair right after the "?": a question mark
	// or "#" in a title stays.
	reNameKey = regexp.MustCompile(`(?s)^([^?#]*\.[A-Za-z0-9]{2,5}|[^\s?#]*)[?#][A-Za-z0-9_.~%-]+=.*$`)
	// rePathSignIn is the path of an IPTV server's stream, which holds the user's name and password as folders:
	// /movie/<user>/<password>/<number>.mkv, or a channel's without the first part, <number> or <number>.ts. A home
	// server's /series/Sample Show/Season 1/02.mkv looks alike: there the last folder is a season (reSeasonDir).
	rePathSignIn = regexp.MustCompile(`^/(?:(?:live|movie|series|timeshift)/[^/]+/([^/]+)/\d+(?:\.\w+)?|[^/]+/([^/]+)/\d+(?:\.(?:ts|m3u8))?)$`)
	reSeasonDir  = regexp.MustCompile(`(?i)^(?:(?:season|series|staffel|saison|temporada)[ ._-]*[0-9]{1,2}(?:[^0-9].*)?|s?[ ._-]*[0-9]{1,2}|specials?|extras?)$`)
	// reNetName is a name that is a network address itself, not a title with "://" in it.
	reNetName = regexp.MustCompile(`(?i)^(?:https?|rtsps?|rtmps?|mms|ftps?|davs?|srt|udp|rtp)://`)
	// reVideoName is a plain video file name, which is worth showing even at the end of a query.
	reVideoName = regexp.MustCompile(`(?i)^[^?#&=]+\.(?:mkv|mp4|m4v|avi|ts|m2ts|webm|mov|wmv|mpe?g)$`)
)

// minBareKey is the length from which a query without a "=" counts as a key: "#1" in an address and in a title is none.
const minBareKey = 8

// isWebAddress reports whether s is an address with a scheme ("https://..."), other than a local file's.
func isWebAddress(s string) bool {
	return reWebAddr.MatchString(s) && !strings.HasPrefix(strings.ToLower(s), "file://")
}

// cutAddress takes a web address apart: the part up to the server ("https://"), the sign-in before the server
// ("user:password@", or ""), the server with its path, and the query or fragment with its "?" or "#" (or "").
func cutAddress(addr string) (scheme, signIn, rest, query string) {
	rest = addr
	for isWebAddress(rest) { // a player's own prefix may stand before the address: "lavf://https://..."
		i := strings.Index(rest, "://") + len("://")
		scheme, rest = scheme+rest[:i], rest[i:]
	}
	if q := strings.IndexAny(rest, "?#"); q >= 0 {
		rest, query = rest[:q], rest[q:]
	}
	server, _, _ := strings.Cut(rest, "/")
	if at := strings.LastIndexByte(server, '@'); at >= 0 {
		signIn, rest = rest[:at+1], rest[at+1:]
	}
	return scheme, signIn, rest, query
}

// StreamAddress is a web address without its query, its fragment and a sign-in before the server. A local path or file
// name stays as it is: "#" and "?" are legal in file names.
func StreamAddress(addr string) string {
	if !isWebAddress(addr) {
		return addr
	}
	scheme, _, rest, _ := cutAddress(addr)
	return scheme + rest
}

// StreamTail names a stream by its address: the last part of its path, decoded, or the server when there is no path.
func StreamTail(addr string) string {
	if !isWebAddress(addr) {
		return cutNameKey(addr)
	}
	_, _, rest, _ := cutAddress(addr)
	server, path, _ := strings.Cut(rest, "/")
	path = strings.TrimRight(unescapePercent(path), "/")
	if name := cutNameKey(path[strings.LastIndexByte(path, '/')+1:]); name != "" {
		return name
	}
	return server
}

// StreamTitle is the name a player reports for the stream at addr (which may be unknown, ""). A name that the player
// took from the address together with its query or sign-in is replaced by StreamTail, and so is a name that is an
// address itself; a real title stays.
func StreamTitle(name, addr string) string {
	switch {
	case name == "":
		return ""
	case isWebAddress(addr) && fromSecret(name, addr):
		if tail := StreamTail(addr); tail != "" {
			return tail
		}
		return StreamAddress(addr) // "dvd://": better than no name, which hides the status
	case reNetName.MatchString(name):
		return StreamTail(name)
	}
	if name = cutNameKey(name); name == "" && isWebAddress(addr) {
		return StreamTail(addr)
	}
	return name
}

// fromSecret reports whether a name is the address itself or an end of it, which takes in the query, or holds its
// sign-in or query. Players decode an address before or after they cut the name off it, so the name is compared with
// both forms. A text that only equals a value in the query ("?title=Sample Show") is a title.
func fromSecret(name, addr string) bool {
	scheme, signIn, rest, query := cutAddress(addr)
	name = spaced(name)
	key := query
	if !strings.Contains(key, "=") && len(key) < minBareKey {
		key = ""
	}
	holds := func(secret string) bool { return secret != "" && strings.Contains(name, spaced(secret)) }
	for _, form := range []func(string) string{func(s string) string { return s }, unescapePercent} {
		path, q := form(scheme+rest), form(query)
		if name == spaced(path) || holds(form(key)) || holds(form(signIn)) {
			return true
		}
		if len(name) < len(q) && reVideoName.MatchString(name) {
			continue // "?path=/tv/Sample.mkv"
		}
		if before, ok := strings.CutSuffix(spaced(form(addr)), name); ok && (strings.HasSuffix(before, "/") || strings.HasSuffix(before, "\\")) {
			return true
		}
	}
	return false
}

// spaced writes the "+" of a query as the space it stands for.
func spaced(s string) string { return strings.ReplaceAll(s, "+", " ") }

// cutNameKey cuts a query or fragment off a file name; see reNameKey.
func cutNameKey(name string) string { return reNameKey.ReplaceAllString(name, "$1") }

// unescapePercent decodes the %xx escapes of an address; what is not an escape stays, and so does the whole text when
// the result is not readable text.
func unescapePercent(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	if !utf8.ValidString(b.String()) {
		return s
	}
	return b.String()
}

// pathSignIn reports whether the folders of a web address without its query are an IPTV sign-in (rePathSignIn).
func pathSignIn(addr string) bool {
	_, _, rest, _ := cutAddress(addr)
	_, path, _ := strings.Cut(rest, "/")
	m := rePathSignIn.FindStringSubmatch("/" + unescapePercent(path))
	return m != nil && !reSeasonDir.MatchString(m[1]+m[2])
}

// streamVars takes the secrets out of the variables MPC reports for a stream: the name, the address and the folder. An
// address whose folders are a sign-in gives no folders at all. A local path is not touched.
func streamVars(file, path, dir string) (string, string, string) {
	switch {
	case isWebAddress(path):
		name, addr := StreamTitle(file, path), StreamAddress(path)
		if pathSignIn(addr) {
			return name, "", ""
		}
		return name, addr, StreamAddress(dir)
	case isWebAddress(file):
		return StreamTail(file), path, StreamAddress(dir)
	}
	return file, path, StreamAddress(dir)
}
