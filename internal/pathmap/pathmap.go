package pathmap

import (
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const portablePrefix = "agysync://root/"

var winDriveRe = regexp.MustCompile(`^[A-Za-z]:(?:/|$)`)
var winDriveSlashRe = regexp.MustCompile(`^/[A-Za-z]:(?:/|$)`)

type rootEntry struct {
	name            string
	normPath        string
	caseInsensitive bool
}

// Mapper translates between local OS file:// URIs and portable agysync://root/ URIs.
type Mapper struct {
	targetOS string
	roots    []rootEntry
	byName   map[string]rootEntry

	mu       sync.Mutex
	unmapped map[string]struct{}
}

// New creates a Mapper for the given roots map. If targetOS is empty, runtime.GOOS is used.
func New(roots map[string]string, targetOS string) *Mapper {
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	m := &Mapper{
		targetOS: targetOS,
		byName:   make(map[string]rootEntry, len(roots)),
		unmapped: make(map[string]struct{}),
	}
	for name, rawPath := range roots {
		name = strings.TrimSpace(name)
		rawPath = strings.TrimSpace(rawPath)
		if name == "" || rawPath == "" {
			continue
		}
		norm, _, ok := normalizeRootPath(rawPath)
		if !ok {
			continue
		}
		ci := targetOS == "windows" || isWindowsDrivePath(norm)
		entry := rootEntry{
			name:            name,
			normPath:        norm,
			caseInsensitive: ci,
		}
		m.roots = append(m.roots, entry)
		m.byName[name] = entry
	}
	// Longest-prefix first, tie-break deterministically by name.
	sort.Slice(m.roots, func(i, j int) bool {
		if len(m.roots[i].normPath) != len(m.roots[j].normPath) {
			return len(m.roots[i].normPath) > len(m.roots[j].normPath)
		}
		return m.roots[i].name < m.roots[j].name
	})
	return m
}

// TargetOS returns the OS target used for path formatting and case sensitivity.
func (m *Mapper) TargetOS() string {
	return m.targetOS
}

// Unmapped returns a sorted slice of URIs that could not be translated.
func (m *Mapper) Unmapped() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.unmapped))
	for k := range m.unmapped {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *Mapper) recordUnmapped(uri string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unmapped[uri] = struct{}{}
}

// ToPortable converts a local file:// URI to agysync://root/<name>/... using longest-prefix matching.
func (m *Mapper) ToPortable(uri string) (string, bool) {
	if strings.HasPrefix(uri, portablePrefix) {
		return uri, false
	}
	norm, trailingSlash, ok := ParseFileURI(uri)
	if !ok {
		return uri, false
	}
	for _, r := range m.roots {
		ci := r.caseInsensitive || isWindowsDrivePath(norm)
		if rel, matched := hasPathPrefix(norm, r.normPath, ci); matched {
			return formatPortableURI(r.name, rel, trailingSlash), true
		}
	}
	m.recordUnmapped(uri)
	return uri, false
}

// ToLocal expands a portable agysync://root/<name>/... URI into a local file:// URI.
func (m *Mapper) ToLocal(uri string) (string, bool) {
	if !strings.HasPrefix(uri, portablePrefix) {
		return uri, false
	}
	trailingSlash := strings.HasSuffix(uri, "/")
	u, err := url.Parse(uri)
	if err != nil {
		m.recordUnmapped(uri)
		return uri, false
	}
	trimmed := strings.TrimPrefix(u.Path, "/")
	if trimmed == "" {
		m.recordUnmapped(uri)
		return uri, false
	}
	var rootName, rel string
	if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
		rootName = trimmed[:idx]
		rel = strings.TrimSuffix(trimmed[idx+1:], "/")
	} else {
		rootName = trimmed
		trailingSlash = false
	}
	root, ok := m.byName[rootName]
	if !ok {
		m.recordUnmapped(uri)
		return uri, false
	}
	full := root.normPath
	if rel != "" {
		full = strings.TrimRight(root.normPath, "/") + "/" + rel
	}
	return FormatFileURI(full, trailingSlash), true
}

// CanonicalFolderKey normalizes a local file:// URI or filesystem path for deduplication.
func (m *Mapper) CanonicalFolderKey(uriOrPath string) string {
	var norm string
	if strings.HasPrefix(strings.ToLower(uriOrPath), "file://") {
		p, _, ok := ParseFileURI(uriOrPath)
		if !ok {
			return uriOrPath
		}
		norm = p
	} else {
		p, _, ok := normalizeRootPath(uriOrPath)
		if !ok {
			return uriOrPath
		}
		norm = p
	}
	if m.targetOS == "windows" || isWindowsDrivePath(norm) {
		return strings.ToLower(norm)
	}
	return norm
}

