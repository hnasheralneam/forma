package memory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestRAGStore_Search(t *testing.T) {
	// Create a local httptest server to mock the embedding endpoint
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}

		var reqBody struct {
			Input string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		// Return static vectors based on the input text to simulate deterministic embeddings
		var vector []float32
		if reqBody.Input == "hello" || reqBody.Input == "hi" {
			vector = []float32{1.0, 0.0, 0.0}
		} else if reqBody.Input == "world" {
			vector = []float32{0.0, 1.0, 0.0}
		} else {
			vector = []float32{0.5, 0.5, 0.0}
		}

		resp := map[string]any{
			"data": []map[string]any{
				{
					"embedding": vector,
				},
			},
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Temporary cache directory
	tmpDir, err := os.MkdirTemp("", "forma-rag-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	store, err := NewRAGStore(tmpDir, "mock-key", server.URL)
	if err != nil {
		t.Fatalf("failed to initialize RAGStore: %v", err)
	}

	ctx := context.Background()

	// Add mock documents
	err = store.AddDocument(ctx, "doc1", "hello", "test")
	if err != nil {
		t.Fatalf("failed to add doc1: %v", err)
	}
	err = store.AddDocument(ctx, "doc2", "world", "test")
	if err != nil {
		t.Fatalf("failed to add doc2: %v", err)
	}

	// Search for "hi" (which maps to [1, 0, 0], exact match for "hello" [1, 0, 0])
	results, err := store.Search(ctx, "hi", 2)
	if err != nil {
		t.Fatalf("failed to search: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	if results[0].Item.ID != "doc1" {
		t.Errorf("expected doc1 to be top result, got %s", results[0].Item.ID)
	}

	if results[0].Similarity != 1.0 {
		t.Errorf("expected similarity 1.0, got %f", results[0].Similarity)
	}

	if results[1].Item.ID != "doc2" {
		t.Errorf("expected doc2 to be second result, got %s", results[1].Item.ID)
	}

	if results[1].Similarity != 0.0 {
		t.Errorf("expected similarity 0.0, got %f", results[1].Similarity)
	}

	// Verify persistence
	store2, err := NewRAGStore(tmpDir, "mock-key", server.URL)
	if err != nil {
		t.Fatalf("failed to reload RAGStore: %v", err)
	}

	if len(store2.items) != 2 {
		t.Errorf("expected reloaded store to have 2 items, got %d", len(store2.items))
	}
}

func TestCosineSimilarity(t *testing.T) {
	tests := []struct {
		name     string
		a, b     []float32
		expected float32
	}{
		{
			name:     "identical vectors",
			a:        []float32{1, 0, 0},
			b:        []float32{1, 0, 0},
			expected: 1.0,
		},
		{
			name:     "orthogonal vectors",
			a:        []float32{1, 0, 0},
			b:        []float32{0, 1, 0},
			expected: 0.0,
		},
		{
			name:     "opposite vectors",
			a:        []float32{1, 0, 0},
			b:        []float32{-1, 0, 0},
			expected: -1.0,
		},
		{
			name:     "empty vectors",
			a:        []float32{},
			b:        []float32{},
			expected: 0.0,
		},
		{
			name:     "mismatched sizes",
			a:        []float32{1, 2},
			b:        []float32{1, 2, 3},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CosineSimilarity(tt.a, tt.b)
			if got != tt.expected {
				t.Errorf("CosineSimilarity() = %f, want %f", got, tt.expected)
			}
		})
	}
}
