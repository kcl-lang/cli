// Copyright The KCL Authors. All rights reserved.

package artifacthub

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// newFakeHub starts an Artifact Hub instance whose search finds total modules
// for every query, named module-0, module-1 and so on. It returns its URL and
// the queries of the search requests that it received.
func newFakeHub(t *testing.T, total int) (string, *[]url.Values) {
	t.Helper()
	var requests []url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/packages/search", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		requests = append(requests, query)
		offset, _ := strconv.Atoi(query.Get("offset"))
		limit, _ := strconv.Atoi(query.Get("limit"))
		if limit < 1 || limit > 60 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"message":"invalid input: invalid limit (0 < l <= 60)"}`)
			return
		}
		packages := []string{}
		for i := offset; i < min(offset+limit, total); i++ {
			packages = append(packages, fmt.Sprintf(`{
				"name": "module_%[1]d",
				"normalized_name": "module-%[1]d",
				"version": "0.1.%[1]d",
				"description": "The module %[1]d",
				"repository": {"name": "repo", "kind": 20, "url": "https://example.com/modules"}
			}`, i))
		}
		w.Header().Set("Pagination-Total-Count", strconv.Itoa(total))
		fmt.Fprintf(w, `{"packages": [%s]}`, strings.Join(packages, ","))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts.URL, &requests
}

func newTestClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	c, err := NewClient(endpoint)
	assert.NoError(t, err)
	return c
}

func TestSearch(t *testing.T) {
	endpoint, requests := newFakeHub(t, 2)

	modules, total, err := newTestClient(t, endpoint).Search(`k8s "network policy" -config`, 20)
	assert.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Equal(t, []Module{
		{
			Name:        "module_0",
			Version:     "0.1.0",
			Description: "The module 0",
			URL:         endpoint + "/packages/kcl/repo/module-0",
			Repository:  "https://example.com/modules",
		},
		{
			Name:        "module_1",
			Version:     "0.1.1",
			Description: "The module 1",
			URL:         endpoint + "/packages/kcl/repo/module-1",
			Repository:  "https://example.com/modules",
		},
	}, modules)
	assert.Equal(t, []url.Values{{
		"kind":         {"20"},
		"ts_query_web": {`k8s "network policy" -config`},
		"sort":         {"relevance"},
		"offset":       {"0"},
		"limit":        {"20"},
	}}, *requests)
}

// The API returns at most 60 modules for a request, so more modules are
// requested page by page, and only as many as needed.
func TestSearchPages(t *testing.T) {
	for _, tc := range []struct {
		limit, total int
		// pages are the offset and the limit of each request.
		pages []string
	}{
		{limit: 20, total: 0, pages: []string{"0+20"}},
		{limit: 20, total: 130, pages: []string{"0+20"}},
		{limit: 60, total: 130, pages: []string{"0+60"}},
		{limit: 100, total: 130, pages: []string{"0+60", "60+40"}},
		{limit: 1000, total: 130, pages: []string{"0+60", "60+60", "120+60"}},
		{limit: 1000, total: 120, pages: []string{"0+60", "60+60"}},
	} {
		t.Run(fmt.Sprintf("%d of %d", tc.limit, tc.total), func(t *testing.T) {
			endpoint, requests := newFakeHub(t, tc.total)

			modules, total, err := newTestClient(t, endpoint).Search("", tc.limit)
			assert.NoError(t, err)
			assert.Equal(t, tc.total, total)
			assert.NotNil(t, modules)
			assert.Len(t, modules, min(tc.limit, tc.total))
			for i, m := range modules {
				assert.Equal(t, fmt.Sprintf("module_%d", i), m.Name)
			}
			var pages []string
			for _, query := range *requests {
				pages = append(pages, query.Get("offset")+"+"+query.Get("limit"))
			}
			assert.Equal(t, tc.pages, pages)
		})
	}
}

// An instance whose total count is wrong must not make the search loop.
func TestSearchStopsAtEmptyPage(t *testing.T) {
	requests := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Pagination-Total-Count", "5")
		fmt.Fprint(w, `{"packages": []}`)
	}))
	defer ts.Close()

	modules, _, err := newTestClient(t, ts.URL).Search("k8s", 20)
	assert.NoError(t, err)
	assert.Empty(t, modules)
	assert.Equal(t, 1, requests)
}

func TestSearchErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		total    string
		body     string
		expected string
	}{
		{
			name:     "message of the API",
			status:   http.StatusTooManyRequests,
			body:     `{"message": "rate limit exceeded"}`,
			expected: "429 Too Many Requests: rate limit exceeded",
		},
		{
			name:     "no message",
			status:   http.StatusNotFound,
			body:     "<html></html>",
			expected: "404 Not Found",
		},
		{
			name:     "not JSON",
			status:   http.StatusOK,
			total:    "1",
			body:     "<html></html>",
			expected: "unexpected response: invalid character '<' looking for beginning of value",
		},
		{
			name:     "no total count",
			status:   http.StatusOK,
			body:     `{"packages": []}`,
			expected: `unexpected response: invalid total count: strconv.Atoi: parsing "": invalid syntax`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.total != "" {
					w.Header().Set("Pagination-Total-Count", tc.total)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer ts.Close()

			_, _, err := newTestClient(t, ts.URL).Search("k8s", 20)
			assert.EqualError(t, err, "failed to search the modules on "+ts.URL+": "+tc.expected)
		})
	}
}

// An instance can be served under a path.
func TestSearchEndpointWithPath(t *testing.T) {
	endpoint, _ := newFakeHub(t, 1)
	hub, err := url.Parse(endpoint)
	assert.NoError(t, err)
	ts := httptest.NewServer(http.StripPrefix("/hub", httputil.NewSingleHostReverseProxy(hub)))
	defer ts.Close()

	for _, endpoint := range []string{ts.URL + "/hub", ts.URL + "/hub/"} {
		modules, _, err := newTestClient(t, endpoint).Search("k8s", 20)
		assert.NoError(t, err)
		assert.Len(t, modules, 1)
		assert.Equal(t, ts.URL+"/hub/packages/kcl/repo/module-0", modules[0].URL)
	}
}

// The search uses the proxy that $KPM_PROXY sets for the module downloads.
func TestSearchProxy(t *testing.T) {
	proxy, requests := newFakeHub(t, 1)
	t.Setenv("KPM_PROXY", proxy)

	modules, _, err := newTestClient(t, "http://hub.invalid").Search("k8s", 20)
	assert.NoError(t, err)
	assert.Len(t, modules, 1)
	assert.Len(t, *requests, 1)
}

func TestNewClientInvalidEndpoint(t *testing.T) {
	for _, endpoint := range []string{"", "artifacthub.io", "ftp://artifacthub.io", "https://"} {
		_, err := NewClient(endpoint)
		assert.EqualError(t, err, "invalid Artifact Hub endpoint '"+endpoint+"', expected an HTTP or HTTPS URL")
	}
	_, err := NewClient("https://artifacthub.io:port")
	assert.ErrorContains(t, err, "invalid Artifact Hub endpoint: parse ")
}
