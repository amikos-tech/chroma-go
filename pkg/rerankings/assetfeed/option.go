package assetfeed

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/amikos-tech/chroma-go/pkg/rerankings"
)

type Option func(c *RerankingFunction) error

// WithAPIKey sets the API key.
func WithAPIKey(apiKey string) Option {
	return func(c *RerankingFunction) error {
		c.apiKey = apiKey
		return nil
	}
}

// WithEnvAPIKey reads the API key from ASSETFEED_API_KEY.
func WithEnvAPIKey() Option {
	return func(c *RerankingFunction) error {
		if os.Getenv(APIKeyEnvVar) == "" {
			return fmt.Errorf("%s not set", APIKeyEnvVar)
		}
		c.apiKey = os.Getenv(APIKeyEnvVar)
		return nil
	}
}

// WithModel sets the model. Default is assetfeed/assetfeed-rerank-v1.
func WithModel(model rerankings.RerankingModel) Option {
	return func(c *RerankingFunction) error {
		if model == "" {
			return errors.New("model cannot be empty")
		}
		c.defaultModel = model
		return nil
	}
}

// WithRerankingEndpoint overrides the rerank endpoint URL.
func WithRerankingEndpoint(endpoint string) Option {
	return func(c *RerankingFunction) error {
		if endpoint == "" {
			return errors.New("reranking endpoint cannot be empty")
		}
		c.rerankingEndpoint = endpoint
		return nil
	}
}

// WithTopN limits the number of results returned. It is clamped to the number of documents sent.
func WithTopN(topN int) Option {
	return func(c *RerankingFunction) error {
		if topN <= 0 {
			return fmt.Errorf("topN must be a positive integer")
		}
		c.topN = &topN
		return nil
	}
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(client *http.Client) Option {
	return func(c *RerankingFunction) error {
		if client == nil {
			return errors.New("HTTP client cannot be nil")
		}
		c.httpClient = client
		return nil
	}
}
