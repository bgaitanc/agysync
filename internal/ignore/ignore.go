package ignore

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

// FileName is the shared or local ignore rules file name.
const FileName = ".agysyncignore"

// SectionKind classifies the rule header scope.
type SectionKind string

const (
	SectionIgnore  SectionKind = "ignore"
	SectionOnly    SectionKind = "only"
	SectionExclude SectionKind = "exclude"
)

// EntityKind identifies what kind of item a rule matches.
type EntityKind string

const (
	KindProject EntityKind = "project"
	KindConv    EntityKind = "conv"
	KindTitle   EntityKind = "title"
	KindPath    EntityKind = "path"
	KindSkill   EntityKind = "skill"
	KindFile    EntityKind = "file"
)

// Action represents the resolved sync decision for an item in the current environment.
type Action string

const (
	ActionInclude    Action = "include"
	ActionOutOfScope Action = "out_of_scope"
	ActionIgnore     Action = "ignore"
)

// Env describes the machine environment against which rules are evaluated.
type Env struct {
	OS      string   `json:"os"`
	Machine string   `json:"machine"`
	Tags    []string `json:"tags,omitempty"`
}

var (
	validTagRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	knownOSMap   = map[string]string{
		"linux":     "linux",
		"darwin":    "darwin",
		"macos":     "darwin",
		"osx":       "darwin",
		"windows":   "windows",
		"win":       "windows",
		"win32":     "windows",
		"win64":     "windows",
		"freebsd":   "freebsd",
		"openbsd":   "openbsd",
		"netbsd":    "netbsd",
		"dragonfly": "dragonfly",
		"solaris":   "solaris",
		"illumos":   "illumos",
		"aix":       "aix",
		"plan9":     "plan9",
		"android":   "android",
	}
	bsdOS = map[string]bool{
		"freebsd":   true,
		"openbsd":   true,
		"netbsd":    true,
		"dragonfly": true,
	}
	unixOS = map[string]bool{
		"linux":     true,
		"darwin":    true,
		"freebsd":   true,
		"openbsd":   true,
		"netbsd":    true,
		"dragonfly": true,
		"solaris":   true,
		"illumos":   true,
		"aix":       true,
	}
	knownFamilies = map[string]bool{
		"bsd":  true,
		"unix": true,
	}
	winDriveLeadingSlashRe = regexp.MustCompile(`^/[A-Za-z]:(?:/|$)`)
)

// NormalizeOS normalizes an OS name or friendly alias (e.g. macos -> darwin, win -> windows).
func NormalizeOS(raw string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	norm, ok := knownOSMap[key]
	return norm, ok
}

// NewEnv constructs a normalized Env.
func NewEnv(goos, machine string, tags []string) Env {
	normOS := strings.ToLower(strings.TrimSpace(goos))
	if mapped, ok := knownOSMap[normOS]; ok {
		normOS = mapped
	}
	seen := map[string]bool{}
	var normTags []string
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		normTags = append(normTags, t)
	}
	return Env{
		OS:      normOS,
		Machine: strings.TrimSpace(machine),
		Tags:    normTags,
	}
}

// Families returns the OS family selectors satisfied by e.OS (e.g. ["bsd", "unix"]).
func (e Env) Families() []string {
	var out []string
	if bsdOS[e.OS] {
		out = append(out, "bsd")
	}
	if unixOS[e.OS] {
		out = append(out, "unix")
	}
	return out
}

