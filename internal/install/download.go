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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Target identifies the target OS and architecture for release assets, defaulting to the host runtime.
type Target struct {
	GoOS   string // defaults to runtime.GOOS
	GoArch string // defaults to runtime.GOARCH
}

func (t Target) os() string {
	if t.GoOS != "" {
		return t.GoOS
	}

	return runtime.GOOS
}

func (t Target) arch() string {
	if t.GoArch != "" {
		return t.GoArch
	}

	return runtime.GOARCH
}
func (t Target) isWindows() bool { return t.os() == "windows" }

func (t Target) binaryName() string {
	if t.isWindows() {
		return "errortype.exe"
	}

	return "errortype"
}

func (t Target) archiveName() string {
	ext := "tar.gz"
	if t.isWindows() {
		ext = "zip"
	}

	return fmt.Sprintf("errortype_%s_%s.%s", t.os(), t.arch(), ext)
}

// DownloadBinary fetches the release archive for t, verifies it against
// the release's checksums.txt and extracts the binary into installDir.
func (c ReleaseClient) DownloadBinary(ctx context.Context, t Target, version, installDir string, log io.Writer) error {
	if log == nil {
		log = io.Discard
	}

	archiveName := t.archiveName()
	archiveURL := c.assetURL(version, archiveName)
	_, _ = fmt.Fprintf(log, "Downloading %s\n", archiveURL)

	archiveBytes, err := c.Fetch(ctx, version, archiveName, log)
	if err != nil {
		return fmt.Errorf("download archive %s: %w", archiveName, err)
	}

	checksumBytes, err := c.Fetch(ctx, version, "checksums.txt", log)
	if err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}

	if err := verifyChecksum(archiveName, archiveBytes, checksumBytes); err != nil {
		return err
	}

	if err := os.MkdirAll(installDir, 0o755); err != nil { // #nosec:G301
		return fmt.Errorf("create install dir: %w", err)
	}

	binName := t.binaryName()

	return extractBinary(archiveBytes, t.isWindows(), binName, filepath.Join(installDir, binName))
}
