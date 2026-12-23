package logic

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Seg is one segment of an option name; Kind is "attr", "name" or "list".
type Seg struct{ Text, Kind string }

var placeholder = regexp.MustCompile(`^<.+>$`)

// OptionSegments splits an option name into its attribute path: dots separate segments,
// a quoted segment keeps its dots, <name> is a placeholder and * stands for list elements.
func OptionSegments(name string) []Seg {
	var segs []Seg
	i := 0
	for {
		var text []byte
		quoted := i < len(name) && name[i] == '"'
		if quoted {
			for i++; i < len(name) && name[i] != '"'; i++ {
				if name[i] == '\\' {
					i++
				}
				if i < len(name) {
					text = append(text, name[i])
				}
			}
			i++ // closing quote
		} else {
			end := len(name)
			if dot := strings.IndexByte(name[i:], '.'); dot >= 0 {
				end = i + dot
			}
			text = []byte(name[i:end])
			i = end
		}
		kind := "attr"
		switch {
		case quoted:
		case placeholder.Match(text):
			kind = "name"
		case string(text) == "*":
			kind = "list"
		}
		segs = append(segs, Seg{string(text), kind})
		if i >= len(name) || name[i] != '.' {
			return segs
		}
		i++
	}
}

// FillPath is the settings path for an option, with the user's names in place of the placeholders, in order.
func FillPath(segs []Seg, names []string) []string {
	out := make([]string, len(segs))
	n := 0
	for i, s := range segs {
		out[i] = s.Text
		if s.Kind == "name" {
			out[i] = ""
			if n < len(names) {
				out[i] = names[n]
			}
			n++
		}
	}
	return out
}

// MatchOption returns the names that fill a documented option's placeholders to give
// this concrete path; false when the option does not declare it.
func MatchOption(generic string, path []string) ([]string, bool) {
	segs := OptionSegments(generic)
	if len(segs) != len(path) {
		return nil, false
	}
	names := []string{}
	for i, s := range segs {
		if s.Kind == "name" {
			names = append(names, path[i])
		} else if s.Kind == "list" || s.Text != path[i] {
			return nil, false
		}
	}
	return names, true
}

var plainAttr = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_'-]*$`)

// PathName writes a path back as an option name, quoting segments that need it.
func PathName(path []string) string {
	out := make([]string, len(path))
	for i, p := range path {
		if out[i] = p; !plainAttr.MatchString(p) {
			out[i] = JSON(p)
		}
	}
	return strings.Join(out, ".")
}

// Scalar is the control of a single value: Kind "number" (Min, Max), "text" (NoSpaces) or "select" (Choices).
type Scalar struct {
	Kind     string
	Min, Max *float64
	NoSpaces bool
	Choices  []any
}

// Control is the form control of an option: a Scalar (maybe Nullable), or Kind
// "switch", "tristate", "list" (of Item), "tree" or "json".
type Control struct {
	Scalar
	Nullable bool
	Item     *Scalar
}

var (
	// Attribute sets, submodules, lists of them and settings formats' values: edited as a nested form.
	nestedType   = regexp.MustCompile(`^((lazy )?attribute set( of .*)?|(open )?submodule.*|list of .*|(JSON|TOML|YAML.*) value)$`)
	intType      = regexp.MustCompile(`^(signed )?integer$`)
	betweenType  = regexp.MustCompile(`^(?:\d+ bit (?:unsigned |signed )?integer;|integer) between (-?\d+) and (-?\d+)`)
	unsignedType = regexp.MustCompile(`^unsigned integer, meaning >=0`)
	positiveType = regexp.MustCompile(`^positive integer, meaning >0`)
	stringType   = regexp.MustCompile(`^(non-empty |single-line )?string( without spaces)?$`)
	textType     = regexp.MustCompile(`^(absolute )?path$|^string matching the pattern |^strings concatenated with `)
	oneOfChoice  = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"|(-?\d+)`)
)

