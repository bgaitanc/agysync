package protofix

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/bgaitanc/agysync/internal/pathmap"
	"google.golang.org/protobuf/encoding/protowire"
)

const maxProtoDepth = 12

// TransformFunc maps a UTF-8 string value found inside a protobuf BytesType field.
// It should return (newVal, true) when the string should be rewritten, or ("", false) to leave it unchanged.
type TransformFunc func(string) (string, bool)

// ValidateWireFormat verifies that data parses cleanly as a protobuf wire-format message.
func ValidateWireFormat(data []byte) error {
	rest := data
	for len(rest) > 0 {
		num, _, n := protowire.ConsumeField(rest)
		if n < 0 {
			return protowire.ParseError(n)
		}
		if num <= 0 {
			return fmt.Errorf("invalid protobuf field number: %d", num)
		}
		rest = rest[n:]
	}
	return nil
}

// RewriteBlob recursively walks protobuf wire-format bytes, applying transform to any printable UTF-8
// string fields that transform accepts, recalculating varint length prefixes, and validating the output.
// If no fields changed, the original data slice is returned with changed=false.
func RewriteBlob(data []byte, transform TransformFunc) ([]byte, bool, error) {
	if len(data) == 0 || transform == nil {
		return data, false, nil
	}
	out, changed, err := rewriteMessage(data, transform, 0)
	if err != nil {
		return nil, false, err
	}
	if !changed {
		return data, false, nil
	}
	if err := ValidateWireFormat(out); err != nil {
		return nil, false, fmt.Errorf("post-rewrite wire validation failed: %w", err)
	}
	return out, true, nil
}

func rewriteMessage(data []byte, transform TransformFunc, depth int) ([]byte, bool, error) {
	var out []byte
	changed := false
	rest := data

	for len(rest) > 0 {
		num, typ, fieldLen := protowire.ConsumeField(rest)
		if fieldLen < 0 {
			return nil, false, protowire.ParseError(fieldLen)
		}
		if num <= 0 {
			return nil, false, errors.New("invalid protobuf field number")
		}
		rawField := rest[:fieldLen]
		rest = rest[fieldLen:]

		if typ == protowire.BytesType {
			_, _, tagLen := protowire.ConsumeTag(rawField)
			if tagLen < 0 {
				return nil, false, protowire.ParseError(tagLen)
			}
			val, valLen := protowire.ConsumeBytes(rawField[tagLen:])
			if valLen < 0 {
				return nil, false, protowire.ParseError(valLen)
			}

			if isPrintableUTF8(val) {
				if newStr, ok := transform(string(val)); ok {
					out = ensurePrefix(out, data, len(data)-len(rest)-fieldLen, changed)
					changed = true
					out = protowire.AppendTag(out, num, protowire.BytesType)
					out = protowire.AppendBytes(out, []byte(newStr))
					continue
				}
			}

			if depth < maxProtoDepth && len(val) > 0 {
				subOut, subChanged, err := rewriteMessage(val, transform, depth+1)
				if err == nil && subChanged {
					out = ensurePrefix(out, data, len(data)-len(rest)-fieldLen, changed)
					changed = true
					out = protowire.AppendTag(out, num, protowire.BytesType)
					out = protowire.AppendBytes(out, subOut)
					continue
				}
			}
		}

		if changed {
			out = append(out, rawField...)
		}
	}

	if !changed {
		return data, false, nil
	}
	return out, true, nil
}

func ensurePrefix(out, orig []byte, prefixLen int, alreadyChanged bool) []byte {
	if alreadyChanged {
		return out
	}
	buf := make([]byte, prefixLen, len(orig)+64)
	copy(buf, orig[:prefixLen])
	return buf
}

func isPrintableUTF8(b []byte) bool {
	if len(b) == 0 || !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}

// MakeTransform builds a TransformFunc that translates URIs (to portable or to local)
// and optionally remaps exact project IDs.
func MakeTransform(mapper *pathmap.Mapper, toLocal bool, projectIDRemap map[string]string) TransformFunc {
	return func(s string) (string, bool) {
		if len(projectIDRemap) > 0 {
			if mapped, ok := projectIDRemap[s]; ok && mapped != "" && mapped != s {
				return mapped, true
			}
		}
		if mapper == nil {
			return "", false
		}
		if toLocal {
			if strings.HasPrefix(s, "agysync://root/") {
				return mapper.ToLocal(s)
			}
			return "", false
		}
		if strings.HasPrefix(s, "file://") {
			return mapper.ToPortable(s)
		}
		return "", false
	}
}