// ParseFileURI extracts a normalized POSIX-style path (with forward slashes and uppercased Windows drive letter)
// from a file:// URI.
func ParseFileURI(uri string) (normPath string, trailingSlash bool, ok bool) {
	if !strings.HasPrefix(strings.ToLower(uri), "file://") {
		return "", false, false
	}
	u, err := url.Parse(uri)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false, false
	}
	p := u.Path
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		if len(u.Host) == 2 && isASCIIAlpha(u.Host[0]) && u.Host[1] == ':' {
			p = "/" + u.Host + p
		} else {
			p = "//" + u.Host + p
		}
	}
	p = strings.ReplaceAll(p, `\`, "/")
	if winDriveSlashRe.MatchString(p) {
		p = p[1:]
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		p = strings.ToUpper(p[:1]) + p[1:]
		if len(p) == 2 {
			p += "/"
		}
	}
	if p == "" {
		return "", false, false
	}
	if p != "/" && !isWindowsDriveRoot(p) && strings.HasSuffix(p, "/") {
		trailingSlash = true
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	return p, trailingSlash, true
}

// FormatFileURI turns a normalized POSIX-style path (Unix /... or Windows C:/...) into a valid file:// URI.
func FormatFileURI(normPath string, trailingSlash bool) string {
	p := strings.ReplaceAll(normPath, `\`, "/")
	var b strings.Builder
	b.WriteString("file:///")

	if isWindowsDrivePath(p) {
		p = strings.ToUpper(p[:1]) + p[1:]
		if len(p) == 2 {
			p += "/"
		}
		parts := strings.Split(p, "/")
		b.WriteString(parts[0]) // e.g. "C:" - never percent-encode ":"
		for _, seg := range parts[1:] {
			if seg == "" {
				continue
			}
			b.WriteByte('/')
			b.WriteString(escapeSegment(seg))
		}
		if len(parts) == 2 && parts[1] == "" {
			b.WriteByte('/')
		} else if trailingSlash && !strings.HasSuffix(b.String(), "/") {
			b.WriteByte('/')
		}
		return b.String()
	}

	// Unix or UNC path.
	trimmed := strings.TrimLeft(p, "/")
	if trimmed != "" {
		parts := strings.Split(trimmed, "/")
		for i, seg := range parts {
			if seg == "" {
				continue
			}
			if i > 0 {
				b.WriteByte('/')
			}
			b.WriteString(escapeSegment(seg))
		}
	}
	if trailingSlash && !strings.HasSuffix(b.String(), "/") {
		b.WriteByte('/')
	}
	return b.String()
}

func formatPortableURI(rootName, rel string, trailingSlash bool) string {
	var b strings.Builder
	b.WriteString(portablePrefix)
	b.WriteString(escapeSegment(rootName))
	if rel != "" {
		for _, seg := range strings.Split(rel, "/") {
			if seg == "" {
				continue
			}
			b.WriteByte('/')
			b.WriteString(escapeSegment(seg))
		}
		if trailingSlash {
			b.WriteByte('/')
		}
	} else if trailingSlash {
		b.WriteByte('/')
	}
	return b.String()
}

func normalizeRootPath(raw string) (norm string, trailingSlash bool, ok bool) {
	if strings.HasPrefix(strings.ToLower(raw), "file://") {
		return ParseFileURI(raw)
	}
	p := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if p == "" {
		return "", false, false
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		p = strings.ToUpper(p[:1]) + p[1:]
		if len(p) == 2 {
			p += "/"
		}
	}
	if p != "/" && !isWindowsDriveRoot(p) && strings.HasSuffix(p, "/") {
		trailingSlash = true
		p = strings.TrimRight(p, "/")
	}
	return p, trailingSlash, true
}

func hasPathPrefix(path, root string, caseInsensitive bool) (string, bool) {
	pCmp := path
	rCmp := root
	if caseInsensitive {
		pCmp = strings.ToLower(pCmp)
		rCmp = strings.ToLower(rCmp)
	}
	if pCmp == rCmp {
		return "", true
	}
	if strings.HasSuffix(rCmp, "/") {
		if strings.HasPrefix(pCmp, rCmp) {
			return path[len(root):], true
		}
		return "", false
	}
	pref := rCmp + "/"
	if strings.HasPrefix(pCmp, pref) {
		return path[len(root)+1:], true
	}
	return "", false
}

func escapeSegment(seg string) string {
	return url.PathEscape(seg)
}

func isWindowsDrivePath(p string) bool {
	return winDriveRe.MatchString(p)
}

func isWindowsDriveRoot(p string) bool {
	return len(p) == 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '/'
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
