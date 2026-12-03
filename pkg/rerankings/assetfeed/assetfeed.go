package assetfeed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	chromago "github.com/amikos-tech/chroma-go/pkg/api/v2"
	chttp "github.com/amikos-tech/chroma-go/pkg/commons/http"
	"github.com/amikos-tech/chroma-go/pkg/rerankings"
)

const (
	DefaultBaseAPIEndpoint                           = "https://api.assetfeed.com/api/v1/models/rerank"
	DefaultRerankingModel  rerankings.RerankingModel = "assetfeed/assetfeed-rerank-v1"
	APIKeyEnvVar                                     = "ASSETFEED_API_KEY"
	// MaxDocuments is the maximum number of documents the API accepts per request.
	MaxDocuments = 100
)

type RerankingRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      *int     `json:"top_n,omitempty"`
}

type RerankingResponse struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float32 `json:"relevance_score"`
	} `json:"results"`
}

var _ rerankings.RerankingFunction = (*RerankingFunction)(nil)

func getDefaults() *RerankingFunction {
	return &RerankingFunction{
		httpClient:        http.DefaultClient,
		defaultModel:      DefaultRerankingModel,
		rerankingEndpoint: DefaultBaseAPIEndpoint,
	}
}

type RerankingFunction struct {
	httpClient        *http.Client
	apiKey            string
	defaultModel      rerankings.RerankingModel
	rerankingEndpoint string
	topN              *int
}

func NewRerankingFunction(opts ...Option) (*RerankingFunction, error) {
	rf := getDefaults()
	for _, opt := range opts {
		if err := opt(rf); err != nil {
			return nil, err
		}
	}
	if rf.apiKey == "" {
		return nil, fmt.Errorf("API key is required: use WithAPIKey or WithEnvAPIKey")
	}
	return rf, nil
}

func (r *RerankingFunction) sendRequest(ctx context.Context, req *RerankingRequest) (*RerankingResponse, error) {
	if len(req.Documents) > MaxDocuments {
		return nil, fmt.Errorf("too many documents to rerank: %d (maximum %d)", len(req.Documents), MaxDocuments)
	}
	// top_n defaults to all documents and is never larger than the document count.
	if req.TopN == nil || *req.TopN > len(req.Documents) {
		n := len(req.Documents)
		req.TopN = &n
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, r.rerankingEndpoint, bytes.NewBuffer(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", chttp.ChromaGoClientUserAgent)
	httpReq.Header.Set("Authorization", "Bearer "+r.apiKey)

	resp, err := r.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respData, err := chttp.ReadLimitedBody(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected response %v: %s", resp.Status, chttp.SanitizeErrorBody(respData))
	}
	var response RerankingResponse
	if err := json.Unmarshal(respData, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (r *RerankingFunction) Rerank(ctx context.Context, query string, results []rerankings.Result) (map[string][]rerankings.RankedResult, error) {
	docs := make([]string, 0, len(results))
	for _, result := range results {
		d, err := result.ToText()
		if err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	rerankResp, err := r.sendRequest(ctx, &RerankingRequest{
		Model:     string(r.defaultModel),
		Documents: docs,
		Query:     query,
		TopN:      r.topN,
	})
	if err != nil {
		return nil, err
	}
	ranked := make([]rerankings.RankedResult, len(rerankResp.Results))
	for i, rr := range rerankResp.Results {
		if rr.Index < 0 || rr.Index >= len(docs) {
			return nil, fmt.Errorf("invalid index %d from reranking API (valid range: 0-%d)", rr.Index, len(docs)-1)
		}
		ranked[i] = rerankings.RankedResult{String: docs[rr.Index], Index: rr.Index, Rank: rr.RelevanceScore}
	}
	return map[string][]rerankings.RankedResult{r.ID(): ranked}, nil
}

// ID returns the identifier of the reranking function, using the `assetfeed-` prefix with the model.
func (r *RerankingFunction) ID() string {
	return fmt.Sprintf("assetfeed-%s", r.defaultModel)
}

func (r *RerankingFunction) RerankResults(ctx context.Context, queryTexts []string, queryResults *chromago.QueryResultImpl) (*rerankings.RerankedChromaResults, error) {
	if len(queryTexts) != len(queryResults.IDLists) {
		return nil, fmt.Errorf("queryTexts length (%d) does not match IDLists length (%d)", len(queryTexts), len(queryResults.IDLists))
	}
	if len(queryResults.DocumentsLists) != len(queryResults.IDLists) {
		return nil, fmt.Errorf("DocumentsLists length (%d) does not match IDLists length (%d)", len(queryResults.DocumentsLists), len(queryResults.IDLists))
	}
	rerankedResults := &rerankings.RerankedChromaResults{
		QueryResultImpl: queryResults,
		QueryTexts:      queryTexts,
		Ranks:           map[string][][]float32{r.ID(): make([][]float32, len(queryResults.IDLists))},
	}
	for i, rs := range queryResults.IDLists {
		if len(rs) == 0 {
			return nil, fmt.Errorf("no results to rerank")
		}
		docs := make([]string, 0, len(queryResults.DocumentsLists[i]))
		for _, doc := range queryResults.DocumentsLists[i] {
			docs = append(docs, doc.ContentString())
		}
		rerankResp, err := r.sendRequest(ctx, &RerankingRequest{
			Model:     string(r.defaultModel),
			Documents: docs,
			Query:     queryTexts[i],
			TopN:      r.topN,
		})
		if err != nil {
			return nil, err
		}
		ranks := make([]float32, len(docs))
		for _, rr := range rerankResp.Results {
			if rr.Index < 0 || rr.Index >= len(ranks) {
				return nil, fmt.Errorf("invalid index %d from reranking API (valid range: 0-%d)", rr.Index, len(ranks)-1)
			}
			ranks[rr.Index] = rr.RelevanceScore
		}
		rerankedResults.Ranks[r.ID()][i] = ranks
	}
	return rerankedResults, nil
}
