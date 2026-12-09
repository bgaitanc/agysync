package i18n

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var fmtVerbRe = regexp.MustCompile(`%%|%[#0\- +]*[0-9*]*(?:\.[0-9*]*)?[vTtbcdoqxXUeEfFgGspw]`)

func extractFormatVerbs(s string) []string {
	matches := fmtVerbRe.FindAllString(s, -1)
	var verbs []string
	for _, m := range matches {
		if m == "%%" {
			continue
		}
		verbs = append(verbs, m)
	}
	return verbs
}

func TestCatalogParity(t *testing.T) {
	if len(catalogEn) != len(catalogEs) {
		t.Fatalf("catalog size mismatch: en=%d, es=%d", len(catalogEn), len(catalogEs))
	}

	for k, enVal := range catalogEn {
		if strings.TrimSpace(enVal) == "" {
			t.Errorf("empty English message for key %q", k)
		}
		esVal, ok := catalogEs[k]
		if !ok {
			t.Errorf("key %q missing from Spanish catalog", k)
			continue
		}
		if strings.TrimSpace(esVal) == "" {
			t.Errorf("empty Spanish message for key %q", k)
		}
		enVerbs := extractFormatVerbs(enVal)
		esVerbs := extractFormatVerbs(esVal)
		if !slices.Equal(enVerbs, esVerbs) {
			t.Errorf("format verbs mismatch for key %q: en=%v es=%v", k, enVerbs, esVerbs)
		}
	}

	for k := range catalogEs {
		if _, ok := catalogEn[k]; !ok {
			t.Errorf("extra key %q in Spanish catalog missing from English catalog", k)
		}
	}
}

func TestNormalizeAndResolve(t *testing.T) {
	cases := []struct {
		in   string
		want Locale
		ok   bool
	}{
		{"en", LocaleEn, true},
		{"EN-us", LocaleEn, true},
		{"en_GB.UTF-8", LocaleEn, true},
		{"es", LocaleEs, true},
		{"es-MX", LocaleEs, true},
		{"es_ES.UTF-8@euro", LocaleEs, true},
		{"auto", LocaleAuto, true},
		{"AUTO", LocaleAuto, true},
		{"", "", false},
		{"fr", LocaleEn, false},
		{"pt-BR", LocaleEn, false},
	}
	for _, tc := range cases {
		got, ok := Normalize(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("Normalize(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	// Clear POSIX locale env vars so auto detection is deterministic in test.
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		t.Setenv(env, "")
	}
	t.Setenv("LANG", "es_MX.UTF-8")

	if got := DetectSystemLocale(); got != LocaleEs {
		t.Fatalf("DetectSystemLocale with LANG=es_MX.UTF-8 = %q, want es", got)
	}

	t.Setenv("LC_ALL", "en_US.UTF-8")
	if got := DetectSystemLocale(); got != LocaleEn {
		t.Fatalf("DetectSystemLocale with LC_ALL=en_US.UTF-8 = %q, want en", got)
	}

	// Precedence: flag > env > cfg > auto
	loc, err := Resolve("es", "en", "en")
	if err != nil || loc != LocaleEs {
		t.Fatalf("Resolve(es, en, en) = (%q, %v), want (es, nil)", loc, err)
	}
	loc, err = Resolve("", "es", "en")
	if err != nil || loc != LocaleEs {
		t.Fatalf("Resolve('', es, en) = (%q, %v), want (es, nil)", loc, err)
	}
	loc, err = Resolve("", "", "es")
	if err != nil || loc != LocaleEs {
		t.Fatalf("Resolve('', '', es) = (%q, %v), want (es, nil)", loc, err)
	}
	loc, err = Resolve("auto", "es", "es")
	if err != nil || loc != LocaleEn {
		t.Fatalf("Resolve(auto, es, es) with LC_ALL=en_US.UTF-8 = (%q, %v), want (en, nil)", loc, err)
	}

	// Invalid flag returns error; invalid env/cfg fall back cleanly.
	if _, err := Resolve("fr", "", ""); err == nil {
		t.Fatalf("expected error for unsupported --lang fr")
	}
	loc, err = Resolve("", "fr", "es")
	if err != nil || loc != LocaleEs {
		t.Fatalf("invalid env should fall back to cfg 'es', got (%q, %v)", loc, err)
	}
}
