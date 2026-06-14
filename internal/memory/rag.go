package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// EmbeddingItem is a single record in our flat-file vector DB
type EmbeddingItem struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Source    string    `json:"source"`
	Vector    []float32 `json:"vector"`
	Timestamp time.Time `json:"timestamp"`
}

// SearchResult holds an item and its computed cosine similarity score
type SearchResult struct {
	Item       EmbeddingItem `json:"item"`
	Similarity float32       `json:"similarity"`
}

// RAGStore manages in-memory embeddings with background flat-file JSON persistence
type RAGStore struct {
	CacheFilePath string
	apiKey        string
	apiBase       string
	items         []EmbeddingItem
	mu            sync.RWMutex
}

// NewRAGStore creates and returns a fully initialized RAGStore
func NewRAGStore(cacheDir string, apiKey, apiBase string) (*RAGStore, error) {
	if apiBase == "" {
		apiBase = "https://api.openai.com/v1"
	}

	store := &RAGStore{
		CacheFilePath: filepath.Join(cacheDir, "embeddings.json"),
		apiKey:        apiKey,
		apiBase:       apiBase,
		items:         make([]EmbeddingItem, 0),
	}

	if err := store.load(); err != nil {
		return nil, fmt.Errorf("failed to load RAG cache: %w", err)
	}

	return store, nil
}

// UpdateConfig hot-swaps active API base and keys for embeddings
func (r *RAGStore) UpdateConfig(apiKey, apiBase string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.apiKey = apiKey
	r.apiBase = apiBase
}

// load reads the cached embeddings from file
func (r *RAGStore) load() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	data, err := os.ReadFile(r.CacheFilePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	if len(data) == 0 {
		return nil
	}

	return json.Unmarshal(data, &r.items)
}

// save persists cached embeddings to file
func (r *RAGStore) save() error {
	data, err := json.MarshalIndent(r.items, "", "  ")
	if err != nil {
		return err
	}

	// Ensure parent directory exists
	if err := os.MkdirAll(filepath.Dir(r.CacheFilePath), 0755); err != nil {
		return err
	}

	return os.WriteFile(r.CacheFilePath, data, 0644)
}

// AddDocument creates an embedding for the text and saves it in the store
func (r *RAGStore) AddDocument(ctx context.Context, id, text, source string) error {
	vec, err := r.getEmbedding(ctx, text)
	if err != nil {
		return fmt.Errorf("failed to generate embedding: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	item := EmbeddingItem{
		ID:        id,
		Text:      text,
		Source:    source,
		Vector:    vec,
		Timestamp: time.Now(),
	}

	// Replace existing ID if it exists
	found := false
	for i, existing := range r.items {
		if existing.ID == id {
			r.items[i] = item
			found = true
			break
		}
	}
	if !found {
		r.items = append(r.items, item)
	}

	return r.save()
}

// Search returns the top K items matching the query text
func (r *RAGStore) Search(ctx context.Context, query string, topK int) ([]SearchResult, error) {
	queryVec, err := r.getEmbedding(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to embed search query: %w", err)
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if len(r.items) == 0 {
		return nil, nil
	}

	results := make([]SearchResult, 0, len(r.items))
	for _, item := range r.items {
		sim := CosineSimilarity(queryVec, item.Vector)
		results = append(results, SearchResult{
			Item:       item,
			Similarity: sim,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Similarity > results[j].Similarity
	})

	if len(results) > topK {
		results = results[:topK]
	}

	return results, nil
}

// getEmbedding calls the OpenAI-compatible embeddings API
func (r *RAGStore) getEmbedding(ctx context.Context, text string) ([]float32, error) {
	modelName := "text-embedding-3-small"
	if strings.Contains(r.apiBase, "generativelanguage") {
		modelName = "text-embedding-004"
	} else if strings.Contains(r.apiBase, "localhost:11434") {
		modelName = "nomic-embed-text"
	}

	url := r.apiBase + "/embeddings"
	reqBody := map[string]any{
		"input": text,
		"model": modelName,
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if r.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.apiKey)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embeddings API returned status %s", resp.Status)
	}

	var respJSON struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&respJSON); err != nil {
		return nil, err
	}

	if len(respJSON.Data) == 0 {
		return nil, fmt.Errorf("no embedding returned in API response")
	}

	return respJSON.Data[0].Embedding, nil
}

// CosineSimilarity calculates the similarity metric between two float vectors
func CosineSimilarity(a, b []float32) float32 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float32
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (float32(math.Sqrt(float64(normA))) * float32(math.Sqrt(float64(normB))))
}
