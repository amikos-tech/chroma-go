package assetfeed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/amikos-tech/chroma-go/pkg/embeddings"
)

type call struct {
	size      int
	inputType string
	dims      *int
}

// newServer answers with a one-element vector per input whose value is the input's number,
// returned in reverse order to check that indexes are honoured.
func newServer(t *testing.T, calls *[]call) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer key", r.Header.Get("Authorization"))
		var req EmbeddingRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		*calls = append(*calls, call{len(req.Input), req.InputType, req.Dimensions})
		data := make([]map[string]any, 0, len(req.Input))
		for i := len(req.Input) - 1; i >= 0; i-- {
			v, err := strconv.Atoi(req.Input[i])
			require.NoError(t, err)
			data = append(data, map[string]any{"index": i, "embedding": []float32{float32(v)}})
		}
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"data": data}))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEmbedDocumentsBatches(t *testing.T) {
	var calls []call
	srv := newServer(t, &calls)
	ef, err := NewEmbeddingFunction(WithAPIKey("key"), WithBaseURL(srv.URL), WithInsecure(), WithDimensions(256))
	require.NoError(t, err)

	docs := make([]string, 130)
	for i := range docs {
		docs[i] = strconv.Itoa(i)
	}
	embs, err := ef.EmbedDocuments(context.Background(), docs)
	require.NoError(t, err)
	require.Len(t, embs, 130)
	for i, e := range embs {
		require.Equal(t, float32(i), e.ContentAsFloat32()[0])
	}
	require.Len(t, calls, 3)
	require.Equal(t, []int{64, 64, 2}, []int{calls[0].size, calls[1].size, calls[2].size})
	for _, c := range calls {
		require.Equal(t, "document", c.inputType)
		require.Equal(t, 256, *c.dims)
	}
}

func TestEmbedQuery(t *testing.T) {
	var calls []call
	srv := newServer(t, &calls)
	ef, err := NewEmbeddingFunction(WithAPIKey("key"), WithBaseURL(srv.URL), WithInsecure())
	require.NoError(t, err)

	emb, err := ef.EmbedQuery(context.Background(), "7")
	require.NoError(t, err)
	require.Equal(t, float32(7), emb.ContentAsFloat32()[0])
	require.Equal(t, []call{{1, "query", nil}}, calls)
}

func TestValidation(t *testing.T) {
	_, err := NewEmbeddingFunction(WithAPIKey("key"), WithDimensions(100))
	require.Error(t, err)
	_, err = NewEmbeddingFunction()
	require.Error(t, err)
	_, err = NewEmbeddingFunction(WithAPIKey("key"), WithBaseURL("http://example.com"))
	require.Error(t, err, "plain HTTP needs WithInsecure")
}

func TestConfigRoundTrip(t *testing.T) {
	t.Setenv(APIKeyEnvVar, "key")
	ef, err := NewEmbeddingFunction(WithEnvAPIKey(), WithDimensions(512))
	require.NoError(t, err)
	require.Equal(t, "assetfeed", ef.Name())
	require.True(t, embeddings.HasDense("assetfeed"))

	cfg := ef.GetConfig()
	require.Equal(t, 512, cfg["dimensions"])
	require.Equal(t, APIKeyEnvVar, cfg["api_key_env_var"])
	rebuilt, err := embeddings.BuildDense("assetfeed", cfg)
	require.NoError(t, err)
	require.Equal(t, cfg, rebuilt.GetConfig())

	// A JSON round trip turns numbers into float64.
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	var decoded embeddings.EmbeddingFunctionConfig
	require.NoError(t, json.Unmarshal(raw, &decoded))
	rebuilt, err = embeddings.BuildDense("assetfeed", decoded)
	require.NoError(t, err)
	require.Equal(t, 512, rebuilt.GetConfig()["dimensions"])
}

func TestErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"rate limited"}`, http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ef, err := NewEmbeddingFunction(WithAPIKey("key"), WithBaseURL(srv.URL), WithInsecure())
	require.NoError(t, err)
	_, err = ef.EmbedQuery(context.Background(), "x")
	require.ErrorContains(t, err, "429")
}
