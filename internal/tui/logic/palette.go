package logic

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Match is how well a query matches; Hits are the matched characters (rune indexes).
type Match struct {
	Score float64
	Hits  []int
}

// boundary says whether a word starts after the rune at i; also before the text.
func boundary(t []rune, i int) bool {
	return i < 0 || i >= len(t) || unicode.IsSpace(t[i]) || strings.ContainsRune(`./_-@:`, t[i])
}

// localeCompare orders names the way people read them: case only breaks ties, lower first.
func localeCompare(a, b string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(b, a))
}

// Fuzzy matches q against text (case-insensitive): every query character must
// appear in order. Prefixes, word starts and runs score higher; nil when it
// does not match.
func Fuzzy(q, text string) *Match {
	query := strings.ToLower(strings.TrimSpace(q))
	if query == "" {
		return &Match{}
	}
	low := strings.ToLower(text)
	t := []rune(low)
	// A contiguous match wins outright; the earlier and the more word-aligned, the better.
	if b := strings.Index(low, query); b >= 0 {
		at, n := utf8.RuneCountInString(low[:b]), utf8.RuneCountInString(query)
		hits := make([]int, n)
		for k := range hits {
			hits[k] = at + k
		}
		bonus := 0.0
		switch {
		case at == 0:
			bonus = 50
		case boundary(t, at-1):
			bonus = 25
		}
		return &Match{100 + bonus - float64(at)*0.5 - float64(len(t)-n)*0.1, hits}
	}
	var hits []int
	score, from := 0.0, 0
	for _, ch := range query {
		if ch == ' ' {
			continue
		}
		// Prefer the next occurrence at a word start, else the next one at all.
		i := -1
		for k := from; k < len(t); k++ {
			if t[k] != ch {
				continue
			}
			if i < 0 {
				i = k
			}
			if boundary(t, k-1) {
				i = k
				break
			}
		}
		if i < 0 {
			return nil
		}
		switch {
		case boundary(t, i-1):
			score += 8
		case len(hits) > 0 && hits[len(hits)-1] == i-1:
			score += 5
		default:
			score++
		}
		score -= float64(min(i-from, 6)) * 0.3
		hits = append(hits, i)
		from = i + 1
	}
	return &Match{score, hits}
}

// Run is a stretch of text, matched or not.
type Run struct {
	Text string
	Hit  bool
}

// Highlight splits text into plain and matched runs.
func Highlight(text string, hits []int) []Run {
	var out []Run
	i := 0
	for _, r := range text {
		hit := slices.Contains(hits, i)
		if len(out) > 0 && out[len(out)-1].Hit == hit {
			out[len(out)-1].Text += string(r)
		} else {
			out = append(out, Run{string(r), hit})
		}
		i++
	}
	return out
}

func wordStart(text, q string) bool {
	low := strings.ToLower(text)
	b := strings.Index(low, strings.ToLower(q))
	return b >= 0 && boundary([]rune(low), utf8.RuneCountInString(low[:b])-1)
}

// Candidate is something the palette can offer.
type Candidate struct{ ID, Group, Label, Keywords string }

// Ranked is a candidate that matched.
type Ranked struct {
	Candidate
	Match Match
}

// Rank is the matching items, best first within each group, groups in order, at
// most limit[group] (else 50) each. Keywords (descriptions, synonyms) match only
// as a whole word start, below the label, without highlights: loose
// subsequences of long descriptions would match almost anything.
func Rank(items []Candidate, q string, order []string, limit ...map[string]int) []Ranked {
	var out []Ranked
	want := strings.TrimSpace(q)
	for _, group := range order {
		var scored []Ranked
		for _, it := range items {
			if it.Group != group {
				continue
			}
			if m := Fuzzy(q, it.Label); m != nil {
				scored = append(scored, Ranked{it, *m})
			} else if want != "" && it.Keywords != "" && wordStart(it.Keywords, want) {
				scored = append(scored, Ranked{it, Match{Score: 40}})
			}
		}
		slices.SortStableFunc(scored, func(a, b Ranked) int {
			return cmp.Or(cmp.Compare(b.Match.Score, a.Match.Score), utf8.RuneCountInString(a.Label)-utf8.RuneCountInString(b.Label), localeCompare(a.Label, b.Label))
		})
		most := 50
		if len(limit) > 0 {
			if n, ok := limit[0][group]; ok {
				most = n
			}
		}
		out = append(out, scored[:min(most, len(scored))]...)
	}
	return out
}
