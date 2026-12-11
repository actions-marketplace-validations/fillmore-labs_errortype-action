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

package run_test

import (
	"path/filepath"
	"testing"

	. "fillmore-labs.com/errortype-action/internal/run"
)

func TestRelPath(t *testing.T) {
	t.Parallel()

	workspace, err := filepath.Abs("ws")
	if err != nil {
		t.Fatal(err)
	}

	outside := filepath.Join(filepath.Dir(workspace), "other", "main.go")
	sibling := filepath.Join(filepath.Dir(workspace), "wsx", "main.go")

	tests := []struct {
		name      string
		path      string
		workspace string
		want      string
	}{
		{name: "file in workspace", path: filepath.Join(workspace, "main.go"), workspace: workspace, want: "main.go"},
		{name: "nested file", path: filepath.Join(workspace, "pkg", "a.go"), workspace: workspace, want: "pkg/a.go"},
		{name: "dot-dot prefixed dir", path: filepath.Join(workspace, "..foo", "b.go"), workspace: workspace, want: "..foo/b.go"},
		{name: "workspace itself", path: workspace, workspace: workspace, want: "."},
		{name: "outside workspace", path: outside, workspace: workspace, want: filepath.ToSlash(outside)},
		{name: "sibling with common prefix", path: sibling, workspace: workspace, want: filepath.ToSlash(sibling)},
		{name: "relative path", path: filepath.Join("pkg", "a.go"), workspace: workspace, want: "pkg/a.go"},
		{name: "no workspace", path: filepath.Join(workspace, "main.go"), want: filepath.ToSlash(filepath.Join(workspace, "main.go"))},
	}

	for _, tt := range tests {
		if got, want := RelPath(tt.path, tt.workspace), tt.want; got != want {
			t.Errorf("%s: RelPath(%q, %q) = %q, want %q", tt.name, tt.path, tt.workspace, got, want)
		}
	}
}
