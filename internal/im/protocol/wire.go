package protocol

import "google.golang.org/protobuf/encoding/protowire"

// Thin protowire helpers shared across sparse protocol extensions where full
// schema generation is unnecessary or server fields are partially documented.

func appendWireBytes(dst []byte, field protowire.Number, payload []byte) []byte {
	dst = protowire.AppendTag(dst, field, protowire.BytesType)
	return protowire.AppendBytes(dst, payload)
}

func appendWireString(dst []byte, field protowire.Number, s string) []byte {
	dst = protowire.AppendTag(dst, field, protowire.BytesType)
	return protowire.AppendString(dst, s)
}

func appendWireVarint(dst []byte, field protowire.Number, v uint64) []byte {
	dst = protowire.AppendTag(dst, field, protowire.VarintType)
	return protowire.AppendVarint(dst, v)
}

// walkWireFields iterates over all top-level protobuf fields in raw, passing
// each field number, wire type, and exact encoded value slice to fn. Unknown
// or malformed trailing bytes stop iteration safely without panicking.
func walkWireFields(raw []byte, fn func(num protowire.Number, typ protowire.Type, val []byte) bool) bool {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return false
		}
		b = b[n:]
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return false
		}
		if !fn(num, typ, b[:m]) {
			return true
		}
		b = b[m:]
	}
	return true
}
