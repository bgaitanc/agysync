//go:build !windows

package i18n

import (
	"os"
	"strings"
)

func detectSystemLocaleRaw() string {
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		val := strings.TrimSpace(os.Getenv(env))
		if val == "" {
			continue
		}
		if env == "LANGUAGE" {
			for _, part := range strings.Split(val, ":") {
				part = strings.TrimSpace(part)
				if part != "" && !isNeutralPOSIXLocale(part) {
					return part
				}
			}
			continue
		}
		if !isNeutralPOSIXLocale(val) {
			return val
		}
	}
	return ""
}

func isNeutralPOSIXLocale(v string) bool {
	u := strings.ToUpper(strings.TrimSpace(v))
	return u == "C" || u == "POSIX" || strings.HasPrefix(u, "C.")
}
