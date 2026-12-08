package jx

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

var docs = []string{
	`{"a":1,"b":[true,false,null,"xé\n\t\"\\\/"],"c":{"z":1.5,"y":-2e-9,"x":1e21,"w":123456789012,"v":0.000001}}`,
	`[]`, `{}`, `[{"k":"<a&b>"},{" ":"😀","bad":"\udc00"}]`, `"just a string"`, `  -0.0  `,
	`{"entity_id":"weather.home","state":"sunny","attributes":{"temperature":21.4,"friendly_name":"Home","forecast":[]}}`,
	`{"nested":{"deep":[[1,2],[3,[4,{"five":5}]]]},"ctl":"\u0001\u001f\b\f"}`,
}

// Decoding gives what encoding/json gives into an any; writing gives its bytes, compact, indented, with and without
// its HTML escaping.
func TestTheSameAsEncodingJSON(t *testing.T) {
	for _, d := range docs {
		var want any
		if err := json.Unmarshal([]byte(d), &want); err != nil {
			t.Fatal(d, err)
		}
		got, err := Decode([]byte(d))
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %#v, want %#v", d, got, want)
		}
		wb, _ := json.Marshal(want)
		if gb := Marshal(got); !bytes.Equal(gb, wb) {
			t.Fatalf("marshal\n got %s\nwant %s", gb, wb)
		}
		var buf bytes.Buffer
		e := json.NewEncoder(&buf)
		e.SetEscapeHTML(false)
		e.Encode(want)
		if gb := Text(got); !bytes.Equal(append(gb, '\n'), buf.Bytes()) {
			t.Fatalf("text\n got %s\nwant %s", gb, buf.Bytes())
		}
		wi, _ := json.MarshalIndent(want, "", " ")
		if gi := Indent(nil, Marshal(got), "", " "); !bytes.Equal(gi, wi) {
			t.Fatalf("indent\n got %s\nwant %s", gi, wi)
		}
	}
	for _, bad := range []string{``, `{`, `{"a"}`, `[1,]`, `tru`, `"x`, `1 2`, `{"a":1,}`, `01x`} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("%q decoded", bad)
		}
	}
}

func TestStringsAndMaps(t *testing.T) {
	v := map[string]any{"s": []string{"a", "b"}, "n": nil, "m": map[string]string{"b": "2", "a": "1"}, "f": []float64{8, 10.5}}
	wb, _ := json.Marshal(v)
	if gb := Marshal(v); !bytes.Equal(gb, wb) {
		t.Fatalf("got %s want %s", gb, wb)
	}
	var nl []string
	if string(Marshal(nl)) != "null" || string(Marshal([]string{})) != "[]" {
		t.Fatal("nil and empty lists")
	}
}

func TestField(t *testing.T) {
	doc := []byte(`{"type":"event","id":2,"event":{"data":{"old_state":{"x":"}"},"new_state":{"entity_id":"fan.a","state":"on","attributes":{"q":"\"]"}}}}}`)
	if v, ok := Field(doc, "event", "data", "new_state"); !ok || string(v) != `{"entity_id":"fan.a","state":"on","attributes":{"q":"\"]"}}` {
		t.Fatalf("%s %v", v, ok)
	}
	if v, ok := Field(doc, "id"); !ok || string(v) != "2" {
		t.Fatalf("%s", v)
	}
	if _, ok := Field(doc, "event", "nothing"); ok {
		t.Fatal("a missing key")
	}
	if v, ok := Field([]byte(`{"a" : null }`), "a"); !ok || string(v) != "null" {
		t.Fatalf("%q", v)
	}
}

// Compact is encoding/json's: a RawMessage marshalled.
func TestCompact(t *testing.T) {
	for _, doc := range []string{"{\n  \"a\": [1, 2, {\"b\": \"x <y> & \\\"   z\"}],\n  \"c\": null\n}\n", "[ ]", ` "s p" `} {
		want, err := json.Marshal(json.RawMessage(doc))
		if err != nil {
			t.Fatal(err)
		}
		if got := Compact(nil, []byte(doc), true); string(got) != string(want) {
			t.Errorf("%q: %s, want %s", doc, got, want)
		}
		var b bytes.Buffer
		json.Compact(&b, []byte(doc))
		if got := Compact(nil, []byte(doc), false); string(got) != b.String() {
			t.Errorf("%q without html: %s, want %s", doc, got, b.String())
		}
	}
}