// HasTag reports whether tag is present in e.Tags (case-insensitive).
func (e Env) HasTag(tag string) bool {
	want := strings.ToLower(strings.TrimSpace(tag))
	if want == "" {
		return false
	}
	for _, t := range e.Tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

// Expr represents a parsed boolean environment selector expression:
// comma-separated OR branches of plus-separated AND atoms, each optionally negated with '!'.
type Expr struct {
	Raw      string
	Branches [][]exprAtom
}

type exprAtomKind int

const (
	atomOS exprAtomKind = iota
	atomFamily
	atomMachine
	atomTag
)

type exprAtom struct {
	negated bool
	kind    exprAtomKind
	value   string
}

// Matches reports whether env satisfies the expression.
func (ex *Expr) Matches(env Env) bool {
	if ex == nil || len(ex.Branches) == 0 {
		return false
	}
	for _, branch := range ex.Branches {
		allMatch := true
		for _, atom := range branch {
			m := atom.matches(env)
			if atom.negated {
				m = !m
			}
			if !m {
				allMatch = false
				break
			}
		}
		if allMatch {
			return true
		}
	}
	return false
}

func (a exprAtom) matches(env Env) bool {
	switch a.kind {
	case atomOS:
		return env.OS == a.value
	case atomFamily:
		switch a.value {
		case "bsd":
			return bsdOS[env.OS]
		case "unix":
			return unixOS[env.OS]
		default:
			return false
		}
	case atomMachine:
		return matchGlob(strings.ToLower(a.value), strings.ToLower(env.Machine), false)
	case atomTag:
		return env.HasTag(a.value)
	default:
		return false
	}
}

// ParseError describes a syntax or validation error at a specific source file and line.
type ParseError struct {
	Source  string
	Line    int
	Message string
}

func (e *ParseError) Error() string {
	if e.Source == "" {
		return fmt.Sprintf("line %d: %s", e.Line, e.Message)
	}
	return fmt.Sprintf("%s:%d: %s", e.Source, e.Line, e.Message)
}

// Rule is a single parsed pattern rule from a .agysyncignore file.
type Rule struct {
	Source  string      `json:"source"`
	IsLocal bool        `json:"is_local"`
	Line    int         `json:"line"`
	Section SectionKind `json:"section"`
	ExprRaw string      `json:"expr_raw,omitempty"`
	Expr    *Expr       `json:"-"`
	Negated bool        `json:"negated,omitempty"`
	Kind    EntityKind  `json:"kind"`
	Pattern string      `json:"pattern"`
	Raw     string      `json:"raw"`
}

// Decision holds the resolved action and explanatory metadata for an item.
type Decision struct {
	Action        Action `json:"action"`
	MatchedRule   *Rule  `json:"matched_rule,omitempty"`
	InheritedFrom string `json:"inherited_from,omitempty"`
}

// ProjectTarget provides project identity and URIs for matching.
type ProjectTarget struct {
	ID           string
	Name         string
	URIs         []string
	CanonicalKey string
}

// ConvTarget provides conversation identity and metadata for matching.
type ConvTarget struct {
	ID        string
	Title     string
	ProjectID string
	URIs      []string
}

// ProjectLookup resolves a conversation's parent project by ID or workspace URI.
type ProjectLookup interface {
	ByID(id string) (ProjectTarget, bool)
	ByURI(uri string) (ProjectTarget, bool)
}

// ProjectIndex implements ProjectLookup over a set of ProjectTarget entries.
type ProjectIndex struct {
	byID  map[string]ProjectTarget
	byURI map[string]ProjectTarget
	list  []ProjectTarget
}

// NewProjectIndex builds a ProjectIndex from projects, merging URIs when IDs repeat.
func NewProjectIndex(projects []ProjectTarget) *ProjectIndex {
	idx := &ProjectIndex{
		byID:  map[string]ProjectTarget{},
		byURI: map[string]ProjectTarget{},
	}
	for _, p := range projects {
		if p.ID != "" {
			if existing, ok := idx.byID[p.ID]; ok {
				if existing.Name == "" {
					existing.Name = p.Name
				}
				existing.URIs = dedupeStrings(append(existing.URIs, p.URIs...))
				if existing.CanonicalKey == "" {
					existing.CanonicalKey = p.CanonicalKey
				}
				idx.byID[p.ID] = existing
				p = existing
			} else {
				cp := p
				cp.URIs = dedupeStrings(p.URIs)
				idx.byID[p.ID] = cp
				p = cp
			}
		}
		for _, u := range p.URIs {
			norm := normalizeURIForMatch(u)
			if norm != "" {
				if _, exists := idx.byURI[norm]; !exists {
					idx.byURI[norm] = p
				}
			}
		}
	}
	ids := make([]string, 0, len(idx.byID))
	for id := range idx.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		idx.list = append(idx.list, idx.byID[id])
	}
	return idx
}

// ByID returns the project matching id, if indexed.
func (idx *ProjectIndex) ByID(id string) (ProjectTarget, bool) {
	if idx == nil || id == "" {
		return ProjectTarget{}, false
	}
	p, ok := idx.byID[id]
	return p, ok
}

