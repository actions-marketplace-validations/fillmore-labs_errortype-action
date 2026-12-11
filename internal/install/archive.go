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
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func verifyChecksum(archiveName string, data, checksums []byte) error {
	expected := ""

	for _, line := range bytes.Split(checksums, []byte{'\n'}) {
		fields := bytes.Fields(line)
		if len(fields) < 2 {
			continue
		}

		name := bytes.TrimPrefix(fields[1], []byte{'*'})
		if string(name) == archiveName {
			expected = strings.ToLower(string(fields[0]))
			break
		}
	}

	if expected == "" {
		return fmt.Errorf("checksums.txt does not contain an entry for %q", archiveName)
	}

	sum := sha256.Sum256(data)
	if actual := hex.EncodeToString(sum[:]); actual != expected {
		return fmt.Errorf("SHA-256 checksum mismatch for %s: got %s, want %s", archiveName, actual, expected)
	}

	return nil
}

func extractBinary(data []byte, zipFile bool, binName string, destPath string) error {
	r := bytes.NewReader(data)
	if zipFile {
		return extractFromZip(r, r.Size(), binName, destPath)
	}

	return extractFromTarGz(r, binName, destPath)
}

func extractFromTarGz(r io.Reader, binName string, destPath string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("open gzip stream: %w", err)
	}
	defer func() { _ = gz.Close() }()

	for tr := tar.NewReader(gz); ; {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}

		if hdr.Typeflag != tar.TypeReg {
			continue
		}

		if !isArchiveBinaryMatch(hdr.Name, binName) {
			continue
		}

		return writeExecutableFile(destPath, tr)
	}

	return fmt.Errorf("binary %q not found in tar.gz archive", binName)
}

func extractFromZip(r io.ReaderAt, size int64, binName string, destPath string) (rerr error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return fmt.Errorf("open zip archive: %w", err)
	}

	var match *zip.File

	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && isArchiveBinaryMatch(f.Name, binName) {
			match = f

			break
		}
	}

	if match == nil {
		return fmt.Errorf("binary %q not found in zip archive", binName)
	}

	rc, err := match.Open()
	if err != nil {
		return fmt.Errorf("open zip entry %q: %w", match.Name, err)
	}
	defer func() {
		if err := rc.Close(); err != nil && rerr == nil {
			rerr = err
		}
	}()

	return writeExecutableFile(destPath, rc)
}

func isArchiveBinaryMatch(entryName, binName string) bool {
	cleaned := path.Clean(strings.ReplaceAll(entryName, "\\", "/"))
	if strings.HasPrefix(cleaned, "..") || path.IsAbs(cleaned) {
		return false
	}

	return path.Base(cleaned) == binName
}

// writeExecutableFile writes the binary to a temporary file next to destPath and renames it into
// place, so an interrupted write never leaves a truncated binary that a later run would reuse.
func writeExecutableFile(destPath string, r io.Reader) error {
	f, err := os.CreateTemp(filepath.Dir(destPath), ".errortype-*")
	if err != nil {
		return fmt.Errorf("create binary %s: %w", destPath, err)
	}

	tmpPath := f.Name()

	defer func() {
		if f != nil {
			_ = f.Close()
		}

		_ = os.Remove(tmpPath) // fails harmlessly after a successful rename
	}()

	if _, copyErr := io.Copy(f, r); copyErr != nil {
		return fmt.Errorf("write binary %s: %w", destPath, copyErr)
	}

	if chmodErr := f.Chmod(0o755); chmodErr != nil { // #nosec:G302
		return fmt.Errorf("chmod binary %s: %w", destPath, chmodErr)
	}

	cf := f
	f = nil

	if closeErr := cf.Close(); closeErr != nil {
		return fmt.Errorf("write binary %s: %w", destPath, closeErr)
	}

	if renameErr := os.Rename(tmpPath, destPath); renameErr != nil {
		return fmt.Errorf("install binary %s: %w", destPath, renameErr)
	}

	return nil
}
