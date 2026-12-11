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

//go:build go1.27

package install_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	. "fillmore-labs.com/errortype-action/internal/install"
)

func TestReleaseClientFetch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		statuses     []int // response status per attempt; the last one repeats
		body         string
		wantErr      bool
		wantNotFound bool
		wantAttempts int
		wantSnippet  string
	}{
		{name: "success", statuses: []int{http.StatusOK}, body: "payload", wantAttempts: 1},
		{name: "not found is not retried", statuses: []int{http.StatusNotFound}, body: "nope", wantErr: true, wantNotFound: true, wantAttempts: 1},
		{name: "client error is not retried", statuses: []int{http.StatusForbidden}, body: "forbidden", wantErr: true, wantAttempts: 1, wantSnippet: "forbidden"},
		{name: "transient server error is retried", statuses: []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusOK}, body: "payload", wantAttempts: 3},
		{name: "rate limit is retried", statuses: []int{http.StatusTooManyRequests, http.StatusOK}, body: "payload", wantAttempts: 2},
		{name: "persistent server error gives up", statuses: []int{http.StatusInternalServerError}, body: "boom", wantErr: true, wantAttempts: 3},
		{
			name:         "error body is truncated",
			statuses:     []int{http.StatusBadRequest},
			body:         strings.Repeat("x", 600),
			wantErr:      true,
			wantAttempts: 1,
			wantSnippet:  strings.Repeat("x", 512) + "...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				h := statusHandler{statuses: tt.statuses, body: tt.body}

				mux := http.NewServeMux()
				// No method in the pattern: "go 1.18" in go.mod defaults to GODEBUG=httpmuxgo121=1.
				mux.Handle("/releases/v0.0.14/checksums.txt", &h)

				srv := httptest.NewTestServer(t, mux)
				c := ReleaseClient{
					BaseURL:    srv.URL + "/releases",
					HTTPClient: srv.Client(),
				}

				data, err := c.Fetch(t.Context(), "v0.0.14", "checksums.txt", nil)
				if (err != nil) != tt.wantErr {
					t.Fatalf("fetch() error = %v, wantErr %v", err, tt.wantErr)
				}

				if got := errors.Is(err, ErrNotFound); got != tt.wantNotFound {
					t.Errorf("errors.Is(err, errNotFound) = %v, want %v (err=%v)", got, tt.wantNotFound, err)
				}

				if tt.wantSnippet != "" && (err == nil || !strings.Contains(err.Error(), tt.wantSnippet)) {
					t.Errorf("err = %v, want snippet %q", err, tt.wantSnippet)
				}

				if !tt.wantErr && string(data) != tt.body {
					t.Errorf("fetch() = %q, want %q", data, tt.body)
				}

				if got, want := h.attempts(), tt.wantAttempts; got != want {
					t.Errorf("attempts = %d, want %d", got, want)
				}
			})
		})
	}
}

type statusHandler struct {
	attempt  atomic.Int32
	statuses []int
	body     string
}

func (h *statusHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	attempt := int(h.attempt.Add(1)) - 1
	status := h.statuses[min(attempt, len(h.statuses)-1)]

	w.WriteHeader(status)
	_, _ = w.Write([]byte(h.body))
}

func (h *statusHandler) attempts() int {
	return int(h.attempt.Load())
}
