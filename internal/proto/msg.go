package proto

import (
	"encoding/json"
	"errors"
	"math"
)

// Msg is one DATA message: a JSON object whose "t" is its type. Times and positions are milliseconds, "d" is base64.
type Msg map[string]any

// M makes a message of type t with fields given as key, value pairs.
func M(t string, kv ...any) Msg {
	m := Msg{"t": t}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

// ParseMsg reads one message; anything but a JSON object is an error.
func ParseMsg(b []byte) (Msg, error) {
	var m Msg
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("not an object")
	}
	return m, nil
}

// Encode is the message's JSON.
func (m Msg) Encode() ([]byte, error) { return json.Marshal(m) }

// T is the message type.
func (m Msg) T() string { return m.Str("t") }

// Str is a string field, or "".
func (m Msg) Str(k string) string { s, _ := m[k].(string); return s }

// Has reports whether the field is present.
func (m Msg) Has(k string) bool { _, ok := m[k]; return ok }

// Bool is a boolean field, or def when missing or another type.
func (m Msg) Bool(k string, def bool) bool {
	if b, ok := m[k].(bool); ok {
		return b
	}
	return def
}

// Int is a whole-number field, or def. Fractions are cut toward zero; NaN and infinities give def.
func (m Msg) Int(k string, def int64) int64 {
	switch v := m[k].(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1<<62 {
			return def
		}
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case int32:
		return int64(v)
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
	}
	return def
}

// Float is a number field, or def.
func (m Msg) Float(k string, def float64) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return def
}

// List is an array field of objects (other elements are skipped).
func (m Msg) List(k string) []Msg {
	a, _ := m[k].([]any)
	out := make([]Msg, 0, len(a))
	for _, e := range a {
		switch o := e.(type) {
		case map[string]any:
			out = append(out, Msg(o))
		case Msg:
			out = append(out, o)
		}
	}
	return out
}

// Strings is an array field of strings (other elements are skipped).
func (m Msg) Strings(k string) []string {
	a, _ := m[k].([]any)
	out := make([]string, 0, len(a))
	for _, e := range a {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
