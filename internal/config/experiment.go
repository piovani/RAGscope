// Package config loads and validates experiment definitions.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"

	"gopkg.in/yaml.v3"
)

// Experiment describes one fully specified RAG configuration.
type Experiment struct {
	Name      string    `yaml:"name"`
	Corpus    string    `yaml:"corpus"`
	Chunking  Chunking  `yaml:"chunking"`
	Embedding Embedding `yaml:"embedding"`
	Retrieval Retrieval `yaml:"retrieval"`
	Reranker  *Reranker `yaml:"reranker,omitempty"` // nil disables reranking
	Generator Generator `yaml:"generator"`
}

type Chunking struct {
	Strategy  string `yaml:"strategy"` // fixed | recursive | structural | semantic
	MaxTokens int    `yaml:"max_tokens"`
	Overlap   int    `yaml:"overlap,omitempty"`

	// Titles puts the chapter and section headings at the start of each chunk
	// (structural only).
	Titles bool `yaml:"titles,omitempty"`
}

type Embedding struct {
	Model string `yaml:"model"`
}

type Retrieval struct {
	Mode   string `yaml:"mode"` // vector | bm25 | hybrid
	K      int    `yaml:"k"`
	Fusion string `yaml:"fusion,omitempty"` // rrf (hybrid only)

	// BM25Weight is the weight of the BM25 ranking in the fusion, relative to
	// the vector one (hybrid only). Unset means 1: both count the same.
	BM25Weight *float64 `yaml:"bm25_weight,omitempty"`

	// Rewrite changes the question before searching: "none" (default), "hyde"
	// (search with a hypothetical answer too) or "multi_query" (search with
	// several rephrasings and merge the results).
	Rewrite        string `yaml:"rewrite,omitempty"`
	RewriteQueries int    `yaml:"rewrite_queries,omitempty"` // multi_query only; default 3
}

type Reranker struct {
	Model string `yaml:"model"`
	TopN  int    `yaml:"top_n"`
}

type Generator struct {
	Provider    string  `yaml:"provider"` // ollama | openai | anthropic
	Model       string  `yaml:"model"`
	Temperature float64 `yaml:"temperature"`

	// BaseURL points an "openai" generator at any server that speaks the OpenAI
	// Chat Completions protocol (Azure OpenAI, GitHub Models, OpenRouter, vLLM,
	// LM Studio...). Empty means api.openai.com.
	BaseURL string `yaml:"base_url,omitempty"`
	// APIKeyEnv names the environment variable that holds the key. The key itself
	// never goes in a config file. Defaults to OPENAI_API_KEY or ANTHROPIC_API_KEY.
	APIKeyEnv string `yaml:"api_key_env,omitempty"`

	// Prices in US dollars per million tokens. They are required for hosted
	// providers, so the cost of a run is never silently zero. Check the
	// provider's pricing page: prices change.
	PriceInputPerMTok  float64 `yaml:"price_input_per_mtok,omitempty"`
	PriceOutputPerMTok float64 `yaml:"price_output_per_mtok,omitempty"`
}

// NeedsPrices tells whether the run must state prices. Hosted providers do. An
// "openai" generator pointed at this machine (LM Studio, vLLM, llama.cpp) costs
// nothing per token, like Ollama, so it is exempt.
func (g Generator) NeedsPrices() bool {
	switch g.Provider {
	case "anthropic":
		return true
	case "openai":
		return !isLoopback(g.BaseURL)
	}
	return false
}

