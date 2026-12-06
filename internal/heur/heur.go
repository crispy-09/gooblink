// Package heur holds the guesses GoobLink makes about text: is this a login code, is this a web address, do two
// notifications say the same thing. A port of the legacy app's BridgeCore/Heuristics.swift, with its tests.
package heur

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var codeWords = []string{"code", "otp", "passcode", "password", "verification", "verify", "2fa", "pin", "security",
	"one-time", "one time", "login", "log in", "sign in", "sign-in", "authenticat", "confirm"}

// RE2 has no look-around: the boundaries the Swift pattern checks with look-behind and look-ahead are checked by hand.
var codePattern = regexp.MustCompile(`(?:[A-Za-z]-)?(\d{3}[ -]\d{3}|\d{4,8})`)

func isWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// OneTimeCode is the login code in a message, if it reads like one: a run of 4–8 digits in a text that talks
// about a code. "" when there is none.
func OneTimeCode(text string) string {
	low := strings.ToLower(text)
	talks := false
	for _, w := range codeWords {
		if strings.Contains(low, w) {
			talks = true
			break
		}
	}
	if !talks {
		return ""
	}
	for start := 0; start < len(text); {
		loc := codePattern.FindStringSubmatchIndex(text[start:])
		if loc == nil {
			return ""
		}
		ms, me, gs, ge := loc[0]+start, loc[1]+start, loc[2]+start, loc[3]+start
		ok := true
		if ms > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:ms])
			if isWord(r) || strings.ContainsRune("$€£.,:/-", r) {
				ok = false
			}
		}
		if ok && me < len(text) {
			r, n := utf8.DecodeRuneInString(text[me:])
			if isWord(r) || strings.ContainsRune("%/-", r) {
				ok = false
			} else if strings.ContainsRune(".,:", r) && me+n < len(text) {
				if r2, _ := utf8.DecodeRuneInString(text[me+n:]); unicode.IsDigit(r2) {
					ok = false
				}
			}
		}
		if ok {
			code := strings.Map(func(r rune) rune {
				if unicode.IsDigit(r) {
					return r
				}
				return -1
			}, text[gs:ge])
			// Years read like codes: "in 2026" isn't one.
			if y, err := strconv.Atoi(code); err == nil && len(code) == 4 && y >= 1990 && y <= 2099 && !strings.Contains(low, "code") {
				ok = false
			}
			if ok {
				return code
			}
		}
		_, n := utf8.DecodeRuneInString(text[ms:])
		start = ms + n
	}
	return ""
}

var bareAddress = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+(:\d+)?(/.*)?$`)

// WebAddress is an http or https address from s ("example.com/page" gets https), or "".
func WebAddress(s string) string {
	t := strings.TrimSpace(s)
	if t == "" || strings.ContainsAny(t, " \t\n") || len(t) >= 2000 {
		return ""
	}
	if u, err := url.Parse(t); err == nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Host != "" {
		return u.String()
	}
	if !strings.Contains(t, "://") && bareAddress.MatchString(t) {
		if u, err := url.Parse("https://" + t); err == nil {
			return u.String()
		}
	}
	return ""
}

// Norm keeps only letters and digits, lower-cased.
func Norm(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Banner is a notification another app shows on this computer.
type Banner struct{ App, Title, Body, All string }

// SameNotification reports whether a banner says what the phone's notification says: the same text, and for
// short texts the same sender too.
func SameNotification(b Banner, app, title, text string) bool {
	want := Norm(text)
	if want == "" {
		return false
	}
	n := func(s string) int { return utf8.RuneCountInString(s) }
	// The banner's parts aren't always labelled; its description always ends with the text.
	whole := Norm(b.All)
	if Norm(b.Body) == "" {
		if !strings.HasSuffix(whole, want) {
			return false
		}
		if n(want) >= 16 {
			return true
		}
		rest := strings.TrimSuffix(whole, want)
		for _, x := range []string{Norm(title), Norm(app)} {
			if x != "" && strings.Contains(rest, x) {
				return true
			}
		}
		return false
	}
	have := Norm(b.Body)
	long := min(n(want), n(have)) >= 16
	// Either side may have cut a long text short.
	if !(want == have || (long && (strings.HasPrefix(want, have) || strings.HasPrefix(have, want)))) {
		return false
	}
	if long {
		return true
	}
	for _, x := range []string{Norm(title), Norm(app)} {
		if x == "" {
			continue
		}
		for _, y := range []string{Norm(b.Title), Norm(b.App)} {
			if y != "" && (strings.Contains(y, x) || strings.Contains(x, y)) {
				return true
			}
		}
	}
	return false
}

var bracketed = regexp.MustCompile(`\(.*?\)|\[.*?\]`)

// SameSong reports whether two titles name the same song, without what players add ("Stay (feat. X)",
// "Home - Remastered").
func SameSong(a, b string) bool {
	core := func(s string) string {
		s = bracketed.ReplaceAllString(s, " ")
		s, _, _ = strings.Cut(s, " - ")
		return Norm(s)
	}
	x, y := Norm(a), Norm(b)
	if x == "" || y == "" {
		return false
	}
	if x == y || (min(len(x), len(y)) >= 5 && (strings.Contains(x, y) || strings.Contains(y, x))) {
		return true
	}
	return core(a) != "" && core(a) == core(b)
}
