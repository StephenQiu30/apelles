// Package milvus stores derived candidates for production knowledge.
package milvus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
)

const collection = "apelles_production_evidence_v1"

type Client struct {
	endpoint, token string
	http            *http.Client
	mu              sync.Mutex
	initialized     bool
}

func New(endpoint, token string) *Client {
	return &Client{endpoint: strings.TrimRight(endpoint, "/"), token: token, http: &http.Client{Timeout: 12 * time.Second}}
}

func (c *Client) request(ctx context.Context, path string, body any, target any) error {
	if c.endpoint == "" {
		return knowledge.ErrEvidenceUnavailable
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/v2/vectordb/"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return knowledge.ErrEvidenceUnavailable
	}
	defer resp.Body.Close()
	var envelope struct {
		Code *int
		Data json.RawMessage
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&envelope) != nil || envelope.Code == nil {
		return knowledge.ErrEvidenceUnavailable
	}
	if *envelope.Code != 0 {
		return fmt.Errorf("milvus %s code %d: %w", path, *envelope.Code, knowledge.ErrEvidenceUnavailable)
	}
	if target != nil {
		return json.Unmarshal(envelope.Data, target)
	}
	return nil
}
func varchar(name string, size int) map[string]any {
	return map[string]any{"fieldName": name, "dataType": "VarChar", "elementTypeParams": map[string]any{"max_length": size}}
}
func (c *Client) ensure(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return nil
	}
	var state struct {
		Has bool `json:"has"`
	}
	if err := c.request(ctx, "collections/has", map[string]any{"collectionName": collection}, &state); err != nil {
		return err
	}
	if !state.Has {
		id := varchar("id", 128)
		id["isPrimary"] = true
		body := varchar("tokens", 65535)
		body["elementTypeParams"].(map[string]any)["enable_analyzer"] = true
		fields := []any{id, varchar("workspace_id", 512), varchar("ip_id", 512), varchar("version_key", 64), varchar("locator", 64), body,
			map[string]any{"fieldName": "dense", "dataType": "FloatVector", "elementTypeParams": map[string]any{"dim": 256}},
			map[string]any{"fieldName": "sparse", "dataType": "SparseFloatVector"}}
		schema := map[string]any{"autoID": false, "enableDynamicField": false, "fields": fields, "functions": []any{map[string]any{"name": "text_bm25", "type": "BM25", "inputFieldNames": []string{"tokens"}, "outputFieldNames": []string{"sparse"}, "params": map[string]any{}}}}
		indexes := []any{map[string]any{"fieldName": "dense", "indexName": "dense_index", "metricType": "COSINE", "indexType": "FLAT"}, map[string]any{"fieldName": "sparse", "indexName": "sparse_index", "metricType": "BM25", "indexType": "SPARSE_INVERTED_INDEX"}}
		if err := c.request(ctx, "collections/create", map[string]any{"collectionName": collection, "schema": schema, "indexParams": indexes, "consistencyLevel": "Strong"}, nil); err != nil {
			return err
		}
	}
	if err := c.request(ctx, "collections/load", map[string]any{"collectionName": collection}, nil); err != nil {
		return err
	}
	c.initialized = true
	return nil
}

// Dense signed hashing supplies the reproducible offline baseline named in IndexConfig.
func features(text string) (string, []float32) {
	vec := make([]float32, 256)
	terms := knowledge.Terms(text)
	hash := fnv.New32a()
	for _, term := range terms {
		hash.Reset()
		_, _ = hash.Write([]byte(term))
		n := hash.Sum32()
		if n&256 == 0 {
			vec[n%256]++
		} else {
			vec[n%256]--
		}
	}
	var norm float64
	for _, v := range vec {
		norm += float64(v * v)
	}
	if norm > 0 {
		for i := range vec {
			vec[i] /= float32(math.Sqrt(norm))
		}
	}
	return strings.Join(terms, " "), vec
}
func (c *Client) Replace(ctx context.Context, job knowledge.IndexJob, title string, chunks []string) error {
	if err := c.ensure(ctx); err != nil {
		return err
	}
	if len(chunks) == 0 {
		return errors.New("empty source")
	}
	key := knowledge.IndexKey(job.IndexVersion)
	for start := 0; start < len(chunks); start += 32 {
		batch := []any{}
		for i := start; i < min(start+32, len(chunks)); i++ {
			tokens, dense := features(title + " " + chunks[i])
			locator := "chunk:" + strconv.Itoa(i+1)
			batch = append(batch, map[string]any{"id": key + "-" + strconv.Itoa(i+1), "version_key": key, "workspace_id": job.WorkspaceID, "ip_id": job.IPID, "locator": locator, "tokens": tokens, "dense": dense})
		}
		if err := c.request(ctx, "entities/upsert", map[string]any{"collectionName": collection, "data": batch}, nil); err != nil {
			return err
		}
	}
	return nil
}
func (c *Client) Remove(ctx context.Context, job knowledge.IndexJob) error {
	if err := c.ensure(ctx); err != nil {
		return err
	}
	key := knowledge.ConfiguredIndexKey(job.Config, job.IndexVersion)
	return c.request(ctx, "entities/delete", map[string]any{"collectionName": collection, "filter": "version_key == " + strconv.Quote(key)}, nil)
}
func (c *Client) Search(ctx context.Context, ws, ip string, keys []string, query string) ([]knowledge.VectorHit, error) {
	if err := c.ensure(ctx); err != nil {
		return nil, err
	}
	ids, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	filter := "workspace_id == " + strconv.Quote(ws) + " and ip_id == " + strconv.Quote(ip) + " and version_key in " + string(ids)
	tokens, dense := features(query)
	if tokens == "" {
		return nil, nil
	}
	search := []any{map[string]any{"annsField": "dense", "data": []any{dense}, "filter": filter, "limit": 24, "params": map[string]any{"metric_type": "COSINE"}}, map[string]any{"annsField": "sparse", "data": []string{tokens}, "filter": filter, "limit": 24, "params": map[string]any{"metric_type": "BM25"}}}
	var hits []knowledge.VectorHit
	err = c.request(ctx, "entities/hybrid_search", map[string]any{"collectionName": collection, "search": search, "limit": 16, "outputFields": []string{"version_key", "locator"}, "consistencyLevel": "Strong", "rerank": map[string]any{"strategy": "rrf", "params": map[string]any{"k": 60}}}, &hits)
	return hits, err
}
