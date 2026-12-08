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
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "fillmore-labs.com/errortype-action/internal/install"
)

var testBinary = []byte("fake-errortype-binary")

func TestDownloadBinary(t *testing.T) {
	t.Parallel()

	files := releaseFiles(t, "v0.0.14", "linux", "amd64")
	for k, v := range releaseFiles(t, "v0.0.14", "windows", "amd64") {
		if k != "v0.0.14/checksums.txt" {
			files[k] = v
		}
	}

	// One checksums.txt covering linux, windows, and a darwin entry with a wrong sum.
	linuxSum := sha256.Sum256(files["v0.0.14/errortype_linux_amd64.tar.gz"])
	windowsSum := sha256.Sum256(files["v0.0.14/errortype_windows_amd64.zip"])
	files["v0.0.14/errortype_darwin_amd64.tar.gz"] = files["v0.0.14/errortype_linux_amd64.tar.gz"]
	files["v0.0.14/checksums.txt"] = fmt.Appendf(nil,
		"%s  errortype_linux_amd64.tar.gz\n%s *errortype_windows_amd64.zip\n%064d  errortype_darwin_amd64.tar.gz\n",
		hex.EncodeToString(linuxSum[:]), hex.EncodeToString(windowsSum[:]), 0)

	tests := []struct {
		name         string
		goos         string
		wantBinary   string
		wantErr      bool
		wantNotFound bool
	}{
		{name: "tar.gz verified and extracted", goos: "linux", wantBinary: "errortype"},
		{name: "zip verified and extracted on windows", goos: "windows", wantBinary: "errortype.exe"},
		{name: "checksum mismatch fails", goos: "darwin", wantErr: true},
		{name: "missing archive is not found", goos: "freebsd", wantErr: true, wantNotFound: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := newTestReleaseClient(t, files)
			installDir := t.TempDir()
			tgt := Target{GoOS: tt.goos, GoArch: "amd64"}

			err := client.DownloadBinary(t.Context(), tgt, "v0.0.14", installDir, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("downloadBinary() error = %v, wantErr %v", err, tt.wantErr)
			}

			if got := errors.Is(err, ErrNotFound); got != tt.wantNotFound {
				t.Errorf("errors.Is(err, errNotFound) = %v, want %v", got, tt.wantNotFound)
			}

			if tt.wantErr {
				return
			}

			data, readErr := os.ReadFile(filepath.Join(installDir, tt.wantBinary))
			if readErr != nil {
				t.Fatalf("expected extracted binary: %v", readErr)
			}

			if !bytes.Equal(data, testBinary) {
				t.Errorf("extracted content got %q, want %q", data, testBinary)
			}
		})
	}
}

func newTestReleaseClient(tb testing.TB, files map[string][]byte) ReleaseClient {
	tb.Helper()

	srv := httptest.NewTestServer(tb, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/releases/")

		data, ok := files[key]
		if !ok {
			http.NotFound(w, r)

			return
		}

		_, _ = w.Write(data)
	}))

	return ReleaseClient{
		BaseURL:    srv.URL + "/releases",
		HTTPClient: srv.Client(),
	}
}

func newNoDownloadClient(tb testing.TB) ReleaseClient {
	tb.Helper()

	srv := httptest.NewTestServer(tb, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tb.Errorf("unexpected download request: %s", r.URL.Path)
		w.WriteHeader(http.StatusForbidden)
	}))

	return ReleaseClient{
		BaseURL:    srv.URL + "/releases",
		HTTPClient: srv.Client(),
	}
}

// releaseFiles builds a release archive for goos/goarch plus a matching checksums.txt.
func releaseFiles(tb testing.TB, version, goos, goarch string) map[string][]byte {
	tb.Helper()

	archiveName := fmt.Sprintf("errortype_%s_%s.tar.gz", goos, goarch)
	archive := buildTarGzArchive(tb, "errortype", testBinary)

	if goos == "windows" {
		archiveName = fmt.Sprintf("errortype_%s_%s.zip", goos, goarch)
		archive = buildZipArchive(tb, "nested/errortype.exe", testBinary)
	}

	sum := sha256.Sum256(archive)

	return map[string][]byte{
		version + "/" + archiveName: archive,
		version + "/checksums.txt":  fmt.Appendf(nil, "%s  %s\n", hex.EncodeToString(sum[:]), archiveName),
	}
}

func buildTarGzArchive(tb testing.TB, name string, payload []byte) []byte {
	tb.Helper()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	hdr := &tar.Header{
		Name: name,
		Mode: 0o755,
		Size: int64(len(payload)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		tb.Fatalf("WriteHeader(%q): %v", name, err)
	}

	if _, err := tw.Write(payload); err != nil {
		tb.Fatalf("Write(%q): %v", name, err)
	}

	if err := tw.Close(); err != nil {
		tb.Fatalf("tar Close: %v", err)
	}

	if err := gz.Close(); err != nil {
		tb.Fatalf("gzip Close: %v", err)
	}

	return buf.Bytes()
}

func buildZipArchive(tb testing.TB, name string, payload []byte) []byte {
	tb.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	w, err := zw.Create(name)
	if err != nil {
		tb.Fatalf("zip Create(%q): %v", name, err)
	}

	if _, err := w.Write(payload); err != nil {
		tb.Fatalf("zip Write(%q): %v", name, err)
	}

	if err := zw.Close(); err != nil {
		tb.Fatalf("zip Close: %v", err)
	}

	return buf.Bytes()
}
