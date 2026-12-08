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
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"
)

func TestWriteExecutableFile(t *testing.T) {
	t.Parallel()

	want := []byte("fake-errortype-binary")
	dir := t.TempDir()
	dest := filepath.Join(dir, "errortype")

	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := writeExecutableFile(dest, bytes.NewReader(want)); err != nil {
		t.Fatalf("writeExecutableFile() error = %v", err)
	}

	if got, err := os.ReadFile(dest); err != nil || !bytes.Equal(got, want) {
		t.Errorf("binary = %q, %v; want %q", got, err, want)
	}

	// A failed write leaves the previous binary untouched and no temporary file behind.
	errBroken := errors.New("broken archive")
	failing := io.MultiReader(bytes.NewReader([]byte("partial")), iotest.ErrReader(errBroken))

	if err := writeExecutableFile(dest, failing); !errors.Is(err, errBroken) {
		t.Fatalf("writeExecutableFile() error = %v, want %v", err, errBroken)
	}

	if got, err := os.ReadFile(dest); err != nil || !bytes.Equal(got, want) {
		t.Errorf("binary after failed write = %q, %v; want %q", got, err, want)
	}

	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("directory entries after failed write = %v, %v; want only the binary", entries, err)
	}
}
