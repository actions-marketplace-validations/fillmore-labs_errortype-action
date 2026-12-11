// Copyright 2026 Oliver Eikemeier. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// SPDX-License-Identifier: Apache-2.0

package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	httpTimeout       = 2 * time.Minute
	maxAttempts       = 3
	retryDelay        = 2 * time.Second
	maxErrorBodyBytes = 512
)

var defaultHTTPClient = &http.Client{Timeout: httpTimeout}

// ErrNotFound reports that a release file does not exist (HTTP 404).
var ErrNotFound = errors.New("not found")

// ReleaseClient downloads release assets from one host with retries.
type ReleaseClient struct {
	BaseURL    string
	HTTPClient *http.Client // defaults to defaultHTTPClient
}

func (c ReleaseClient) assetURL(version, filename string) string {
	base := strings.TrimRight(c.BaseURL, "/")

	return base + "/" + url.PathEscape(version) + "/" + url.PathEscape(filename)
}

// Fetch downloads filename for the given release version, retrying transient failures and logging retry notices to log.
func (c ReleaseClient) Fetch(ctx context.Context, version, filename string, log io.Writer) ([]byte, error) {
	if log == nil {
		log = io.Discard
	}

	rawURL := c.assetURL(version, filename)

	var err error

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			delay := retryDelay << (attempt - 1)
			_, _ = fmt.Fprintf(log, "%v; retrying in %v\n", err, delay)

			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("%v: %w", err, ctx.Err())
			case <-time.After(delay):
			}
		}

		var (
			body  []byte
			retry bool
		)

		body, retry, err = c.get(ctx, rawURL)
		if !retry {
			return body, err
		}
	}

	return nil, err
}

// get performs a single GET request and reports whether a failure is worth retrying.
func (c ReleaseClient) get(ctx context.Context, rawURL string) ([]byte, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil) // #nosec:G704 -- URL is built from forge.ReleaseBaseURL and PathEscape-encoded version/filename.
	if err != nil {
		return nil, false, fmt.Errorf("build request for %s: %w", rawURL, err)
	}

	req.Header.Set("User-Agent", "errortype-action")

	client := c.HTTPClient
	if client == nil {
		client = defaultHTTPClient
	}

	resp, err := client.Do(req) // #nosec:G704 -- URL is built from forge.ReleaseBaseURL and PathEscape-encoded version/filename.
	if err != nil {
		return nil, ctx.Err() == nil, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch code := resp.StatusCode; code {
	case http.StatusOK:
		body, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, ctx.Err() == nil, fmt.Errorf("read response from %s: %w", rawURL, readErr)
		}

		return body, false, nil

	case http.StatusNotFound:
		return nil, false, fmt.Errorf("GET %s: HTTP %d: %w", rawURL, code, ErrNotFound)

	default:
		retry := code == http.StatusTooManyRequests || code >= http.StatusInternalServerError

		snippet, readErr := readErrorSnippet(resp.Body)
		if readErr != nil {
			return nil, retry || ctx.Err() == nil, fmt.Errorf("GET %s: HTTP %d (read body: %w)", rawURL, code, readErr)
		}

		if snippet == "" {
			return nil, retry, fmt.Errorf("GET %s: HTTP %d", rawURL, code)
		}

		return nil, retry, fmt.Errorf("GET %s: HTTP %d: %s", rawURL, code, snippet)
	}
}

func readErrorSnippet(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes+1))
	if err != nil {
		return "", err
	}

	truncated := len(raw) > maxErrorBodyBytes
	if truncated {
		raw = raw[:maxErrorBodyBytes]
	}

	snippet := strings.TrimSpace(string(raw))
	if truncated && snippet != "" {
		snippet += "..."
	}

	return snippet, nil
}
