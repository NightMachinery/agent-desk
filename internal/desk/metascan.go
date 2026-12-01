//go:build go1.27

package desk

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"io"
	"sync"
)

// metaScanner reads meta as encoding/json's Unmarshal into a map does:
// duplicate names allowed (the last counts) and invalid UTF-8 replaced.
type metaScanner struct {
	r   bytes.Reader
	dec *jsontext.Decoder
}

var metaScanners = sync.Pool{New: func() any {
	m := &metaScanner{}
	m.dec = jsontext.NewDecoder(&m.r)
	return m
}}

// metaScan is the string at top-level key in meta, or "" when it is
// missing or not a string, or meta is not one valid JSON object.
func metaScan(meta []byte, key string) string {
	m := metaScanners.Get().(*metaScanner)
	defer metaScanners.Put(m)
	m.r.Reset(meta)
	m.dec.Reset(&m.r, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	if t, err := m.dec.ReadToken(); err != nil || t.Kind() != '{' {
		return ""
	}
	found := ""
	for m.dec.PeekKind() != '}' {
		name, err := m.dec.ReadToken()
		if err != nil {
			return ""
		}
		if name.String() != key {
			if m.dec.SkipValue() != nil {
				return ""
			}
			continue
		}
		v, err := m.dec.ReadValue()
		if err != nil {
			return ""
		}
		found = ""
		if v.Kind() == '"' {
			var s string
			if json.Unmarshal(v, &s) != nil {
				return ""
			}
			found = s
		}
	}
	if _, err := m.dec.ReadToken(); err != nil { // the closing brace
		return ""
	}
	if _, err := m.dec.ReadToken(); err != io.EOF { // nothing after it
		return ""
	}
	return found
}
