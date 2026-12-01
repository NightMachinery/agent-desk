//go:build !go1.27

package desk

import "encoding/json"

// metaScan is the string at top-level key in meta, or "" when it is
// missing or not a string, or meta is not one valid JSON object. Before Go
// 1.27 (encoding/json/jsontext) it decodes the whole of meta.
func metaScan(meta []byte, key string) string {
	m := map[string]any{}
	_ = json.Unmarshal(meta, &m)
	s, _ := m[key].(string)
	return s
}
