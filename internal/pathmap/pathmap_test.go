package pathmap

import (
	"reflect"
	"testing"
)

func TestRoundTripLinuxWindowsMacOS(t *testing.T) {
	linuxMapper := New(map[string]string{
		"home":        "/home/brian",
		"source":      "/home/brian/Source",
		"linux_stuff": "/home/brian/Linux Stuff",
	}, "linux")

	winMapper := New(map[string]string{
		"home":        `C:\Users\brian`,
		"source":      `C:\Users\brian\Source`,
		"linux_stuff": `C:\Users\brian\Linux Stuff`,
	}, "windows")

	macMapper := New(map[string]string{
		"home":        "/Users/brian",
		"source":      "/Users/brian/Source",
		"linux_stuff": "/Users/brian/Linux Stuff",
	}, "darwin")

	tests := []struct {
		name     string
		linuxURI string
		portable string
		winURI   string
		macURI   string
	}{
		{
			name:     "longest prefix source beats home",
			linuxURI: "file:///home/brian/Source/Antigravity/go-learning",
			portable: "agysync://root/source/Antigravity/go-learning",
			winURI:   "file:///C:/Users/brian/Source/Antigravity/go-learning",
			macURI:   "file:///Users/brian/Source/Antigravity/go-learning",
		},
		{
			name:     "preserves trailing slash and spaces",
			linuxURI: "file:///home/brian/Linux%20Stuff/forticlient/",
			portable: "agysync://root/linux_stuff/forticlient/",
			winURI:   "file:///C:/Users/brian/Linux%20Stuff/forticlient/",
			macURI:   "file:///Users/brian/Linux%20Stuff/forticlient/",
		},
		{
			name:     "exact root match",
			linuxURI: "file:///home/brian/Source",
			portable: "agysync://root/source",
			winURI:   "file:///C:/Users/brian/Source",
			macURI:   "file:///Users/brian/Source",
		},
		{
			name:     "fallback to home root",
			linuxURI: "file:///home/brian/Notes/todo.md",
			portable: "agysync://root/home/Notes/todo.md",
			winURI:   "file:///C:/Users/brian/Notes/todo.md",
			macURI:   "file:///Users/brian/Notes/todo.md",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port, ok := linuxMapper.ToPortable(tc.linuxURI)
			if !ok || port != tc.portable {
				t.Fatalf("ToPortable(%q) = (%q, %v), want (%q, true)", tc.linuxURI, port, ok, tc.portable)
			}

			winOut, ok := winMapper.ToLocal(port)
			if !ok || winOut != tc.winURI {
				t.Fatalf("win ToLocal(%q) = (%q, %v), want (%q, true)", port, winOut, ok, tc.winURI)
			}

			macOut, ok := macMapper.ToLocal(port)
			if !ok || macOut != tc.macURI {
				t.Fatalf("mac ToLocal(%q) = (%q, %v), want (%q, true)", port, macOut, ok, tc.macURI)
			}

			// Round-trip back from Windows c%3A lowercase variant
			portFromWin, ok := winMapper.ToPortable(winOut)
			if !ok || portFromWin != tc.portable {
				t.Fatalf("win ToPortable(%q) = (%q, %v), want (%q, true)", winOut, portFromWin, ok, tc.portable)
			}

			backLinux, ok := linuxMapper.ToLocal(portFromWin)
			if !ok || backLinux != tc.linuxURI {
				t.Fatalf("linux ToLocal(%q) = (%q, %v), want (%q, true)", portFromWin, backLinux, ok, tc.linuxURI)
			}
		})
	}
}

func TestWindowsEncodedColonAndCaseInsensitive(t *testing.T) {
	winMapper := New(map[string]string{
		"source": `C:\Users\Brian\Source`,
	}, "windows")

	port, ok := winMapper.ToPortable("file:///c%3A/users/brian/source/My%20App/")
	if !ok || port != "agysync://root/source/My%20App/" {
		t.Fatalf("ToPortable = (%q, %v)", port, ok)
	}

	back, ok := winMapper.ToLocal(port)
	if !ok || back != "file:///C:/Users/Brian/Source/My%20App/" {
		t.Fatalf("ToLocal = (%q, %v)", back, ok)
	}
}

func TestBoundaryAndUnmapped(t *testing.T) {
	m := New(map[string]string{
		"source": "/home/brian/Source",
	}, "linux")

	// Prefix boundary: /home/brian/Source2 must NOT match /home/brian/Source
	got, ok := m.ToPortable("file:///home/brian/Source2/repo")
	if ok || got != "file:///home/brian/Source2/repo" {
		t.Fatalf("expected unmapped boundary mismatch, got (%q, %v)", got, ok)
	}

	// Unknown root on ToLocal stays unchanged and records unmapped
	loc, ok := m.ToLocal("agysync://root/other/repo")
	if ok || loc != "agysync://root/other/repo" {
		t.Fatalf("expected unmapped root, got (%q, %v)", loc, ok)
	}

	wantUnmapped := []string{"agysync://root/other/repo", "file:///home/brian/Source2/repo"}
	if !reflect.DeepEqual(m.Unmapped(), wantUnmapped) {
		t.Fatalf("Unmapped() = %v, want %v", m.Unmapped(), wantUnmapped)
	}
}

func TestCanonicalFolderKey(t *testing.T) {
	win := New(nil, "windows")
	k1 := win.CanonicalFolderKey("file:///c%3A/Users/Brian/Source/Proj/")
	k2 := win.CanonicalFolderKey("file:///C:/users/brian/source/proj")
	if k1 != k2 || k1 != "c:/users/brian/source/proj" {
		t.Fatalf("CanonicalFolderKey mismatch: %q vs %q", k1, k2)
	}

	lin := New(nil, "linux")
	lk1 := lin.CanonicalFolderKey("file:///home/brian/Source/Proj/")
	lk2 := lin.CanonicalFolderKey("/home/brian/Source/Proj")
	if lk1 != lk2 || lk1 != "/home/brian/Source/Proj" {
		t.Fatalf("linux CanonicalFolderKey mismatch: %q vs %q", lk1, lk2)
	}
}