// ByURI returns the project whose folder URI matches uri, if indexed.
func (idx *ProjectIndex) ByURI(uri string) (ProjectTarget, bool) {
	if idx == nil || uri == "" {
		return ProjectTarget{}, false
	}
	norm := normalizeURIForMatch(uri)
	if norm == "" {
		return ProjectTarget{}, false
	}
	if p, ok := idx.byURI[norm]; ok {
		return p, true
	}
	// Check prefix containment (e.g. conversation inside a subfolder of a project).
	bestLen := 0
	var best ProjectTarget
	found := false
	for u, p := range idx.byURI {
		if strings.HasPrefix(norm, u+"/") && len(u) > bestLen {
			best = p
			bestLen = len(u)
			found = true
		}
	}
	return best, found
}

// Matcher evaluates parsed .agysyncignore rules against a target Env.
type Matcher struct {
	Env         Env
	Rules       []Rule
	RepoPath    string
	LocalPath   string
	RepoExists  bool
	LocalExists bool
}

// Empty returns a Matcher with no rules for env.
func Empty(env Env) *Matcher {
	return &Matcher{Env: env}
}

// RuleCount returns the total number of parsed rules.
func (m *Matcher) RuleCount() int {
	if m == nil {
		return 0
	}
	return len(m.Rules)
}

// HasRules reports whether any rule is loaded.
func (m *Matcher) HasRules() bool {
	return m != nil && len(m.Rules) > 0
}

// LoadFiles loads the shared repo .agysyncignore and optional local .agysyncignore.
// Missing files are ignored; any syntax error returns a *ParseError.
func LoadFiles(repoIgnorePath, localIgnorePath string, env Env) (*Matcher, error) {
	m := &Matcher{
		Env:       env,
		RepoPath:  repoIgnorePath,
		LocalPath: localIgnorePath,
	}
	if repoIgnorePath != "" {
		data, err := os.ReadFile(repoIgnorePath)
		if err == nil {
			m.RepoExists = true
			rules, pErr := Parse(repoIgnorePath, false, string(data))
			if pErr != nil {
				return nil, pErr
			}
			m.Rules = append(m.Rules, rules...)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read %q: %w", repoIgnorePath, err)
		}
	}
	if localIgnorePath != "" && localIgnorePath != repoIgnorePath {
		data, err := os.ReadFile(localIgnorePath)
		if err == nil {
			m.LocalExists = true
			rules, pErr := Parse(localIgnorePath, true, string(data))
			if pErr != nil {
				return nil, pErr
			}
			m.Rules = append(m.Rules, rules...)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read %q: %w", localIgnorePath, err)
		}
	}
	return m, nil
}

