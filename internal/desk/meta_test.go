package desk

import (
	"encoding/json"
	"testing"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// MetaString answers exactly as decoding the whole of meta would, also when
// it skips the decoding.
var metaSeeds = []string{
	``, `null`, `{}`, `[]`, `"asked"`, `{"asked":"why?"}`, `{"asked":""}`, `{"asked":3}`,
	`{"askedx":"no"}`, `{"xasked":"no"}`, `{"note":"asked"}`, `{"note":"the \"asked\" key"}`,
	`{"\u0061sked":"escaped"}`, `{"a":{"asked":"nested"}}`, `{"asked":"one","asked":"two"}`,
	`{"asked":"broken"`, `{"auto":"task-filed","key":"k1"}`, `{"key":"a\u00e9"}`,
	`{"keys":["key"]}`, `asked`, `{"asked":"x"}trailing`, "{\"asked\":\"bad \xff utf8\"}",
	` {"a":[1,{"asked":"in"}],"asked" : "out" } `, `{"asked":"\ud800"}`, `{"asked":"a\"b"}`,
}

func TestMetaStringMatchesFullDecode(t *testing.T) {
	for _, m := range metaSeeds {
		for _, key := range []string{"asked", "auto", "key"} {
			e := store.Event{Meta: json.RawMessage(m)}
			want, _ := Meta(e)[key].(string)
			if got := MetaString(e, key); got != want {
				t.Errorf("MetaString(%s, %q) = %q, full decode gives %q", m, key, got, want)
			}
		}
	}
}

func FuzzMetaString(f *testing.F) {
	for _, m := range metaSeeds {
		f.Add(m, "asked")
	}
	f.Fuzz(func(t *testing.T, m, key string) {
		e := store.Event{Meta: json.RawMessage(m)}
		want, _ := Meta(e)[key].(string)
		if got := MetaString(e, key); got != want {
			t.Errorf("MetaString(%q, %q) = %q, full decode gives %q", m, key, got, want)
		}
	})
}