func scalarType(t string) *Scalar {
	number := func(s string) *float64 {
		f, _ := strconv.ParseFloat(s, 64)
		return &f
	}
	if intType.MatchString(t) {
		return &Scalar{Kind: "number"}
	}
	// "16 bit unsigned integer; between 0 and 65535 (both inclusive)", "integer between 1 and 10 (both inclusive)"
	if m := betweenType.FindStringSubmatch(t); m != nil {
		return &Scalar{Kind: "number", Min: number(m[1]), Max: number(m[2])}
	}
	if unsignedType.MatchString(t) {
		return &Scalar{Kind: "number", Min: number("0")}
	}
	if positiveType.MatchString(t) {
		return &Scalar{Kind: "number", Min: number("1")}
	}
	if stringType.MatchString(t) {
		return &Scalar{Kind: "text", NoSpaces: strings.HasSuffix(t, "without spaces")}
	}
	if textType.MatchString(t) {
		return &Scalar{Kind: "text"}
	}
	if rest, ok := strings.CutPrefix(t, "one of "); ok {
		var choices []any
		for _, m := range oneOfChoice.FindAllStringSubmatch(rest, -1) {
			if !strings.HasPrefix(m[0], `"`) {
				choices = append(choices, jsNumber(m[2]))
				continue
			}
			s := m[1]
			_ = json.Unmarshal([]byte(`"`+s+`"`), &s) // an escape JSON does not know stays as written
			choices = append(choices, s)
		}
		if len(choices) > 0 {
			return &Scalar{Kind: "select", Choices: choices}
		}
	}
	return nil
}

// ControlFor says which form control edits an option of this type (the type string NixOS documents).
func ControlFor(typ string) Control {
	t := strings.TrimSpace(typ)
	kind := func(k string) Control { return Control{Scalar: Scalar{Kind: k}} }
	switch t {
	case "boolean":
		return kind("switch")
	case "null or boolean":
		return kind("tristate")
	}
	rest, nullable := strings.CutPrefix(t, "null or ")
	if s := scalarType(rest); s != nil {
		return Control{Scalar: *s, Nullable: nullable}
	}
	if item, ok := strings.CutPrefix(t, "list of "); ok && !nullable {
		if s := scalarType(item); s != nil {
			c := kind("list")
			c.Item = s
			return c
		}
	}
	if nestedType.MatchString(t) {
		return kind("tree")
	}
	return kind("json")
}

// ---- Nix literals (option defaults and examples come as Nix expressions) ----

// jsNumber is a written number in its shortest form, as a json.Number.
func jsNumber(s string) json.Number {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return json.Number(strconv.FormatInt(n, 10))
	}
	f, _ := strconv.ParseFloat(s, 64)
	return json.Number(JSON(f))
}

// parseJSON reads exactly one JSON value, keeping numbers as written.
func parseJSON(s string) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader([]byte(s)))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, false
	}
	_, err := dec.Token()
	return v, err == io.EOF
}

var nixWord = regexp.MustCompile(`^(-?\d+(?:\.\d+)?|true|false|null)`)

// ParseNix reads a simple Nix literal (bool, null, number, string, list of those);
// false when it is anything else, or there is none.
func ParseNix(src *string) (any, bool) {
	if src == nil {
		return nil, false
	}
	p := &nixParser{src: *src}
	v, ok := p.value()
	p.space()
	if !ok || p.i < len(p.src) {
		return nil, false
	}
	return v, true
}

type nixParser struct {
	src string
	i   int
}

func (p *nixParser) space() {
	for p.i < len(p.src) {
		r, n := utf8.DecodeRuneInString(p.src[p.i:])
		if !unicode.IsSpace(r) {
			return
		}
		p.i += n
	}
}

func (p *nixParser) at(i int) byte {
	if i < len(p.src) {
		return p.src[i]
	}
	return 0
}

