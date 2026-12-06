package heur

import (
	"strings"
	"testing"
)

// The cases are the legacy app's (mac/Tests/BridgeCoreTests/HeuristicsTests.swift).

func TestCodesAreFound(t *testing.T) {
	for in, want := range map[string]string{
		"Your verification code is 482913. Do not share it.": "482913",
		"G-731946 is your Google verification code.":         "731946",
		"Use 123 456 to log in":                              "123456",
		"Your one-time passcode: 9041":                       "9041",
		"Security code 123-456 for your account":             "123456",
	} {
		if got := OneTimeCode(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestOrdinaryNumbersAreNotCodes(t *testing.T) {
	for _, in := range []string{
		"Meeting moved to room 2026 at 1500",
		"Your order 88213 has shipped",
		"Sign in to see your $1500 refund",
		"Log in before 2027 to keep your account",
		"Verify your number 5551234567890",
		"Your password was changed at 12:30",
	} {
		if got := OneTimeCode(in); got != "" {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

func TestWebAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/a?b=1": "https://example.com/a?b=1",
		"example.com/page":          "https://example.com/page",
		"  docs.example.org  ":      "https://docs.example.org",
		"file:///etc/passwd":        "",
		"javascript:alert(1)":       "",
		"tel:5550100":               "",
		"just some words":           "",
		"search terms.with dots":    "",
		"":                          "",
	} {
		if got := WebAddress(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func same(app, title, body, papp, ptitle, ptext string) bool {
	return SameNotification(Banner{app, title, body, strings.Join([]string{app, title, body}, ", ")}, papp, ptitle, ptext)
}

func TestSameMessageOnBothDevices(t *testing.T) {
	cases := []struct {
		ok   bool
		args [6]string
	}{
		{true, [6]string{"Discord", "Alex", "Dinner is at eight, bring the good plates", "Discord", "Alex", "Dinner is at eight, bring the good plates"}},
		{true, [6]string{"Signal", "Alex", "This is a rather long message that the banner", "Signal", "Alex", "This is a rather long message that the banner cut off before the end"}},
		{true, [6]string{"Discord", "Alex", "ok", "Discord", "Alex", "ok"}},
		{false, [6]string{"Discord", "Sam", "ok", "WhatsApp", "Alex", "ok"}},
		{false, [6]string{"Discord", "Alex", "See you at nine then", "Discord", "Alex", "See you at ten then"}},
		{false, [6]string{"Discord", "Alex", "", "Discord", "Alex", ""}},
	}
	for _, c := range cases {
		a := c.args
		if got := same(a[0], a[1], a[2], a[3], a[4], a[5]); got != c.ok {
			t.Errorf("%v: %v", a, got)
		}
	}
}

func TestBannerWithoutLabelledParts(t *testing.T) {
	if !SameNotification(Banner{"Messages", "", "", "Messages, Alex, Tea at four on Tuesday then"}, "Messages", "Alex", "Tea at four on Tuesday then") {
		t.Error("unlabelled banner not matched")
	}
	if SameNotification(Banner{"Messages", "", "", "Messages, Alex, Something else entirely here"}, "Messages", "Alex", "Tea at four on Tuesday then") {
		t.Error("different text matched")
	}
}

func TestSameSong(t *testing.T) {
	if !SameSong("Stay (feat. X)", "Stay") || !SameSong("Home - Remastered 2011", "Home") || SameSong("Home", "Away") || SameSong("", "") {
		t.Error("song matching")
	}
}
