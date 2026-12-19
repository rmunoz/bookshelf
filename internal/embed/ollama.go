// Package embed computes text embeddings with a local Ollama server.
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultModel is the embedding model used unless configured otherwise.
const DefaultModel = "nomic-embed-text"

// ErrUnavailable means Ollama could not be reached or lacks the model.
var ErrUnavailable = errors.New("ollama is not available")

// Ollama is a client for Ollama's /api/embed endpoint.
type Ollama struct {
	BaseURL string // default $OLLAMA_HOST or http://127.0.0.1:11434
	Model   string // default DefaultModel
	HTTP    *http.Client
}

// NewOllama returns a client for model ("" for the default).
func NewOllama(model string) *Ollama {
	base := os.Getenv("OLLAMA_HOST")
	switch {
	case base == "":
		base = "http://127.0.0.1:11434"
	case !strings.Contains(base, "://"):
		base = "http://" + base
	}
	if model == "" {
		model = DefaultModel
	}
	return &Ollama{BaseURL: strings.TrimRight(base, "/"), Model: model, HTTP: &http.Client{Timeout: 2 * time.Minute}}
}

// ModelName returns the model the vectors come from.
func (o *Ollama) ModelName() string { return o.Model }

// Embed returns one vector per text. Queries and documents are embedded
// differently by models trained with task prefixes (nomic-embed-text).
func (o *Ollama) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	input := texts
	if prefix := o.prefix(query); prefix != "" {
		input = make([]string, len(texts))
		for i, t := range texts {
			input[i] = prefix + t
		}
	}
	body, err := json.Marshal(map[string]any{"model": o.Model, "input": input})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := o.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w at %s: %v", ErrUnavailable, o.BaseURL, err)
	}
	defer res.Body.Close()
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
		Error      string      `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("ollama: decode response (%s): %w", res.Status, err)
	}
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: %s (run `ollama pull %s`)", ErrUnavailable, out.Error, o.Model)
		}
		return nil, fmt.Errorf("ollama: %s: %s", res.Status, out.Error)
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama: got %d embeddings for %d texts", len(out.Embeddings), len(texts))
	}
	return out.Embeddings, nil
}

func (o *Ollama) prefix(query bool) string {
	if !strings.HasPrefix(o.Model, "nomic-embed") {
		return ""
	}
	if query {
		return "search_query: "
	}
	return "search_document: "
}