func (p *nixParser) value() (any, bool) {
	p.space()
	switch p.at(p.i) {
	case '"':
		var out []byte
		for p.i++; p.i < len(p.src) && p.src[p.i] != '"'; p.i++ {
			c := p.src[p.i]
			if c == '$' && p.at(p.i+1) == '{' {
				return nil, false // interpolation
			}
			if c == '\\' {
				if p.i++; p.i >= len(p.src) {
					return nil, false
				}
				switch c = p.src[p.i]; c {
				case 'n':
					c = '\n'
				case 't':
					c = '\t'
				case 'r':
					c = '\r'
				}
			}
			out = append(out, c)
		}
		if p.at(p.i) != '"' {
			return nil, false
		}
		p.i++
		return string(out), true
	case '[':
		p.i++
		items := []any{}
		for {
			p.space()
			if p.at(p.i) == ']' {
				p.i++
				return items, true
			}
			if p.i >= len(p.src) {
				return nil, false
			}
			v, ok := p.value()
			if !ok {
				return nil, false
			}
			items = append(items, v)
		}
	}
	m := nixWord.FindString(p.src[p.i:])
	next := p.at(p.i + len(m))
	if m == "" || next == '_' || next == '.' || next == '-' || next < utf8.RuneSelf && (unicode.IsLetter(rune(next)) || unicode.IsDigit(rune(next))) {
		return nil, false
	}
	p.i += len(m)
	switch m {
	case "true", "false":
		return m == "true", true
	case "null":
		return nil, true
	}
	return jsNumber(m), true
}

// ---- option descriptions (Markdown) ----

// DocSpan is a stretch of a description in one voice: Kind "" (prose), "code", "strong", "em" or "link" (to URL).
type DocSpan struct{ Kind, Text, URL string }

// DocBlock is a part of a description, Depth levels in: a paragraph (Kind "text"), a list item ("item", after
// its Mark), a block of code ("code", in Code) or the word an admonition starts with ("note": Warning).
type DocBlock struct {
	Kind, Mark, Code string
	Depth            int
	Text             []DocSpan
}

var (
	docItem   = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])(\s+)(\S.*)$`)
	docNote   = regexp.MustCompile(`^:::+\s*\{?\.?([A-Za-z]+)`)
	docHead   = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	docEscape = regexp.MustCompile("\\\\([\\\\`*_{}\\[\\]()<>#$.!'\"-])")
	docMark   = regexp.MustCompile("\\[([^\\]]*)\\]\\((#[^\\s)]+|https?://[^\\s)]+)\\)" + // 1 a link's text, 2 its target
		"|(?:\\{[a-z]+\\})?(?:``(.+?)``|`([^`]+)`)" + // 3, 4 code, maybe with a role: {option}`x`
		"|<(https?://[^\\s>]+)>" + // 5 a bare address
		"|\\*\\*([^*]+)\\*\\*" + // 6 strong
		"|\\*([^*\\s](?:[^*]*[^*\\s])?)\\*") // 7 emphasis
)

func docSpans(text string) []DocSpan {
	var out []DocSpan
	prose := func(s string) {
		if s = docEscape.ReplaceAllString(s, "$1"); s == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Kind == "" {
			out[n-1].Text += s
			return
		}
		out = append(out, DocSpan{Text: s})
	}
	for text != "" {
		m := docMark.FindStringSubmatchIndex(text)
		if m == nil {
			prose(text)
			break
		}
		group := func(n int) string {
			if m[2*n] < 0 {
				return ""
			}
			return text[m[2*n]:m[2*n+1]]
		}
		if m[14] >= 0 && m[0] > 0 && !strings.ContainsRune(" \t(", rune(text[m[0]-1])) { // a*b*c is no emphasis
			prose(text[:m[0]+1])
			text = text[m[0]+1:]
			continue
		}
		prose(text[:m[0]])
		label, target := group(1), group(2)
		switch {
		case target != "" && label == "": // a reference to another option, or a section of the manual
			label = strings.TrimPrefix(strings.TrimPrefix(target, "#"), "opt-")
			fallthrough
		case target != "":
			var plain strings.Builder
			for _, s := range docSpans(label) {
				plain.WriteString(s.Text)
			}
			if strings.HasPrefix(target, "#") {
				out = append(out, DocSpan{Kind: "code", Text: plain.String()})
			} else {
				out = append(out, DocSpan{"link", plain.String(), target})
			}
		case group(5) != "":
			out = append(out, DocSpan{"link", group(5), group(5)})
		case group(6) != "":
			out = append(out, DocSpan{Kind: "strong", Text: group(6)})
		case group(7) != "":
			out = append(out, DocSpan{Kind: "em", Text: group(7)})
		default:
			out = append(out, DocSpan{Kind: "code", Text: strings.TrimSpace(group(3) + group(4))})
		}
		text = text[m[1]:]
	}
	return out
}

