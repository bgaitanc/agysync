package i18n

import (
	"fmt"
	"strings"
)

// Locale identifies a supported UI language or automatic OS locale detection.
type Locale string

const (
	LocaleEn   Locale = "en"
	LocaleEs   Locale = "es"
	LocaleAuto Locale = "auto"
)

// SupportedLocales returns the concrete output locales supported by agysync.
func SupportedLocales() []Locale {
	return []Locale{LocaleEn, LocaleEs}
}

// Normalize parses a locale string (e.g. "en", "en_US.UTF-8", "es-MX", "auto") into a supported Locale.
func Normalize(raw string) (Locale, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return "", false
	}
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "_", "-")
	if s == string(LocaleAuto) {
		return LocaleAuto, true
	}
	if s == string(LocaleEn) || strings.HasPrefix(s, "en-") {
		return LocaleEn, true
	}
	if s == string(LocaleEs) || strings.HasPrefix(s, "es-") {
		return LocaleEs, true
	}
	return LocaleEn, false
}

// DetectSystemLocale inspects the OS locale and returns LocaleEs for Spanish or LocaleEn otherwise.
func DetectSystemLocale() Locale {
	raw := detectSystemLocaleRaw()
	if loc, ok := Normalize(raw); ok && loc == LocaleEs {
		return LocaleEs
	}
	return LocaleEn
}

// Resolve determines the effective concrete locale using precedence:
// flagVal > envVal > cfgVal > DetectSystemLocale().
// Only an invalid non-empty flagVal returns an error.
func Resolve(flagVal, envVal, cfgVal string) (Locale, error) {
	if strings.TrimSpace(flagVal) != "" {
		loc, ok := Normalize(flagVal)
		if !ok {
			return LocaleEn, fmt.Errorf("unsupported language %q (supported: en, es, auto)", flagVal)
		}
		if loc == LocaleAuto {
			return DetectSystemLocale(), nil
		}
		return loc, nil
	}
	if strings.TrimSpace(envVal) != "" {
		if loc, ok := Normalize(envVal); ok {
			if loc == LocaleAuto {
				return DetectSystemLocale(), nil
			}
			return loc, nil
		}
	}
	if strings.TrimSpace(cfgVal) != "" {
		if loc, ok := Normalize(cfgVal); ok {
			if loc == LocaleAuto {
				return DetectSystemLocale(), nil
			}
			return loc, nil
		}
	}
	return DetectSystemLocale(), nil
}
