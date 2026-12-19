package embed_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rmunoz/bookshelf/internal/embed"
)

func TestOllamaEmbed(t *testing.T) {
	var got struct {
		Model string   `json:"model"`
		Input []string `json:"input"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		if got.Model != embed.DefaultModel {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "model not found"})
			return
		}
		vecs := make([][]float32, len(got.Input))
		for i := range vecs {
			vecs[i] = []float32{1, float32(i)}
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
	defer srv.Close()

	o := embed.NewOllama("")
	o.BaseURL = srv.URL
	vecs, err := o.Embed(t.Context(), []string{"a", "b"}, false)
	if err != nil || len(vecs) != 2 || vecs[1][1] != 1 {
		t.Fatalf("embed = %v %v", vecs, err)
	}
	if !strings.HasPrefix(got.Input[0], "search_document: ") {
		t.Errorf("document prefix missing: %q", got.Input[0])
	}
	if _, err := o.Embed(t.Context(), []string{"q"}, true); err != nil || !strings.HasPrefix(got.Input[0], "search_query: ") {
		t.Errorf("query prefix: %q %v", got.Input[0], err)
	}

	o.Model = "missing-model"
	if _, err := o.Embed(t.Context(), []string{"a"}, false); !errors.Is(err, embed.ErrUnavailable) {
		t.Errorf("missing model err = %v", err)
	}
	o.BaseURL = "http://127.0.0.1:1"
	if _, err := o.Embed(t.Context(), []string{"a"}, false); !errors.Is(err, embed.ErrUnavailable) {
		t.Errorf("unreachable err = %v", err)
	}
}