// Docs reads an option's description: paragraphs, lists, blocks of code and admonitions.
func Docs(md string) []DocBlock {
	var (
		out    []DocBlock
		text   []string // the paragraph or item being read
		cur    = DocBlock{Kind: "text"}
		levels []int // the column where the text of each list item around it starts
		inNote int
		fence  string // what ends the block of code being read
	)
	flush := func() {
		if len(text) > 0 {
			cur.Text = docSpans(strings.Join(text, " "))
			out = append(out, cur)
		}
		text, cur = nil, DocBlock{Kind: "text"}
	}
	depth := func(column int) int {
		for len(levels) > 0 && column < levels[len(levels)-1] {
			levels = levels[:len(levels)-1]
		}
		return inNote + len(levels)
	}
	margin := 0
	for line := range strings.SplitSeq(strings.ReplaceAll(strings.ReplaceAll(md, "\r", ""), "\t", "    "), "\n") {
		t := strings.TrimSpace(line)
		column := len(line) - len(strings.TrimLeft(line, " "))
		if fence != "" {
			code := &out[len(out)-1]
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				fence = ""
				code.Code = strings.TrimSuffix(code.Code, "\n")
			} else {
				code.Code += line[min(margin, column):] + "\n"
			}
			continue
		}
		switch item := docItem.FindStringSubmatch(line); {
		case t == "":
			flush()
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			flush()
			fence, margin = t[:len(t)-len(strings.TrimLeft(t, t[:1]))], column
			if strings.HasSuffix(t[len(fence):], fence) { // all on one line
				out = append(out, DocBlock{Kind: "code", Depth: depth(column), Code: strings.Trim(t, t[:1])})
				fence = ""
				continue
			}
			out = append(out, DocBlock{Kind: "code", Depth: depth(column)})
		case strings.HasPrefix(t, ":::"):
			flush()
			levels, inNote = nil, 0
			if m := docNote.FindStringSubmatch(t); m != nil {
				word := strings.ToUpper(m[1][:1]) + m[1][1:]
				out, inNote = append(out, DocBlock{Kind: "note", Text: []DocSpan{{Kind: "strong", Text: word}}}), 1
			}
		case docHead.MatchString(t):
			flush()
			out = append(out, DocBlock{Kind: "text", Depth: depth(column), Text: []DocSpan{{Kind: "strong", Text: docHead.FindStringSubmatch(t)[1]}}})
		// a line of a paragraph that happens to start with a number is not an item
		case item != nil && (len(text) == 0 || cur.Kind == "item" || len(item[2]) == 1 || item[2] == "1."):
			flush()
			cur = DocBlock{Kind: "item", Mark: item[2], Depth: depth(column)}
			if len(item[2]) == 1 {
				cur.Mark = "•"
			}
			levels = append(levels, len(item[1])+len(item[2])+len(item[3]))
			text = []string{item[4]}
		default:
			if len(text) == 0 {
				cur.Depth = depth(column)
			}
			text = append(text, t)
		}
	}
	flush()
	return out
}
