package usecase

import (
	"sort"
	"strings"
)

// payloadShape lists the key paths of a JSON payload with no values, so the
// real webhook layout can be read from the logs without any lead data in them.
// Arrays are collapsed to "[]"; the list is capped.
func payloadShape(body []byte) string {
	root, ok := decodeObject(body)
	if !ok {
		return "not-json-object"
	}
	seen := map[string]bool{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, child := range t {
				// Answer questions are free text: keep only their position.
				path := prefix + "." + k
				if strings.HasSuffix(prefix, "lead_data") {
					path = prefix + ".*"
				}
				seen[path] = true
				walk(path, child)
			}
		case []any:
			p := prefix + "[]"
			seen[p] = true
			for _, child := range t {
				walk(p, child)
			}
		}
	}
	walk("", root)
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, strings.TrimPrefix(p, "."))
	}
	sort.Strings(paths)
	if len(paths) > 40 {
		paths = paths[:40]
	}
	return strings.Join(paths, ",")
}
