package domain

import (
	"encoding/json"
	"testing"
)

func TestVariantOptionKeepsThePricedFlagAndOldRowsStayUnflagged(t *testing.T) {
	var opts []VariantOption
	if err := json.Unmarshal([]byte(`[{"key":"khung","label":"Khung","values":["a"],"priced":true},{"key":"chat_lieu","label":"Chất liệu","values":["b"]}]`), &opts); err != nil {
		t.Fatal(err)
	}
	if opts[0].Priced == nil || !*opts[0].Priced || opts[1].Priced != nil {
		t.Fatalf("%+v", opts)
	}
	out, _ := json.Marshal(opts)
	if string(out) != `[{"key":"khung","label":"Khung","values":["a"],"priced":true},{"key":"chat_lieu","label":"Chất liệu","values":["b"]}]` {
		t.Fatalf("%s", out)
	}
}
