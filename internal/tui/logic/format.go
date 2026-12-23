// Package logic decides what the console shows and what its buttons do, apart
// from drawing it: the same rules, and the same words, as web/src/lib.
package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// Arch is "x86_64" for "x86_64-linux".
func Arch(system string) string { return strings.TrimSuffix(system, "-linux") }

var errorPrefix = regexp.MustCompile(`^error:\s*`)

// FirstLine is the first line of an evaluation error, without Nix's "error:".
func FirstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return errorPrefix.ReplaceAllString(line, "")
}

// Plural is "1 machine" or "3 machines"; many is the plural when it is not word+s.
func Plural(n int, word string, many ...string) string {
	if n != 1 {
		if word += "s"; len(many) > 0 {
			word = many[0]
		}
	}
	return strconv.Itoa(n) + " " + word
}

// HomeUsers are the machine's users with a home-manager home.
func HomeUsers(h core.Host) []core.User {
	var out []core.User
	for _, u := range h.Users {
		if u.Home != nil {
			out = append(out, u)
		}
	}
	return out
}

// Bytes is a size as Nix shows it: "1.5 KiB", with two decimals from GiB on.
func Bytes(n int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	v, i := float64(n), 0
	for math.Abs(v) >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%d B", n)
	case i >= 3:
		return fmt.Sprintf("%.2f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// SignedBytes is a change of size: "+18.4 MiB", "−12.0 KiB".
func SignedBytes(n int64) string {
	switch {
	case n > 0:
		return "+" + Bytes(n)
	case n < 0:
		return "−" + Bytes(-n)
	}
	return Bytes(0)
}

// Ago is how long ago t was: "3 d ago"; "" for no time.
func Ago(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	s := int64(math.Round(now.Sub(t).Seconds()))
	switch {
	case s < 60:
		return "just now"
	case s < 3600:
		return fmt.Sprintf("%d min ago", s/60)
	case s < 86400:
		return fmt.Sprintf("%d h ago", s/3600)
	case s < 86400*60:
		return fmt.Sprintf("%d d ago", s/86400)
	case s < 86400*730:
		return fmt.Sprintf("%d months ago", s/(86400*30))
	}
	return fmt.Sprintf("%d years ago", s/(86400*365))
}

// AgoISO is Ago for a date as git writes it; what cannot be read comes back as it is.
func AgoISO(date string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return date
	}
	return Ago(t, now)
}

// Days are the whole days since a Unix time.
func Days(unix int64, now time.Time) int { return max(0, int((now.Unix()-unix)/86400)) }

// Short is the start of a commit's hash.
func Short(sha string) string { return sha[:min(7, len(sha))] }

// Base and Dir split a path of the repository; Dir is "" at the top.
func Base(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }
func Dir(path string) string  { return path[:max(0, strings.LastIndexByte(path, '/'))] }

// Within says whether path is prefix or inside it.
func Within(path, prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") }

// List is "a, b, c", or "a, b and 3 more".
func List(xs []string) string {
	if len(xs) <= 3 {
		return strings.Join(xs, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(xs[:2], ", "), len(xs)-2)
}

// JSON is a value as compact JSON with sorted keys, which also compares values:
// 22 is 22 whether it came as a json.Number, an int or a float64.
func JSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimSpace(b.String())
}

// Same says whether two option values are equal.
func Same(a, b any) bool { return JSON(a) == JSON(b) }