// Parse parses .agysyncignore content and validates all headers, expressions, prefixes, and globs.
func Parse(source string, isLocal bool, content string) ([]Rule, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")

	section := SectionIgnore
	var exprRaw string
	var expr *Expr
	var rules []Rule

	for i, rawLine := range lines {
		lineNum := i + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Strip optional inline comment preceded by whitespace.
		line := stripInlineComment(trimmed)
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				return nil, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("unclosed section header %q", line)}
			}
			inner := strings.TrimSpace(line[1 : len(line)-1])
			sec, eRaw, parsedExpr, err := parseSectionHeader(source, lineNum, inner)
			if err != nil {
				return nil, err
			}
			section = sec
			exprRaw = eRaw
			expr = parsedExpr
			continue
		}

		negated := false
		ruleText := line
		if strings.HasPrefix(ruleText, "!") {
			negated = true
			ruleText = strings.TrimSpace(ruleText[1:])
			if ruleText == "" {
				return nil, &ParseError{Source: source, Line: lineNum, Message: "empty negated rule"}
			}
		}

		prefix, pattern, ok := strings.Cut(ruleText, ":")
		if !ok {
			return nil, &ParseError{
				Source:  source,
				Line:    lineNum,
				Message: fmt.Sprintf("missing entity prefix in %q (expected project:, conv:, title:, path:, skill:, or file:)", ruleText),
			}
		}
		kind, validKind := parseEntityKind(prefix)
		if !validKind {
			return nil, &ParseError{
				Source:  source,
				Line:    lineNum,
				Message: fmt.Sprintf("unknown entity prefix %q (expected project:, conv:, title:, path:, skill:, or file:)", prefix),
			}
		}
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			return nil, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("empty pattern for %s:", kind)}
		}
		if kind == KindPath || kind == KindFile {
			pattern = strings.ReplaceAll(pattern, `\`, "/")
		}
		if err := validateGlob(pattern); err != nil {
			return nil, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("invalid glob %q: %v", pattern, err)}
		}

		rules = append(rules, Rule{
			Source:  source,
			IsLocal: isLocal,
			Line:    lineNum,
			Section: section,
			ExprRaw: exprRaw,
			Expr:    expr,
			Negated: negated,
			Kind:    kind,
			Pattern: pattern,
			Raw:     line,
		})
	}
	return rules, nil
}

func parseSectionHeader(source string, lineNum int, inner string) (SectionKind, string, *Expr, error) {
	low := strings.ToLower(inner)
	if low == "ignore" {
		return SectionIgnore, "", nil, nil
	}
	head, rest, hasColon := strings.Cut(inner, ":")
	if !hasColon {
		return "", "", nil, &ParseError{
			Source:  source,
			Line:    lineNum,
			Message: fmt.Sprintf("unknown section header [%s] (expected [ignore], [only:<expr>], or [exclude:<expr>])", inner),
		}
	}
	switch strings.ToLower(strings.TrimSpace(head)) {
	case "only":
		expr, err := parseExpr(source, lineNum, rest)
		if err != nil {
			return "", "", nil, err
		}
		return SectionOnly, strings.TrimSpace(rest), expr, nil
	case "exclude":
		expr, err := parseExpr(source, lineNum, rest)
		if err != nil {
			return "", "", nil, err
		}
		return SectionExclude, strings.TrimSpace(rest), expr, nil
	default:
		return "", "", nil, &ParseError{
			Source:  source,
			Line:    lineNum,
			Message: fmt.Sprintf("unknown section header [%s] (expected [ignore], [only:<expr>], or [exclude:<expr>])", inner),
		}
	}
}

func parseExpr(source string, lineNum int, raw string) (*Expr, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, &ParseError{Source: source, Line: lineNum, Message: "empty environment expression"}
	}
	orParts := strings.Split(raw, ",")
	var branches [][]exprAtom
	for _, part := range orParts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("empty OR branch in expression %q", raw)}
		}
		andParts := strings.Split(part, "+")
		var branch []exprAtom
		for _, tok := range andParts {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				return nil, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("empty AND term in expression %q", raw)}
			}
			atom, err := parseExprAtom(source, lineNum, tok)
			if err != nil {
				return nil, err
			}
			branch = append(branch, atom)
		}
		branches = append(branches, branch)
	}
	return &Expr{Raw: raw, Branches: branches}, nil
}

func parseExprAtom(source string, lineNum int, tok string) (exprAtom, error) {
	neg := false
	if strings.HasPrefix(tok, "!") {
		neg = true
		tok = strings.TrimSpace(tok[1:])
		if tok == "" {
			return exprAtom{}, &ParseError{Source: source, Line: lineNum, Message: "empty negated selector"}
		}
	}
	if key, val, ok := strings.Cut(tok, ":"); ok {
		val = strings.TrimSpace(val)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "machine":
			if val == "" {
				return exprAtom{}, &ParseError{Source: source, Line: lineNum, Message: "empty machine: selector"}
			}
			if err := validateGlob(val); err != nil {
				return exprAtom{}, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("invalid machine glob %q: %v", val, err)}
			}
			return exprAtom{negated: neg, kind: atomMachine, value: val}, nil
		case "tag":
			if val == "" || !validTagRe.MatchString(val) {
				return exprAtom{}, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("invalid tag selector %q", val)}
			}
			return exprAtom{negated: neg, kind: atomTag, value: strings.ToLower(val)}, nil
		default:
			return exprAtom{}, &ParseError{Source: source, Line: lineNum, Message: fmt.Sprintf("unknown selector prefix %q (expected OS, bsd, unix, machine:, or tag:)", key)}
		}
	}

	low := strings.ToLower(tok)
	if knownFamilies[low] {
		return exprAtom{negated: neg, kind: atomFamily, value: low}, nil
	}
	if normOS, ok := NormalizeOS(low); ok {
		return exprAtom{negated: neg, kind: atomOS, value: normOS}, nil
	}
	return exprAtom{}, &ParseError{
		Source:  source,
		Line:    lineNum,
		Message: fmt.Sprintf("unknown environment selector %q (expected linux, macos/darwin, windows/win, freebsd, openbsd, netbsd, dragonfly, bsd, unix, machine:<glob>, or tag:<name>)", tok),
	}
}

func parseEntityKind(prefix string) (EntityKind, bool) {
	switch strings.ToLower(strings.TrimSpace(prefix)) {
	case "project", "proj":
		return KindProject, true
	case "conv", "conversation":
		return KindConv, true
	case "title":
		return KindTitle, true
	case "path":
		return KindPath, true
	case "skill":
		return KindSkill, true
	case "file":
		return KindFile, true
	default:
		return "", false
	}
}

func stripInlineComment(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

func (m *Matcher) actionForRule(r *Rule) Action {
	if r.Negated {
		return ActionInclude
	}
	switch r.Section {
	case SectionIgnore:
		return ActionIgnore
	case SectionOnly:
		if r.Expr != nil && r.Expr.Matches(m.Env) {
			return ActionInclude
		}
		return ActionOutOfScope
	case SectionExclude:
		if r.Expr != nil && r.Expr.Matches(m.Env) {
			return ActionOutOfScope
		}
		return ActionInclude
	default:
		return ActionInclude
	}
}

// MatchProject evaluates rules against a project target.
func (m *Matcher) MatchProject(p ProjectTarget) Decision {
	if m == nil || len(m.Rules) == 0 {
		return Decision{Action: ActionInclude}
	}
	var matched *Rule
	for i := range m.Rules {
		r := &m.Rules[i]
		if ruleMatchesProject(r, p) {
			matched = r
		}
	}
	if matched == nil {
		return Decision{Action: ActionInclude}
	}
	return Decision{Action: m.actionForRule(matched), MatchedRule: matched}
}

// MatchConversation evaluates direct rules first; if none match, it inherits from the parent project.
func (m *Matcher) MatchConversation(c ConvTarget, projLookup ProjectLookup) Decision {
	if m == nil || len(m.Rules) == 0 {
		return Decision{Action: ActionInclude}
	}
	var matched *Rule
	for i := range m.Rules {
		r := &m.Rules[i]
		if ruleMatchesConversationDirect(r, c) {
			matched = r
		}
	}
	if matched != nil {
		return Decision{Action: m.actionForRule(matched), MatchedRule: matched}
	}

	if projLookup != nil {
		var proj ProjectTarget
		var ok bool
		if c.ProjectID != "" {
			proj, ok = projLookup.ByID(c.ProjectID)
		}
		if !ok {
			for _, u := range c.URIs {
				if proj, ok = projLookup.ByURI(u); ok {
					break
				}
			}
		}
		if ok {
			pDec := m.MatchProject(proj)
			if pDec.Action != ActionInclude {
				label := proj.Name
				if label == "" {
					label = proj.ID
				} else if proj.ID != "" {
					label = fmt.Sprintf("%s (%s)", proj.Name, proj.ID)
				}
				return Decision{
					Action:        pDec.Action,
					MatchedRule:   pDec.MatchedRule,
					InheritedFrom: "project:" + label,
				}
			}
		}
	}
	return Decision{Action: ActionInclude}
}

// MatchSkill evaluates rules against a global skill directory name.
func (m *Matcher) MatchSkill(skillName string) Decision {
	if m == nil || len(m.Rules) == 0 {
		return Decision{Action: ActionInclude}
	}
	var matched *Rule
	for i := range m.Rules {
		r := &m.Rules[i]
		if r.Kind == KindSkill && matchGlob(strings.ToLower(r.Pattern), strings.ToLower(skillName), false) {
			matched = r
		}
	}
	if matched == nil {
		return Decision{Action: ActionInclude}
	}
	return Decision{Action: m.actionForRule(matched), MatchedRule: matched}
}

// MatchFile evaluates rules against a customization relative slash key
// (e.g. "rules/GEMINI.md", "mcp_config.json", "skills/skills.json", "skills/my-skill/SKILL.md").
// If no direct file: rule matches and relKey is inside "skills/<name>/...", it inherits from skill:<name>.
func (m *Matcher) MatchFile(relKey string) Decision {
	if m == nil || len(m.Rules) == 0 {
		return Decision{Action: ActionInclude}
	}
	norm := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(relKey), `\`, "/"), "/")
	var matched *Rule
	for i := range m.Rules {
		r := &m.Rules[i]
		if r.Kind == KindFile && ruleMatchesFile(r.Pattern, norm) {
			matched = r
		}
	}
	if matched != nil {
		return Decision{Action: m.actionForRule(matched), MatchedRule: matched}
	}

	if strings.HasPrefix(norm, "skills/") {
		rest := strings.TrimPrefix(norm, "skills/")
		if skillName, _, hasSlash := strings.Cut(rest, "/"); hasSlash && skillName != "" {
			sDec := m.MatchSkill(skillName)
			if sDec.Action != ActionInclude {
				return Decision{
					Action:        sDec.Action,
					MatchedRule:   sDec.MatchedRule,
					InheritedFrom: "skill:" + skillName,
				}
			}
		}
	}
	return Decision{Action: ActionInclude}
}

func ruleMatchesProject(r *Rule, p ProjectTarget) bool {
	switch r.Kind {
	case KindProject:
		pat := strings.ToLower(r.Pattern)
		if p.Name != "" && matchGlob(pat, strings.ToLower(p.Name), false) {
			return true
		}
		if p.ID != "" {
			lowID := strings.ToLower(p.ID)
			if !hasGlobMeta(pat) {
				if lowID == pat || strings.HasPrefix(lowID, pat) {
					return true
				}
			} else if matchGlob(pat, lowID, false) {
				return true
			}
		}
		return false
	case KindPath:
		return matchesAnyURI(r.Pattern, p.URIs)
	default:
		return false
	}
}

func ruleMatchesConversationDirect(r *Rule, c ConvTarget) bool {
	switch r.Kind {
	case KindConv:
		pat := strings.ToLower(r.Pattern)
		lowID := strings.ToLower(c.ID)
		if lowID == "" {
			return false
		}
		if !hasGlobMeta(pat) {
			return lowID == pat || strings.HasPrefix(lowID, pat)
		}
		return matchGlob(pat, lowID, false)
	case KindTitle:
		return c.Title != "" && matchGlob(strings.ToLower(r.Pattern), strings.ToLower(c.Title), false)
	case KindPath:
		return matchesAnyURI(r.Pattern, c.URIs)
	default:
		return false
	}
}

func ruleMatchesFile(pattern, relKey string) bool {
	pat := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(pattern, `\`, "/"), "/"))
	low := strings.ToLower(relKey)
	if matchGlob(pat, low, true) {
		return true
	}
	// Allow shorthand basenames for top-level rules/skills.json (e.g. file:GEMINI.md).
	if !strings.Contains(pat, "/") {
		switch low {
		case "rules/gemini.md", "rules/agents.md", "skills/skills.json":
			return matchGlob(pat, path.Base(low), false)
		}
	}
	return false
}

func matchesAnyURI(pattern string, uris []string) bool {
	if len(uris) == 0 {
		return false
	}
	pat := strings.ToLower(strings.ReplaceAll(pattern, `\`, "/"))
	for _, u := range uris {
		candidates := uriCandidates(u)
		for _, c := range candidates {
			if matchGlob(pat, strings.ToLower(c), true) {
				return true
			}
			// If pattern has no trailing wildcard, also match direct child paths under it.
			trimmedPat := strings.TrimRight(pat, "/")
			if !strings.HasSuffix(pat, "/**") && !hasGlobMeta(trimmedPat) && strings.HasPrefix(strings.ToLower(c), trimmedPat+"/") {
				return true
			}
		}
	}
	return false
}

func uriCandidates(raw string) []string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if raw == "" {
		return nil
	}
	out := []string{strings.TrimRight(raw, "/")}
	if strings.HasPrefix(strings.ToLower(raw), "file://") {
		if u, err := url.Parse(raw); err == nil {
			p := strings.ReplaceAll(u.Path, `\`, "/")
			if winDriveLeadingSlashRe.MatchString(p) {
				p = p[1:]
			}
			if p != "" {
				out = append(out, strings.TrimRight(p, "/"))
			}
		}
	}
	return dedupeStrings(out)
}

func normalizeURIForMatch(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/")))
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "file://") {
		if u, err := url.Parse(raw); err == nil {
			p := strings.ReplaceAll(u.Path, `\`, "/")
			if winDriveLeadingSlashRe.MatchString(p) {
				p = p[1:]
			}
			if p != "" {
				return "file://" + strings.TrimRight(p, "/")
			}
		}
	}
	return strings.TrimRight(raw, "/")
}

func hasGlobMeta(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

func validateGlob(pattern string) error {
	// Convert ** into * for syntax validation with path.Match.
	check := strings.ReplaceAll(pattern, "**", "*")
	_, err := path.Match(check, "")
	return err
}

func matchGlob(pattern, value string, slashAware bool) bool {
	if !strings.Contains(pattern, "**") {
		if !slashAware {
			// Match against full value even when value contains slashes.
			re := globSegmentToRegexp(pattern, true)
			return re.MatchString(value)
		}
		ok, err := path.Match(pattern, value)
		return err == nil && ok
	}
	re := globSegmentToRegexp(pattern, false)
	return re.MatchString(value)
}

func globSegmentToRegexp(pattern string, starCrossesSlash bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch ch {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else if starCrossesSlash {
				b.WriteString(".*")
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			if starCrossesSlash {
				b.WriteByte('.')
			} else {
				b.WriteString("[^/]")
			}
		case '[':
			j := i + 1
			if j < len(pattern) && pattern[j] == '!' {
				j++
			}
			if j < len(pattern) && pattern[j] == ']' {
				j++
			}
			for j < len(pattern) && pattern[j] != ']' {
				j++
			}
			if j >= len(pattern) {
				b.WriteString(`\[`)
			} else {
				cls := pattern[i+1 : j]
				if strings.HasPrefix(cls, "!") {
					cls = "^" + cls[1:]
				}
				b.WriteByte('[')
				b.WriteString(cls)
				b.WriteByte(']')
				i = j
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	b.WriteByte('$')
	re, err := regexp.Compile(b.String())
	if err != nil {
		return regexp.MustCompile(`^$`)
	}
	return re
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// Template returns a richly commented starter .agysyncignore file in English or Spanish.
func Template(locale string, isLocal bool) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "es") {
		if isLocal {
			return `# agysync: reglas locales opcionales (.agysyncignore junto a config.yaml)
# Este archivo NUNCA se sube al repositorio Git.
# Tiene precedencia sobre el .agysyncignore compartido del repositorio.
# Dentro de ambos archivos, la ultima regla coincidente gana.
#
# Secciones:
#   [ignore]          No respalda ni descarga en ningun equipo (por defecto).
#   [only:<expr>]     Respalda y descarga solo donde <expr> coincida.
#   [exclude:<expr>]  Respalda y descarga en todos lados excepto donde <expr> coincida.
#
# Selectores: linux, darwin (macos), windows (win), freebsd, openbsd, netbsd,
#             dragonfly, bsd, unix, machine:<glob>, tag:<nombre>
# Operadores: ',' = OR, '+' = AND, '!' = negacion
# Prefijos:   project:, conv:, title:, path:, skill:, file:
#
# Ejemplo: ignorar localmente un proyecto temporal sin nombrarlo en Git.
# [ignore]
# project:scratch-*
# conv:12345678
`
		}
		return `# agysync: reglas compartidas de alcance y exclusion (.agysyncignore)
# Este archivo se versiona en el repositorio Git de datos y viaja entre equipos.
# La ultima regla coincidente gana (igual que .gitignore).
#
# Secciones:
#   [ignore]          No respalda (push/archive) ni descarga (pull).
#   [only:<expr>]     Solo sincroniza en los entornos que cumplan <expr>.
#                     En los demas se omite en pull y queda protegido en push --prune.
#   [exclude:<expr>]  Sincroniza en todos los entornos excepto donde <expr> coincida.
#
# Selectores de entorno:
#   SO:         linux, darwin (macos), windows (win), freebsd, openbsd, netbsd, dragonfly
#   Familias:   bsd, unix
#   Identidad:  machine:<glob>, tag:<nombre>  (tags definidos en config.yaml)
#   Operadores: ',' = OR, '+' = AND, '!' = negacion
#
# Prefijos de entidad:
#   project:<nombre|id|glob>   (sus conversaciones heredan automaticamente la regla)
#   conv:<uuid|prefijo|glob>   (puede sobrescribir la herencia de un proyecto)
#   title:<glob>               (titulo de conversacion, sin distinguir mayusculas)
#   path:<glob>                (URI portable agysync://root/... o ruta; soporta **)
#   skill:<nombre|glob>        (skills globales en config/skills/)
#   file:<ruta|glob>           (GEMINI.md, AGENTS.md, mcp_config.json, skills/**)
#   !prefijo:patron            (excepcion para volver a incluir algo excluido antes)
#
# Limpieza opt-in de elementos ya existentes:
#   agysync pull --prune-ignored   Limpia copias LOCALES de items [only]/[exclude].
#   agysync push --prune-ignored   Retira del REPO copias previas de items [ignore].
#
# Ejemplos (descomenta los que necesites):
#
# [ignore]
# project:scratch-*
# title:temp debug*
#
# [only:linux]
# project:linux-tools
# skill:linux-packaging
#
# [only:linux,bsd]
# project:unix-scripts
#
# [only:macos]
# project:macos-app
#
# [only:windows]
# project:windows-utils
#
# [only:tag:work]
# file:mcp_config.json
#
# [exclude:windows]
# project:posix-dotfiles
# !conv:deadbeef
`
	}

	if isLocal {
		return `# agysync: optional local rules (.agysyncignore next to config.yaml)
# This file is NEVER committed to the Git data repository.
# It overrides the shared repository .agysyncignore on this machine.
# Across both files, the last matching rule wins.
#
# Sections:
#   [ignore]          Do not back up or pull on any machine (default).
#   [only:<expr>]     Back up and pull only where <expr> matches.
#   [exclude:<expr>]  Back up and pull everywhere except where <expr> matches.
#
# Selectors: linux, darwin (macos), windows (win), freebsd, openbsd, netbsd,
#            dragonfly, bsd, unix, machine:<glob>, tag:<name>
# Operators: ',' = OR, '+' = AND, '!' = negation
# Prefixes:  project:, conv:, title:, path:, skill:, file:
#
# Example: ignore a temporary local project without naming it in Git.
# [ignore]
# project:scratch-*
# conv:12345678
`
	}
	return `# agysync: shared environment-scoping and ignore rules (.agysyncignore)
# This file is versioned in the Git data repository and shared across machines.
# The last matching rule wins (just like .gitignore).
#
# Sections:
#   [ignore]          Skip push, archive/, and pull everywhere.
#   [only:<expr>]     Sync only on environments matching <expr>.
#                     Elsewhere: skipped on pull and protected from push --prune.
#   [exclude:<expr>]  Sync everywhere except environments matching <expr>.
#
# Environment selectors:
#   OS:         linux, darwin (macos), windows (win), freebsd, openbsd, netbsd, dragonfly
#   Families:   bsd, unix
#   Identity:   machine:<glob>, tag:<name>  (tags are configured in config.yaml)
#   Operators:  ',' = OR, '+' = AND, '!' = negation
#
# Entity prefixes:
#   project:<name|id|glob>     (its conversations inherit the rule automatically)
#   conv:<uuid|prefix|glob>    (can override project inheritance)
#   title:<glob>               (case-insensitive conversation title match)
#   path:<glob>                (portable agysync://root/... URI or path; supports **)
#   skill:<name|glob>          (global skills under config/skills/)
#   file:<path|glob>           (GEMINI.md, AGENTS.md, mcp_config.json, skills/**)
#   !prefix:pattern            (exception to re-include an earlier match)
#
# Opt-in cleanup for already-existing items:
#   agysync pull --prune-ignored   Removes LOCAL copies of [only]/[exclude] items.
#   agysync push --prune-ignored   Removes REPO snapshots of [ignore] items.
#
# Examples (uncomment what you need):
#
# [ignore]
# project:scratch-*
# title:temp debug*
#
# [only:linux]
# project:linux-tools
# skill:linux-packaging
#
# [only:linux,bsd]
# project:unix-scripts
#
# [only:macos]
# project:macos-app
#
# [only:windows]
# project:windows-utils
#
# [only:tag:work]
# file:mcp_config.json
#
# [exclude:windows]
# project:posix-dotfiles
# !conv:deadbeef
`
}