func isLoopback(raw string) bool {
	if raw == "" {
		return false // empty means api.openai.com
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// Collection names where the experiment's chunks are stored. It depends only on
// what changes the index (corpus, chunking and embedding model), not on the
// experiment name. So experiments that differ only in retrieval, reranking or
// generation share one index and need a single ingest.
func (e *Experiment) Collection() string {
	name := fmt.Sprintf("%s_%s-%d-%d_%s",
		e.Corpus, e.Chunking.Strategy, e.Chunking.MaxTokens, e.Chunking.Overlap, e.Embedding.Model)
	if e.Chunking.Titles {
		name += "_titles"
	}
	return name
}

// RewriteQueryCount is how many rephrasings multi_query asks the model for.
func (e *Experiment) RewriteQueryCount() int {
	if e.Retrieval.RewriteQueries > 0 {
		return e.Retrieval.RewriteQueries
	}
	return 3
}

// FinalK is how many chunks the experiment hands to the generator: what is left
// after reranking, or the retrieval k when there is no reranker.
func (e *Experiment) FinalK() int {
	if e.Reranker != nil {
		return e.Reranker.TopN
	}
	return e.Retrieval.K
}

var (
	chunkStrategies = map[string]bool{"fixed": true, "recursive": true, "structural": true, "semantic": true}
	retrievalModes  = map[string]bool{"vector": true, "bm25": true, "hybrid": true}
	rewriteModes    = map[string]bool{"": true, "none": true, "hyde": true, "multi_query": true}
	providers       = map[string]bool{"ollama": true, "openai": true, "anthropic": true}
)

// Load reads and validates an experiment YAML file.
func Load(path string) (*Experiment, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read experiment config: %w", err)
	}

	var exp Experiment
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // reject typos in config keys
	if err := dec.Decode(&exp); err != nil {
		return nil, fmt.Errorf("parse experiment config %s: %w", path, err)
	}
	if err := exp.Validate(); err != nil {
		return nil, fmt.Errorf("invalid experiment config %s: %w", path, err)
	}
	return &exp, nil
}

// Validate checks that the experiment is internally consistent.
func (e *Experiment) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if e.Name == "" {
		add("name is required")
	}
	if e.Corpus == "" {
		add("corpus is required")
	}
	if !chunkStrategies[e.Chunking.Strategy] {
		add("chunking.strategy %q is not one of fixed|recursive|structural|semantic", e.Chunking.Strategy)
	}
	if e.Chunking.MaxTokens <= 0 {
		add("chunking.max_tokens must be > 0")
	}
	if e.Chunking.Titles && e.Chunking.Strategy != "structural" {
		add("chunking.titles only applies to the structural strategy")
	}
	if w := e.Retrieval.BM25Weight; w != nil {
		if e.Retrieval.Mode != "hybrid" {
			add("retrieval.bm25_weight only applies to hybrid mode")
		}
		if !(*w > 0) || math.IsInf(*w, 1) {
			add("retrieval.bm25_weight must be a number > 0")
		}
	}
	if e.Embedding.Model == "" {
		add("embedding.model is required")
	}
	if !retrievalModes[e.Retrieval.Mode] {
		add("retrieval.mode %q is not one of vector|bm25|hybrid", e.Retrieval.Mode)
	}
	if e.Retrieval.K <= 0 {
		add("retrieval.k must be > 0")
	}
	if e.Retrieval.Mode == "hybrid" && e.Retrieval.Fusion == "" {
		add("retrieval.fusion is required when mode is hybrid")
	}
	if e.Reranker != nil {
		if e.Reranker.Model == "" {
			add("reranker.model is required when reranker is set")
		}
		if e.Reranker.TopN <= 0 || e.Reranker.TopN > e.Retrieval.K {
			add("reranker.top_n must be in (0, retrieval.k]")
		}
	}
	if !rewriteModes[e.Retrieval.Rewrite] {
		add("retrieval.rewrite %q is not one of none|hyde|multi_query", e.Retrieval.Rewrite)
	}
	if e.Retrieval.RewriteQueries < 0 {
		add("retrieval.rewrite_queries must not be negative")
	}
	if e.Generator.Provider == "" || e.Generator.Model == "" {
		add("generator.provider and generator.model are required")
	} else if !providers[e.Generator.Provider] {
		add("generator.provider %q is not one of ollama|openai|anthropic", e.Generator.Provider)
	}
	if e.Generator.BaseURL != "" && e.Generator.Provider != "openai" {
		add("generator.base_url only applies to the openai provider")
	}
	if e.Generator.NeedsPrices() &&
		(e.Generator.PriceInputPerMTok <= 0 || e.Generator.PriceOutputPerMTok <= 0) {
		add("generator.price_input_per_mtok and price_output_per_mtok are required for %s, so the cost is never zero by accident", e.Generator.Provider)
	}
	return errors.Join(errs...)
}
