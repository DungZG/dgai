package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestServer(t *testing.T, upstreamURL string, ttl int) *Server {
	t.Helper()
	return NewServer(Config{
		ListenAddr: ":0",
		Token:      "internal",
		Upstreams: []Upstream{{
			Name:            "test",
			BaseURL:         upstreamURL,
			APIKey:          "upstream-key",
			CacheTTLSeconds: ttl,
			MaxCacheEntries: 10,
		}},
	})
}

func doRequest(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/u/test/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer internal")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestPassthroughCachesIdenticalRequests(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer upstream.Close()

	s := newTestServer(t, upstream.URL, 60)
	body := `{"model":"m","messages":[{"role":"user","content":"hi"}]}`

	first := doRequest(t, s, body)
	require.Equal(t, http.StatusOK, first.Code)
	assert.Equal(t, "miss", first.Header().Get("X-Optimizer-Cache"))
	assert.Contains(t, first.Body.String(), `"prompt_tokens":10`)

	second := doRequest(t, s, body)
	require.Equal(t, http.StatusOK, second.Code)
	assert.Equal(t, "hit", second.Header().Get("X-Optimizer-Cache"))
	assert.Equal(t, first.Body.String(), second.Body.String())
	assert.Equal(t, int64(1), calls.Load(), "cache hit must not reach upstream")
}

func TestDifferentBodyMissesCache(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"usage":{}}`)
	}))
	defer upstream.Close()

	s := newTestServer(t, upstream.URL, 60)
	doRequest(t, s, `{"model":"m","messages":[]}`)
	doRequest(t, s, `{"model":"m","messages":[{"role":"user","content":"x"}]}`)
	assert.Equal(t, int64(2), calls.Load())
}

func TestStreamingIsNeverCached(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, chunk := range []string{"data: {\"a\":1}\n\n", "data: [DONE]\n\n"} {
			_, _ = io.WriteString(w, chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer upstream.Close()

	s := newTestServer(t, upstream.URL, 60)
	body := `{"model":"m","stream":true}`

	for range 2 {
		rec := doRequest(t, s, body)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "bypass", rec.Header().Get("X-Optimizer-Cache"))
		assert.Equal(t, "data: {\"a\":1}\n\ndata: [DONE]\n\n", rec.Body.String())
	}
	assert.Equal(t, int64(2), calls.Load())
}

func TestUpstreamErrorIsNotCached(t *testing.T) {
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
	}))
	defer upstream.Close()

	s := newTestServer(t, upstream.URL, 60)
	body := `{"model":"m","messages":[]}`

	first := doRequest(t, s, body)
	require.Equal(t, http.StatusTooManyRequests, first.Code)
	assert.Contains(t, first.Body.String(), "rate limited")

	doRequest(t, s, body)
	assert.Equal(t, int64(2), calls.Load(), "non-200 responses must not be cached")
}

func TestRejectsWrongInternalToken(t *testing.T) {
	s := newTestServer(t, "http://127.0.0.1:1", 0)
	req := httptest.NewRequest(http.MethodPost, "/u/test/v1/chat/completions", bytes.NewReader(nil))
	req.Header.Set("Authorization", "Bearer wrong")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestPassthroughPreservesProtocolsAndEscapedQuery(t *testing.T) {
	for _, path := range []string{
		"/v1/chat/completions?trace=1&trace=2",
		"/v1/responses?mode=compact",
		"/v1/messages?beta=true",
		"/v1/images/generations?quality=high",
		"/v1beta/models/vendor%2Fimage:generateContent?alt=sse",
	} {
		t.Run(path, func(t *testing.T) {
			body := `{"model":"m","stream":true}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, path, r.URL.RequestURI())
				assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
				assert.Equal(t, "original-beta", r.Header.Get("Anthropic-Beta"))
				got, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, body, string(got))
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":"provider unavailable"}`)
			}))
			defer upstream.Close()
			req := httptest.NewRequest(http.MethodPost, "/u/test"+path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer internal")
			req.Header.Set("Anthropic-Beta", "original-beta")
			recorder := httptest.NewRecorder()
			newTestServer(t, upstream.URL, 0).ServeHTTP(recorder, req)
			assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
			assert.JSONEq(t, `{"error":"provider unavailable"}`, recorder.Body.String())
		})
	}
}

func TestPassthroughDoesNotTruncateLargeUploads(t *testing.T) {
	body := strings.Repeat("x", maxRequestBodyBytes+17)
	for _, contentType := range []string{"application/json", "multipart/form-data; boundary=image-upload"} {
		t.Run(contentType, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, contentType, r.Header.Get("Content-Type"))
				got, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.Equal(t, body, string(got))
				_, _ = io.WriteString(w, `{"data":[{"url":"https://example.test/edited.png"}]}`)
			}))
			defer upstream.Close()
			req := httptest.NewRequest(http.MethodPost, "/u/test/v1/images/edits", strings.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("Authorization", "Bearer internal")
			recorder := httptest.NewRecorder()
			newTestServer(t, upstream.URL, 60).ServeHTTP(recorder, req)
			assert.Equal(t, http.StatusOK, recorder.Code)
		})
	}
}

func TestOversizedResponseIsCompleteAndNeverCached(t *testing.T) {
	response := `{"image":"` + strings.Repeat("x", maxCacheableResponseBytes) + `"}`
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer upstream.Close()
	server := newTestServer(t, upstream.URL, 60)
	for range 2 {
		recorder := doRequest(t, server, `{"model":"image"}`)
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, response, recorder.Body.String())
	}
	assert.EqualValues(t, 2, calls.Load())
}

func TestCacheSeparatesRequestQueries(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, r.URL.RawQuery)
	}))
	defer upstream.Close()
	server := newTestServer(t, upstream.URL, 60)
	for _, query := range []string{"version=1", "version=2", "version=1"} {
		req := httptest.NewRequest(http.MethodPost, "/u/test/v1/chat/completions?"+query, strings.NewReader(`{"model":"m"}`))
		req.Header.Set("Authorization", "Bearer internal")
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, req)
		assert.Equal(t, query, recorder.Body.String())
	}
}
