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

package forge_test

import (
	"os"
	"path/filepath"
	"testing"

	. "fillmore-labs.com/errortype-action/internal/forge"
)

func TestWriteOutputs(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "output")
	if err := os.WriteFile(outFile, []byte("prior=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("FORGEJO_OUTPUT", "")
	t.Setenv("GITHUB_OUTPUT", outFile)

	if err := WriteOutputs(KeyValue{"version", "v0.0.14"}, KeyValue{"phase", "binary"}); err != nil {
		t.Fatalf("WriteOutputs() error = %v", err)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}

	if want := "prior=1\nversion=v0.0.14\nphase=binary\n"; string(data) != want {
		t.Errorf("WriteOutputs() wrote %q, want %q", string(data), want)
	}

	for _, pair := range [...]KeyValue{
		{"bad", "line1\nline2"},
		{"bad", "line1\rline2"},
		{"bad=key", "val"},
		{"bad\nkey", "val"},
	} {
		if err := WriteOutputs(pair); err == nil {
			t.Errorf("WriteOutputs(%v) succeeded, want error", pair)
		}
	}
}

func TestAddPath(t *testing.T) {
	pathFile := filepath.Join(t.TempDir(), "path")
	if err := os.WriteFile(pathFile, []byte("/existing/bin\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("FORGEJO_PATH", "")
	t.Setenv("GITHUB_PATH", pathFile)

	if err := AddPath("/new/bin"); err != nil {
		t.Fatalf("AddPath() error = %v", err)
	}

	data, err := os.ReadFile(pathFile)
	if err != nil {
		t.Fatal(err)
	}

	if want := "/existing/bin\n/new/bin\n"; string(data) != want {
		t.Errorf("AddPath() wrote %q, want %q", string(data), want)
	}

	if err := AddPath("/bad\nbin"); err == nil {
		t.Errorf("AddPath() with newline succeeded, want error")
	}
}

func TestWriteOutputsMissingEnv(t *testing.T) {
	t.Setenv("FORGEJO_OUTPUT", "")
	t.Setenv("GITHUB_OUTPUT", "")

	if err := WriteOutputs(KeyValue{"a", "b"}); err == nil {
		t.Errorf("WriteOutputs() without env succeeded, want error")
	}

	t.Setenv("FORGEJO_PATH", "")
	t.Setenv("GITHUB_PATH", "")

	if err := AddPath("/bin"); err == nil {
		t.Errorf("AddPath() without env succeeded, want error")
	}
}

func TestReleaseBaseURL(t *testing.T) {
	tests := []struct {
		name       string
		actions    string
		serverURL  string
		wantPrefix string
	}{
		{
			name:       "github default",
			wantPrefix: "https://github.com",
		},
		{
			name:       "forgejo actions env",
			actions:    "true",
			wantPrefix: "https://codeberg.org",
		},
		{
			name:       "forgejo server url env",
			serverURL:  "https://codeberg.org",
			wantPrefix: "https://codeberg.org",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FORGEJO_ACTIONS", tt.actions)
			t.Setenv("FORGEJO_SERVER_URL", tt.serverURL)

			got := ReleaseBaseURL("fillmore-labs/errortype")
			want := tt.wantPrefix + "/fillmore-labs/errortype/releases/download"

			if got != want {
				t.Errorf("ReleaseBaseURL() = %q, want %q", got, want)
			}
		})
	}
}
