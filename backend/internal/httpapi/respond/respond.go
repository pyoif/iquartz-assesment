package respond

import (
	"encoding/json"
	"net/http"
)

func Error(w http.ResponseWriter, status int, code string, ctx map[string]any) {
	body := make(map[string]any, len(ctx)+1)
	for key, value := range ctx {
		body[key] = value
	}
	body["code"] = code
	writeJSON(w, status, map[string]any{"error": body})
}

func List(w http.ResponseWriter, page, limit, total int, data any) {
	if data == nil {
		data = []any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data":  data,
		"page":  page,
		"limit": limit,
		"total": total,
	})
}

func Data(w http.ResponseWriter, status int, data any) {
	writeJSON(w, status, map[string]any{"data": data})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
