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
	"bytes"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	. "fillmore-labs.com/errortype-action/internal/install"
)

func TestInstall(t *testing.T) {
	useFileProxy(t)

	release := releaseFiles(t, "v0.0.14", runtime.GOOS, runtime.GOARCH)

	wantBin := "errortype"
	if runtime.GOOS == "windows" {
		wantBin = "errortype.exe"
	}

	tests := []struct {
		name           string
		mode, version  string
		files          map[string][]byte
		wantVersion    string
		wantPhase      string
		wantNotice     bool
		forbidDownload bool
		wantErr        bool
	}{
		{
			name: "latest release installs binary", mode: "auto", version: "latest", files: release,
			wantVersion: "v0.0.14", wantPhase: "binary",
		},
		{
			name: "missing release assets fall back to source in auto mode", mode: "auto", version: "latest",
			wantVersion: "v0.0.14", wantPhase: "source", wantNotice: true,
		},
		{
			name: "missing release assets fail in binary mode", mode: "binary", version: "v0.0.14",
			wantErr: true,
		},
		{
			name: "branch builds from source", mode: "auto", version: "main",
			wantVersion: testPseudoVersion, wantPhase: "source", forbidDownload: true,
		},
		{
			name: "branch in binary mode fails", mode: "binary", version: "main",
			wantErr: true,
		},
		{
			name: "explicit source skips download", mode: "source", version: "v0.0.14",
			wantVersion: "v0.0.14", wantPhase: "source", forbidDownload: true,
		},
		{
			name: "release tag skips module proxy", mode: "source", version: "v9.9.9",
			wantVersion: "v9.9.9", wantPhase: "source", forbidDownload: true,
		},
		{
			name: "unknown branch fails", mode: "source", version: "no-such-branch",
			wantErr: true,
		},
		{
			name: "invalid install-mode fails", mode: "go-tool", version: "v0.0.14",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestReleaseClient(t, tt.files)
			if tt.forbidDownload {
				client = newNoDownloadClient(t)
			}

			var log bytes.Buffer

			in := Installer{
				BaseDir:   t.TempDir(),
				GoVersion: "go1.26.0",
				Client:    client,
				Log:       &log,
			}

			got, err := in.Install(t.Context(), tt.mode, tt.version)
			if (err != nil) != tt.wantErr {
				t.Fatalf("install() error = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.wantErr {
				return
			}

			if got.Version != tt.wantVersion || got.Phase != tt.wantPhase {
				t.Errorf("install() = %+v, want version %q, phase %q", got, tt.wantVersion, tt.wantPhase)
			}

			if got.InstallDir == "" || filepath.Dir(got.Binary) != got.InstallDir || filepath.Base(got.Binary) != wantBin {
				t.Errorf("unexpected install paths: dir=%q binary=%q", got.InstallDir, got.Binary)
			}

			if gotNotice := strings.Contains(log.String(), "::notice::"); gotNotice != tt.wantNotice {
				t.Errorf("notice printed = %v, want %v; log:\n%s", gotNotice, tt.wantNotice, log.String())
			}

			wantInstalled := "Installed errortype " + got.Version + " to " + got.InstallDir
			if gotInstalled := strings.Contains(log.String(), wantInstalled); gotInstalled != (got.Phase == "binary") {
				t.Errorf("installed log = %v, want %v; log:\n%s", gotInstalled, got.Phase == "binary", log.String())
			}

			if _, statErr := os.Stat(got.Binary); (statErr == nil) != (got.Phase == "binary") {
				t.Errorf("binary at %s: stat error %v, phase %s", got.Binary, statErr, got.Phase)
			}

			if got.Installed != (got.Phase == "binary") {
				t.Errorf("installed = %v in a fresh directory, phase %s", got.Installed, got.Phase)
			}
		})
	}

	t.Run("reuses downloaded binary and isolates install dirs by version and mode", func(t *testing.T) {
		var log bytes.Buffer

		in := Installer{
			BaseDir:   t.TempDir(),
			GoVersion: "go1.26.0",
			Client:    newTestReleaseClient(t, release),
			Log:       &log,
		}

		first, err := in.Install(t.Context(), "binary", "v0.0.14")
		if err != nil {
			t.Fatalf("first install() error = %v", err)
		}

		if !strings.Contains(log.String(), "Installed errortype v0.0.14 to ") {
			t.Errorf("expected install message in log, got %q", log.String())
		}

		log.Reset()

		in.Client = newNoDownloadClient(t)

		second, err := in.Install(t.Context(), "binary", "v0.0.14")
		if err != nil {
			t.Fatalf("second install() error = %v", err)
		}

		if log.Len() != 0 {
			t.Errorf("expected no log on binary reuse, got %q", log.String())
		}

		if second.InstallDir != first.InstallDir || second.Binary != first.Binary {
			t.Errorf("second install paths = (%q, %q), want (%q, %q)", second.InstallDir, second.Binary, first.InstallDir, first.Binary)
		}

		srcRes, err := in.Install(t.Context(), "source", "main")
		if err != nil {
			t.Fatalf("source install() error = %v", err)
		}

		if srcRes.InstallDir == first.InstallDir {
			t.Errorf("source installDir %q collided with binary installDir", srcRes.InstallDir)
		}

		if srcRes.Installed {
			t.Errorf("source install reported installed before any build")
		}

		// Simulate the source build step, then install again: the build is reused.
		if err := os.MkdirAll(srcRes.InstallDir, 0o755); err != nil { // #nosec:G301
			t.Fatal(err)
		}

		if err := os.WriteFile(srcRes.Binary, testBinary, 0o755); err != nil { // #nosec:G306
			t.Fatal(err)
		}

		srcAgain, err := in.Install(t.Context(), "source", "main")
		if err != nil {
			t.Fatalf("repeated source install() error = %v", err)
		}

		if log.Len() != 0 {
			t.Errorf("expected no log on source reuse, got %q", log.String())
		}

		if !srcAgain.Installed || srcAgain.Binary != srcRes.Binary {
			t.Errorf("repeated source install = %+v, want installed binary %q", srcAgain, srcRes.Binary)
		}
	})

	t.Run("sanitizes cache key", func(t *testing.T) {
		in := Installer{
			BaseDir:   t.TempDir(),
			GoVersion: "go1.26.0/rc1",
			Target:    Target{GoOS: "linux", GoArch: "amd64"},
			Client:    newNoDownloadClient(t),
		}

		res, err := in.Install(t.Context(), "source", "v0.0.14")
		if err != nil {
			t.Fatalf("Install() error = %v", err)
		}

		if want := "errortype-linux-amd64-go1.26.0-rc1-v0.0.14"; res.CacheKey != want {
			t.Errorf("CacheKey = %q, want %q", res.CacheKey, want)
		}
	})
}

