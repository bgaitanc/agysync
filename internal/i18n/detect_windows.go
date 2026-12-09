//go:build windows

package i18n

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultLocaleName = kernel32DLL.NewProc("GetUserDefaultLocaleName")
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

	var buf [85]uint16
	r1, _, _ := procGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if r1 > 0 {
		return windows.UTF16ToString(buf[:])
	}
	return ""
}

func isNeutralPOSIXLocale(v string) bool {
	u := strings.ToUpper(strings.TrimSpace(v))
	return u == "C" || u == "POSIX" || strings.HasPrefix(u, "C.")
}
