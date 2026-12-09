package manpages

import _ "embed"

// EN holds the embedded English agysync(1) manual page in roff format.
//
//go:embed man1/agysync.1
var EN string

// ES holds the embedded Spanish agysync(1) manual page in roff format.
//
//go:embed es/man1/agysync.1
var ES string

// ForLocale returns the manual page corresponding to locale ("es" or "en").
func ForLocale(locale string) string {
	if locale == "es" {
		return ES
	}
	return EN
}
