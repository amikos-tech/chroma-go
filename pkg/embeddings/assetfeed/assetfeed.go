package assetfeed

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/pkg/errors"

	chttp "github.com/amikos-tech/chroma-go/pkg/commons/http"
	"github.com/amikos-tech/chroma-go/pkg/embeddings"
)

const (
	DefaultBaseAPIEndpoint                           = "https://api.assetfeed.com/api/v1/models/embeddings"
	DefaultEmbeddingModel  embeddings.EmbeddingModel = "assetfeed/assetfeed-embed-v1"
	APIKeyEnvVar                                     = "ASSETFEED_API_KEY"
	// MaxBatchSize is the maximum number of inputs the API accepts in one request.
	MaxBatchSize = 64

	InputTypeQuery    = "query"
	InputTypeDocument = "document"
)

// supportedDimensions are the output sizes the API accepts.
var supportedDimensions = map[int]struct{}{1024: {}, 512: {}, 256: {}}

type EmbeddingRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions *int     `json:"dimensions,omitempty"`
	InputType  string   `json:"input_type,omitempty"`
}

type EmbeddingResponse struct {
	Model string `json:"model"`
	Data  []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

var _ embeddings.EmbeddingFunction = (*EmbeddingFunction)(nil)

func getDefaults() *EmbeddingFunction {
	return &EmbeddingFunction{
		httpClient:        http.DefaultClient,
		defaultModel:      DefaultEmbeddingModel,
		embeddingEndpoint: DefaultBaseAPIEndpoint,
	}
}

type EmbeddingFunction struct {
	httpClient        *http.Client
	APIKey            embeddings.Secret `json:"-" validate:"required"`
	apiKeyEnvVar      string
	defaultModel      embeddings.EmbeddingModel
	embeddingEndpoint string
	dimensions        *int
	insecure          bool
}

func validate(ef *EmbeddingFunction) error {
	if err := embeddings.NewValidator().Struct(ef); err != nil {
		return err
	}
	parsed, err := url.Parse(ef.embeddingEndpoint)
	if err != nil {
		return errors.Wrap(err, "invalid base URL")
	}
	if !ef.insecure && !strings.EqualFold(parsed.Scheme, "https") {
		return errors.New("base URL must use HTTPS scheme for secure API key transmission; use WithInsecure() to override")
	}
	return nil
}

func NewEmbeddingFunction(opts ...Option) (*EmbeddingFunction, error) {
	ef := getDefaults()
	for _, opt := range opts {
		if err := opt(ef); err != nil {
			return nil, err
		}
	}
	if err := validate(ef); err != nil {
		return nil, errors.Wrap(err, "failed to validate AssetFeed embedding function options")
	}
	return ef, nil
}

func (e *EmbeddingFunction) sendRequest(ctx context.Context, req *EmbeddingRequest) (*EmbeddingResponse, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal embedding request body")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, e.embeddingEndpoint, bytes.NewBuffer(payload))
	if err != nil {
		return nil, errors.Wrap(err, "failed to create embedding request")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", chttp.ChromaGoClientUserAgent)
	httpReq.Header.Set("Authorization", "Bearer "+e.APIKey.Value())

	resp, err := e.httpClient.Do(httpReq)
	if err != nil {
		return nil, errors.Wrap(err, "failed to send embedding request")
	}
	defer resp.Body.Close()

	respData, err := chttp.ReadLimitedBody(resp.Body)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read response body")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("unexpected response %v: %s", resp.Status, chttp.SanitizeErrorBody(respData))
	}
	var response EmbeddingResponse
	if err := json.Unmarshal(respData, &response); err != nil {
		return nil, errors.Wrap(err, "failed to unmarshal embedding response")
	}
	return &response, nil
}

// embed sends texts in batches of at most MaxBatchSize and returns embeddings in input order.
func (e *EmbeddingFunction) embed(ctx context.Context, texts []string, inputType string) ([]embeddings.Embedding, error) {
	embs := make([]embeddings.Embedding, 0, len(texts))
	for start := 0; start < len(texts); start += MaxBatchSize {
		end := start + MaxBatchSize
		if end > len(texts) {
			end = len(texts)
		}
		batch := texts[start:end]
		response, err := e.sendRequest(ctx, &EmbeddingRequest{
			Model:      string(e.defaultModel),
			Input:      batch,
			Dimensions: e.dimensions,
			InputType:  inputType,
		})
		if err != nil {
			return nil, err
		}
		if len(response.Data) != len(batch) {
			return nil, errors.Errorf("embedding count mismatch: got %d, expected %d", len(response.Data), len(batch))
		}
		out := make([]embeddings.Embedding, len(batch))
		for _, d := range response.Data {
			if d.Index < 0 || d.Index >= len(batch) {
				return nil, errors.Errorf("invalid embedding index %d for %d inputs", d.Index, len(batch))
			}
			out[d.Index] = embeddings.NewEmbeddingFromFloat32(d.Embedding)
		}
		embs = append(embs, out...)
	}
	return embs, nil
}

func (e *EmbeddingFunction) EmbedDocuments(ctx context.Context, documents []string) ([]embeddings.Embedding, error) {
	if len(documents) == 0 {
		return nil, nil
	}
	embs, err := e.embed(ctx, documents, InputTypeDocument)
	if err != nil {
		return nil, errors.Wrap(err, "failed to embed documents")
	}
	return embs, nil
}

func (e *EmbeddingFunction) EmbedQuery(ctx context.Context, document string) (embeddings.Embedding, error) {
	embs, err := e.embed(ctx, []string{document}, InputTypeQuery)
	if err != nil {
		return nil, errors.Wrap(err, "failed to embed query")
	}
	return embs[0], nil
}

func (e *EmbeddingFunction) Name() string {
	return "assetfeed"
}

func (e *EmbeddingFunction) GetConfig() embeddings.EmbeddingFunctionConfig {
	envVar := e.apiKeyEnvVar
	if envVar == "" {
		envVar = APIKeyEnvVar
	}
	cfg := embeddings.EmbeddingFunctionConfig{
		"model_name":      string(e.defaultModel),
		"api_key_env_var": envVar,
	}
	if e.dimensions != nil {
		cfg["dimensions"] = *e.dimensions
	}
	if e.insecure {
		cfg["insecure"] = true
	}
	if e.embeddingEndpoint != "" {
		cfg["base_url"] = e.embeddingEndpoint
	}
	return cfg
}

func (e *EmbeddingFunction) DefaultSpace() embeddings.DistanceMetric {
	return embeddings.COSINE
}

func (e *EmbeddingFunction) SupportedSpaces() []embeddings.DistanceMetric {
	return []embeddings.DistanceMetric{embeddings.COSINE, embeddings.L2, embeddings.IP}
}

// NewEmbeddingFunctionFromConfig creates an AssetFeed embedding function from a config map.
// Uses schema-compliant field names: api_key_env_var, model_name, base_url, dimensions, insecure.
func NewEmbeddingFunctionFromConfig(cfg embeddings.EmbeddingFunctionConfig) (*EmbeddingFunction, error) {
	envVar, ok := cfg["api_key_env_var"].(string)
	if !ok || envVar == "" {
		return nil, errors.New("api_key_env_var is required in config")
	}
	opts := []Option{WithAPIKeyFromEnvVar(envVar)}
	if model, ok := cfg["model_name"].(string); ok && model != "" {
		opts = append(opts, WithModel(embeddings.EmbeddingModel(model)))
	}
	if baseURL, ok := cfg["base_url"].(string); ok && baseURL != "" {
		opts = append(opts, WithBaseURL(baseURL))
	}
	// JSON numbers decode as float64; in-process configs may hold an int.
	switch d := cfg["dimensions"].(type) {
	case int:
		opts = append(opts, WithDimensions(d))
	case float64:
		opts = append(opts, WithDimensions(int(d)))
	}
	if insecure, ok := cfg["insecure"].(bool); ok && insecure {
		opts = append(opts, WithInsecure())
	} else if embeddings.AllowInsecureFromEnv() {
		embeddings.LogInsecureEnvVarWarning("AssetFeed")
		opts = append(opts, WithInsecure())
	}
	return NewEmbeddingFunction(opts...)
}

func init() {
	if err := embeddings.RegisterDense("assetfeed", func(cfg embeddings.EmbeddingFunctionConfig) (embeddings.EmbeddingFunction, error) {
		return NewEmbeddingFunctionFromConfig(cfg)
	}); err != nil {
		panic(err)
	}
}