const (
	modulePath        = "fillmore-labs.com/errortype"
	testPseudoVersion = "v0.0.15-0.20261201120000-abcdefabcdef"
)

// useFileProxy points the go command at a local module proxy serving releases v0.0.13 and v0.0.14
// and a "main" branch at testPseudoVersion. It ignores the user's go env file and private module
// settings, which could otherwise bypass the proxy and query the real repository.
// It also sets GOFLAGS=-mod=vendor, which resolveVersion must override.
func useFileProxy(tb testing.TB) {
	tb.Helper()

	if _, err := exec.LookPath("go"); err != nil {
		tb.Skip("go command not available")
	}

	root := tb.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(modulePath), "@v")

	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec:G301
		tb.Fatal(err)
	}

	files := [...]struct{ name, content string }{
		{"list", "v0.0.13\nv0.0.14\n"},
		{"main.info", `{"Version":"` + testPseudoVersion + `","Time":"2026-12-01T12:00:00Z"}`},
		{testPseudoVersion + ".info", `{"Version":"` + testPseudoVersion + `","Time":"2026-12-01T12:00:00Z"}`},
		{testPseudoVersion + ".mod", "module " + modulePath + "\n"},
		{"v0.0.13.info", `{"Version":"v0.0.13","Time":"2026-01-01T00:00:00Z"}`},
		{"v0.0.13.mod", "module " + modulePath + "\n"},
		{"v0.0.14.info", `{"Version":"v0.0.14","Time":"2026-02-01T00:00:00Z"}`},
		{"v0.0.14.mod", "module " + modulePath + "\n"},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.content), 0o644); err != nil { // #nosec:G306
			tb.Fatal(err)
		}
	}

	proxyURL := url.URL{Scheme: "file", Path: filepath.ToSlash(root)}
	if !strings.HasPrefix(proxyURL.Path, "/") {
		proxyURL.Path = "/" + proxyURL.Path // Windows drive letter
	}

	envs := [...]struct{ key, value string }{
		{"GOENV", "off"},
		{"GOPROXY", proxyURL.String()},
		{"GOPRIVATE", ""},
		{"GONOPROXY", ""},
		{"GONOSUMDB", ""},
		{"GOINSECURE", ""},
		{"GOSUMDB", "off"},
		{"GOMODCACHE", tb.TempDir()},
		{"GOTOOLCHAIN", "local"},
		{"GOFLAGS", "-mod=vendor"},
	}
	for _, e := range envs {
		tb.Setenv(e.key, e.value)
	}
}
