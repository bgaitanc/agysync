package protofix

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bgaitanc/agysync/internal/pathmap"
	"google.golang.org/protobuf/encoding/protowire"
)

func appendStringField(b []byte, num protowire.Number, s string) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, []byte(s))
}

func appendBytesField(b []byte, num protowire.Number, v []byte) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, v)
}

func buildTrajectoryMetadataBlob(uri, trajUUID, convUUID, projID string) []byte {
	var sub1 []byte
	sub1 = appendStringField(sub1, 1, uri)

	var out []byte
	out = appendBytesField(out, 1, sub1)
	out = appendStringField(out, 3, trajUUID)
	out = appendStringField(out, 6, convUUID)
	out = appendStringField(out, 7, uri)
	out = appendStringField(out, 18, projID)
	// Add scalar varint and opaque bytes to verify lossless preservation.
	out = protowire.AppendTag(out, 21, protowire.VarintType)
	out = protowire.AppendVarint(out, 987654321)
	out = appendBytesField(out, 22, []byte{0x00, 0x01, 0xff, 0xfe, 0x10})
	return out
}

func buildRawSummary(convUUID, uri, trajUUID, projID string) []byte {
	var sub9 []byte
	sub9 = appendStringField(sub9, 1, uri)

	trajBlob := buildTrajectoryMetadataBlob(uri, trajUUID, convUUID, projID)

	var out []byte
	out = appendStringField(out, 4, "db07a813-36ab-49c5-ae5b-8e92719920bb")
	out = appendBytesField(out, 9, sub9)
	out = appendBytesField(out, 17, trajBlob)
	out = protowire.AppendTag(out, 25, protowire.Fixed64Type)
	out = protowire.AppendFixed64(out, 0x1122334455667788)
	return out
}

func collectStrings(t *testing.T, data []byte) []string {
	t.Helper()
	var res []string
	rest := data
	for len(rest) > 0 {
		_, typ, n := protowire.ConsumeField(rest)
		if n < 0 {
			t.Fatalf("ConsumeField error: %v", protowire.ParseError(n))
		}
		raw := rest[:n]
		rest = rest[n:]
		if typ != protowire.BytesType {
			continue
		}
		_, _, tagLen := protowire.ConsumeTag(raw)
		val, _ := protowire.ConsumeBytes(raw[tagLen:])
		if isPrintableUTF8(val) && (strings.Contains(string(val), "file://") || strings.Contains(string(val), "agysync://") || strings.Contains(string(val), "-")) {
			res = append(res, string(val))
			continue
		}
		if ValidateWireFormat(val) == nil && len(val) > 0 {
			res = append(res, collectStrings(t, val)...)
		}
	}
	return res
}

func TestRewriteRawSummaryLinuxToWindowsAcrossVarintBoundary(t *testing.T) {
	// Long project path (> 127 bytes once expanded on Windows) tests 2-byte varint length prefixes.
	longSuffix := strings.Repeat("nested-folder-name-", 7) + "go-learning"
	linuxURI := "file:///home/brian/Source/Antigravity/" + longSuffix
	linuxProjID := "633f767d-fbec-4674-9069-ff9cafbb397f"
	winProjID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

	rawLinux := buildRawSummary(
		"ae819545-d4c7-4dc9-ac94-cb3798d9a0a4",
		linuxURI,
		"7f88f0d6-3f36-4eaf-9c0b-1af9a87b7075",
		linuxProjID,
	)

	linuxMapper := pathmap.New(map[string]string{"source": "/home/brian/Source"}, "linux")
	winMapper := pathmap.New(map[string]string{"source": `C:\Users\BrianDeveloper\Source`}, "windows")

	portable, changed, err := RewriteBlob(rawLinux, MakeTransform(linuxMapper, false, nil))
	if err != nil {
		t.Fatalf("ToPortable RewriteBlob error: %v", err)
	}
	if !changed {
		t.Fatalf("expected ToPortable to modify blob")
	}

	gotPortStrings := collectStrings(t, portable)
	wantPortURI := "agysync://root/source/Antigravity/" + longSuffix
	for _, want := range []string{wantPortURI, linuxProjID, "ae819545-d4c7-4dc9-ac94-cb3798d9a0a4"} {
		if !containsString(gotPortStrings, want) {
			t.Fatalf("portable blob missing %q in %v", want, gotPortStrings)
		}
	}

	remap := map[string]string{linuxProjID: winProjID}
	rawWin, changed, err := RewriteBlob(portable, MakeTransform(winMapper, true, remap))
	if err != nil {
		t.Fatalf("ToLocal RewriteBlob error: %v", err)
	}
	if !changed {
		t.Fatalf("expected ToLocal to modify blob")
	}

	wantWinURI := "file:///C:/Users/BrianDeveloper/Source/Antigravity/" + longSuffix
	gotWinStrings := collectStrings(t, rawWin)
	for _, want := range []string{wantWinURI, winProjID, "ae819545-d4c7-4dc9-ac94-cb3798d9a0a4", "7f88f0d6-3f36-4eaf-9c0b-1af9a87b7075"} {
		if !containsString(gotWinStrings, want) {
			t.Fatalf("windows blob missing %q in %v", want, gotWinStrings)
		}
	}
	if containsString(gotWinStrings, linuxURI) || containsString(gotWinStrings, linuxProjID) {
		t.Fatalf("windows blob still contains linux values: %v", gotWinStrings)
	}

	// Verify opaque bytes and scalar fields survived intact inside rawWin.
	if !bytes.Contains(rawWin, []byte{0x00, 0x01, 0xff, 0xfe, 0x10}) {
		t.Fatalf("opaque binary bytes were corrupted")
	}
}

func TestRewriteUnchangedReturnsOriginalSlice(t *testing.T) {
	blob := buildTrajectoryMetadataBlob("file:///opt/unrelated/repo", "traj-1", "conv-1", "proj-1")
	m := pathmap.New(map[string]string{"source": "/home/brian/Source"}, "linux")

	out, changed, err := RewriteBlob(blob, MakeTransform(m, false, nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if changed {
		t.Fatalf("expected changed=false")
	}
	if !bytes.Equal(out, blob) {
		t.Fatalf("expected exact same bytes")
	}
}

func TestValidateWireFormatRejectsCorruptData(t *testing.T) {
	if err := ValidateWireFormat([]byte{0x0a, 0x7f, 0x01}); err == nil {
		t.Fatalf("expected parse error for truncated length-delimited field")
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
