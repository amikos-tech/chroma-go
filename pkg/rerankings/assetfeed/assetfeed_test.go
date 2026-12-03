package assetfeed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/amikos-tech/chroma-go/pkg/rerankings"
)

func newServer(t *testing.T, got *RerankingRequest) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer key", r.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(got))
		_, _ = w.Write([]byte(`{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.1}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRerank(t *testing.T) {
	var got RerankingRequest
	srv := newServer(t, &got)
	rf, err := NewRerankingFunction(WithAPIKey("key"), WithRerankingEndpoint(srv.URL), WithTopN(50))
	require.NoError(t, err)

	out, err := rf.Rerank(context.Background(), "q", rerankings.FromTexts([]string{"a", "b"}))
	require.NoError(t, err)
	require.Equal(t, string(DefaultRerankingModel), got.Model)
	require.Equal(t, 2, *got.TopN, "top_n is clamped to the document count")
	res := out[rf.ID()]
	require.Len(t, res, 2)
	require.Equal(t, rerankings.RankedResult{Index: 1, String: "b", Rank: 0.9}, res[0])
}

func TestRerankTooManyDocuments(t *testing.T) {
	var got RerankingRequest
	srv := newServer(t, &got)
	rf, err := NewRerankingFunction(WithAPIKey("key"), WithRerankingEndpoint(srv.URL))
	require.NoError(t, err)

	docs := make([]string, MaxDocuments+1)
	for i := range docs {
		docs[i] = strconv.Itoa(i)
	}
	_, err = rf.Rerank(context.Background(), "q", rerankings.FromTexts(docs))
	require.ErrorContains(t, err, "too many documents")
	require.Empty(t, got.Documents, "no request is sent")
}

func TestRequiresAPIKey(t *testing.T) {
	_, err := NewRerankingFunction()
	require.Error(t, err)
}

func TestErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"payment required"}`, http.StatusPaymentRequired)
	}))
	defer srv.Close()
	rf, err := NewRerankingFunction(WithAPIKey("key"), WithRerankingEndpoint(srv.URL))
	require.NoError(t, err)
	_, err = rf.Rerank(context.Background(), "q", rerankings.FromTexts([]string{"a"}))
	require.ErrorContains(t, err, "402")
}
