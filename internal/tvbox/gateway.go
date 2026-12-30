package tvbox

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// ClientRequest describes only the latest subscription exchange, in memory.
// Do not store client identifiers, raw URLs, upstream addresses or tokens.
type ClientRequest struct {
	At     time.Time `json:"at"`
	File   string    `json:"file"`
	Method string    `json:"method"`
	Status int       `json:"status"`
}

func (s *Service) LastRequest() *ClientRequest { return s.lastRequest.Load() }

var formats = map[string]string{
	manifestFile:    "application/json; charset=utf-8",
	"config.json":   "application/json; charset=utf-8",
	"depot.json":    "application/json; charset=utf-8",
	"live.json":     "application/json; charset=utf-8",
	"channels.json": "application/json; charset=utf-8",
	"live.m3u":      "audio/x-mpegurl; charset=utf-8",
	"jellyfin.m3u":  "audio/x-mpegurl; charset=utf-8",
	"live.txt":      "text/plain; charset=utf-8",
	"epg.xml":       "application/xml; charset=utf-8",
}

// Links includes the read-only token and must only be used by the admin API.
func (s *Service) Links() map[string]string {
	c := s.current.Load()
	out := map[string]string{}
	if c.movEnabled() {
		out[manifestFile] = c.movLink()
	}
	if c.state.Settings.Enabled && c.state.Token != "" {
		for k, b := range c.files {
			if len(b) > 0 {
				out[k] = c.state.link(k)
			}
		}
	}
	return out
}

// The two credentials have disjoint scopes, except for read-only XMLTV.
// Never pass a MOV request through the legacy file/selector resolver.
func (c *catalog) authorizedBody(r *http.Request, file string) ([]byte, int) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["token"]) != 1 {
		return nil, http.StatusUnauthorized
	}
	token := []byte(q.Get("token"))
	mov := c.movEnabled() && subtle.ConstantTimeCompare(token, []byte(c.state.MOVToken)) == 1
	if file == manifestFile || (file == "epg.xml" && mov) {
		if !mov {
			return nil, http.StatusUnauthorized
		}
		if len(q) != 1 || strings.Contains(r.URL.RawQuery, "&") {
			return nil, http.StatusBadRequest
		}
		if file == manifestFile {
			return c.manifest, http.StatusOK
		}
		if r.Method != http.MethodGet {
			return nil, http.StatusMethodNotAllowed
		}
		return c.files[file], http.StatusOK
	}
	if subtle.ConstantTimeCompare(token, []byte(c.state.Token)) != 1 {
		return nil, http.StatusUnauthorized
	}
	return c.selectFile(file, q), http.StatusOK
}

// If-None-Match uses weak comparison. A comma inside an opaque quoted tag is
// not a separator; malformed conditions must not produce a false hit.
func matchesRevision(values []string, tag string) bool {
	condition := strings.TrimSpace(strings.Join(values, ","))
	if condition == "*" {
		return true
	}
	match := false
	for condition != "" {
		s := strings.TrimPrefix(condition, "W/")
		if !strings.HasPrefix(s, `"`) {
			return false
		}
		end := strings.IndexByte(s[1:], '"')
		if end < 0 {
			return false
		}
		match = match || s[:end+2] == tag
		rest := strings.TrimSpace(s[end+2:])
		if rest == "" {
			return match
		}
		if rest[0] != ',' {
			return false
		}
		condition = strings.TrimSpace(rest[1:])
	}
	return false
}

func (c *catalog) selectFile(file string, q url.Values) []byte {
	var selector string
	for _, k := range []string{"source", "list", "site", "omit", "line"} {
		if q.Has(k) {
			if len(q[k]) != 1 || q.Get(k) == "" || selector != "" {
				return nil
			}
			selector = k
		}
	}
	id := q.Get(selector)
	switch {
	case selector == "":
		return c.files[file]
	case selector == "line":
		return c.singleLine(file, id)
	case selector == "list" && file == "live.m3u":
		return c.lists[id]
	case selector == "source" && file == "config.json":
		return c.configs[id]
	case (selector == "site" || selector == "omit") && file == "config.json":
		return c.siteConfig(id, selector == "omit")
	default:
		return nil
	}
}

// Gateway reserves just this prefix, before Jellyfin's catch-all proxy.
// Invalid paths and failed authorization must never forward subscription tokens.
func (s *Service) Gateway(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reserve non-canonical spellings as well, but never rewrite a request
		// into an authorized resource. Leave other Jellyfin paths untouched.
		if !subscriptionPath(r.URL.Path) && !subscriptionPath(path.Clean(r.URL.Path)) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodHead {
			w = headOnly{w}
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		file := strings.TrimPrefix(r.URL.Path, "/tvbox/")
		mime, ok := formats[file]
		if !ok || s == nil {
			http.NotFound(w, r)
			return
		}
		c := s.current.Load()
		if !c.state.Settings.Enabled || c.state.Token == "" || (file == manifestFile && !c.movEnabled()) {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		record := func(status int) {
			s.lastRequest.Store(&ClientRequest{At: time.Now().UTC(), File: file, Method: r.Method, Status: status})
		}
		body, status := c.authorizedBody(r, file)
		if status != http.StatusOK {
			if status == http.StatusMethodNotAllowed {
				w.Header().Set("Allow", "GET")
			}
			record(status)
			message := http.StatusText(status)
			if status == http.StatusUnauthorized {
				message = "invalid subscription token"
			}
			http.Error(w, message, status)
			return
		}
		if len(body) == 0 {
			record(http.StatusNotFound)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		if file == manifestFile {
			tag := strconv.Quote(c.overview.MOV.Revision)
			w.Header().Set("Cache-Control", "private, no-cache")
			w.Header().Set("ETag", "W/"+tag)
			if matchesRevision(r.Header.Values("If-None-Match"), tag) {
				record(http.StatusNotModified)
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		record(http.StatusOK)
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	})
}

func subscriptionPath(p string) bool {
	const prefix = "/tvbox"
	return len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix) &&
		(len(p) == len(prefix) || p[len(prefix)] == '/')
}

// Suppress error bodies too, including when Gateway is embedded in another handler.
type headOnly struct{ http.ResponseWriter }

func (headOnly) Write(p []byte) (int, error) { return len(p), nil }
