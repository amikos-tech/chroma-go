package assetfeed

import (
	"net/http"
	"os"

	"github.com/pkg/errors"

	"github.com/amikos-tech/chroma-go/pkg/embeddings"
)

type Option func(c *EmbeddingFunction) error

// WithAPIKey sets the API key.
func WithAPIKey(apiKey string) Option {
	return func(c *EmbeddingFunction) error {
		if apiKey == "" {
			return errors.New("api key cannot be empty")
		}
		c.APIKey = embeddings.NewSecret(apiKey)
		return nil
	}
}

// WithEnvAPIKey reads the API key from ASSETFEED_API_KEY.
func WithEnvAPIKey() Option {
	return WithAPIKeyFromEnvVar(APIKeyEnvVar)
}

// WithAPIKeyFromEnvVar reads the API key from the given environment variable.
func WithAPIKeyFromEnvVar(envVar string) Option {
	return func(c *EmbeddingFunction) error {
		apiKey := os.Getenv(envVar)
		if apiKey == "" {
			return errors.Errorf("%s not set", envVar)
		}
		c.APIKey = embeddings.NewSecret(apiKey)
		c.apiKeyEnvVar = envVar
		return nil
	}
}

// WithModel sets the model. Default is assetfeed/assetfeed-embed-v1.
func WithModel(model embeddings.EmbeddingModel) Option {
	return func(c *EmbeddingFunction) error {
		if model == "" {
			return errors.New("model cannot be empty")
		}
		c.defaultModel = model
		return nil
	}
}

// WithDimensions sets the output size. Supported values are 1024, 512 and 256.
// When unset, the API default (1024) is used.
func WithDimensions(dimensions int) Option {
	return func(c *EmbeddingFunction) error {
		if _, ok := supportedDimensions[dimensions]; !ok {
			return errors.Errorf("dimensions must be one of 1024, 512, 256, got %d", dimensions)
		}
		c.dimensions = &dimensions
		return nil
	}
}

// WithBaseURL overrides the embeddings endpoint URL.
func WithBaseURL(endpoint string) Option {
	return func(c *EmbeddingFunction) error {
		if endpoint == "" {
			return errors.New("base URL cannot be empty")
		}
		c.embeddingEndpoint = endpoint
		return nil
	}
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(client *http.Client) Option {
	return func(c *EmbeddingFunction) error {
		if client == nil {
			return errors.New("http client cannot be nil")
		}
		c.httpClient = client
		return nil
	}
}

// WithInsecure allows plain HTTP endpoints. Use only for local development or testing.
func WithInsecure() Option {
	return func(c *EmbeddingFunction) error {
		c.insecure = true
		return nil
	}
}
