// Copyright The KCL Authors. All rights reserved.

// Package artifacthub searches the KCL modules published on Artifact Hub, the
// hub that lists the modules of https://github.com/kcl-lang/modules and of
// other publishers.
package artifacthub

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"kcl-lang.io/cli/pkg/version"
	"kcl-lang.io/kpm/pkg/utils"
)

const (
	// DefaultEndpoint is the URL of the public Artifact Hub instance.
	DefaultEndpoint = "https://artifacthub.io"

	// kclPackageKind is the kind of the repositories of KCL modules in the
	// Artifact Hub API.
	kclPackageKind = "20"
	// maxPageSize is the maximum number of packages that the Artifact Hub API
	// returns for a request.
	maxPageSize = 60
	// requestTimeout is the time limit for a request to the Artifact Hub API.
	requestTimeout = 30 * time.Second
)

// Module is a KCL module published on Artifact Hub.
type Module struct {
	Name string `json:"name"`
	// Version is the latest version of the module on Artifact Hub.
	Version     string `json:"version"`
	Description string `json:"description"`
	// URL is the URL of the page of the module on Artifact Hub, which
	// describes the module and how to install it.
	URL string `json:"url"`
	// Repository is the URL of the repository that the module is published
	// from.
	Repository string `json:"repository"`
}

// Client is a client of the API of an Artifact Hub instance.
type Client struct {
	endpoint   *url.URL
	httpClient *http.Client
}

// NewClient returns a client of the Artifact Hub instance at endpoint, e.g.
// DefaultEndpoint. It uses the same proxy as the downloads of the modules.
func NewClient(endpoint string) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid Artifact Hub endpoint: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid Artifact Hub endpoint '%s', expected an HTTP or HTTPS URL", endpoint)
	}
	return &Client{endpoint: u, httpClient: utils.NewProxyAwareClient(requestTimeout)}, nil
}

// Search returns the KCL modules that match the query, the most relevant ones
// first and at most limit of them, and the number of all the modules that
// match it. An empty query matches every module. Deprecated modules are left
// out.
func (c *Client) Search(query string, limit int) ([]Module, int, error) {
	modules, total := []Module{}, 0
	for len(modules) < limit {
		page, count, err := c.searchPage(query, len(modules), min(limit-len(modules), maxPageSize))
		if err != nil {
			return nil, 0, fmt.Errorf("failed to search the modules on %s: %w", c.endpoint, err)
		}
		modules, total = append(modules, page...), count
		if len(page) == 0 || len(modules) >= total {
			break
		}
	}
	return modules, total, nil
}

// searchPage returns at most limit modules that match the query from the
// given offset on, and the number of all the modules that match it.
func (c *Client) searchPage(query string, offset, limit int) ([]Module, int, error) {
	u := c.endpoint.JoinPath("api", "v1", "packages", "search")
	u.RawQuery = url.Values{
		"kind":         {kclPackageKind},
		"ts_query_web": {query},
		"sort":         {"relevance"},
		"offset":       {strconv.Itoa(offset)},
		"limit":        {strconv.Itoa(limit)},
	}.Encode()
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "kcl/"+version.GetVersionString())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, responseError(resp)
	}

	var result struct {
		Packages []struct {
			Name           string `json:"name"`
			NormalizedName string `json:"normalized_name"`
			Version        string `json:"version"`
			Description    string `json:"description"`
			Repository     struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"repository"`
		} `json:"packages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, 0, fmt.Errorf("unexpected response: %w", err)
	}
	total, err := strconv.Atoi(resp.Header.Get("Pagination-Total-Count"))
	if err != nil {
		return nil, 0, fmt.Errorf("unexpected response: invalid total count: %w", err)
	}

	modules := make([]Module, 0, len(result.Packages))
	for _, p := range result.Packages {
		modules = append(modules, Module{
			Name:        p.Name,
			Version:     p.Version,
			Description: p.Description,
			URL:         c.endpoint.JoinPath("packages", "kcl", p.Repository.Name, p.NormalizedName).String(),
			Repository:  p.Repository.URL,
		})
	}
	return modules, total, nil
}

// responseError returns the error for a response whose status is not OK, with
// the message of the Artifact Hub API when the response has one.
func responseError(resp *http.Response) error {
	var body struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err == nil && body.Message != "" {
		return fmt.Errorf("%s: %s", resp.Status, body.Message)
	}
	return errors.New(resp.Status)
}
