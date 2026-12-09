package response

import (
"encoding/json"
"net/http"
"reflect"
)

type envelope map[string]any

func Success(w http.ResponseWriter, status int, data any) {
writeJSON(w, status, envelope{
"success": true,
"data":    normalizeNilSlice(data),
})
}

// normalizeNilSlice encodes a nil slice as `[]` instead of `null`.
func normalizeNilSlice(data any) any {
	if data == nil {
		return data
	}
	v := reflect.ValueOf(data)
	if v.Kind() == reflect.Slice && v.IsNil() {
		return reflect.MakeSlice(v.Type(), 0, 0).Interface()
	}
	return data
}

// JSON writes payload as is, for callers that cannot take the envelope.
func JSON(w http.ResponseWriter, status int, payload any) {
	writeJSON(w, status, payload)
}

func Error(w http.ResponseWriter, status int, message string) {
writeJSON(w, status, envelope{
"success": false,
"message": message,
})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
w.Header().Set("Content-Type", "application/json")
w.WriteHeader(status)
if err := json.NewEncoder(w).Encode(payload); err != nil {
http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}
}

// ErrorData writes an error envelope that also carries structured data
// (for example remaining_attempts or locked_until).
func ErrorData(w http.ResponseWriter, status int, message string, data any) {
	writeJSON(w, status, envelope{
		"success": false,
		"message": message,
		"data":    data,
	})
}
