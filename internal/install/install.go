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

// Package install resolves the requested errortype version and installs a verified
// release binary, or selects a source build when no binary applies.
package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"fillmore-labs.com/errortype-action/internal/forge"
)

const (
	modulePath  = "fillmore-labs.com/errortype"
	releaseRepo = "fillmore-labs/errortype"
)

var (
	// semverRe matches a Go module version: a semantic version with a "v" prefix.
	semverRe = regexp.MustCompile(
		`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)` +
			`(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

	// pseudoVersionRe matches Go module pseudo-versions (copied from golang.org/x/mod/module).
	pseudoVersionRe = regexp.MustCompile(
		`^v[0-9]+\.(0\.0-|\d+\.\d+-([^+]*\.)?0\.)\d{14}-[A-Za-z0-9]+(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)
)

var installModes = []string{"auto", "binary", "source"}

// Installer resolves errortype versions and installs release binaries or prepares source builds.
type Installer struct {
	BaseDir   string
	GoVersion string // defaults to runtime.Version()
	Target    Target
	Client    ReleaseClient
	Log       io.Writer // defaults to io.Discard
}

func (in Installer) logger() io.Writer {
	if in.Log == nil {
		return io.Discard
	}

	return in.Log
}

// Result describes the resolved version, install phase, paths, and cache key produced by Installer.Install.
type Result struct {
	Version    string
	Phase      string
	InstallDir string
	Binary     string
	CacheKey   string
	Installed  bool // the binary is already in place; a source build can be skipped
}

// Main installs errortype as configured by the action's environment, adds the install
// directory to the runner's PATH, and writes step outputs. Status messages and workflow commands go to stdout.
func Main(ctx context.Context) error {
	baseDir, err := installBaseDir()
	if err != nil {
		return err
	}

	in := Installer{
		BaseDir: baseDir,
		Client:  ReleaseClient{BaseURL: forge.ReleaseBaseURL(releaseRepo)},
		Log:     os.Stdout,
	}

	res, err := in.Install(ctx,
		envOrDefault("INPUT_INSTALL_MODE", "auto"),
		envOrDefault("INPUT_VERSION", "latest"),
	)
	if err != nil {
		return err
	}

	if err := forge.AddPath(res.InstallDir); err != nil {
		return err
	}

	return forge.WriteOutputs([]forge.KeyValue{
		{Key: "version", Value: res.Version},
		{Key: "phase", Value: res.Phase},
		{Key: "install-dir", Value: res.InstallDir},
		{Key: "binary", Value: res.Binary},
		{Key: "installed", Value: strconv.FormatBool(res.Installed)},
		{Key: "cache-key", Value: res.CacheKey},
		{Key: "os", Value: in.Target.os()},
		{Key: "arch", Value: in.Target.arch()},
	}...,
	)
}

func envOrDefault(key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}

	return def
}

// installBaseDir returns the directory errortype is installed under. Binaries found there are
// reused without verification, so it must not be shared with other users: RUNNER_TEMP is private
// to the job, and without it a fresh temporary directory is used.
func installBaseDir() (string, error) {
	if runnerTemp := os.Getenv("RUNNER_TEMP"); runnerTemp != "" {
		return filepath.Join(runnerTemp, "errortype-bin"), nil
	}

	return os.MkdirTemp("", "errortype-bin-")
}

func (in Installer) cacheKey(version string) string {
	goVersion := in.GoVersion
	if goVersion == "" {
		goVersion = runtime.Version()
	}

	return fmt.Sprintf("errortype-%s-%s-%s-%s",
		in.Target.os(), in.Target.arch(), sanitizeCachePart(goVersion), sanitizeCachePart(version))
}

// Install resolves version, selects binary or source mode, and installs a release binary when applicable.
func (in Installer) Install(ctx context.Context, mode, version string) (Result, error) {
	validMode := false

	for _, m := range installModes {
		if mode == m {
			validMode = true
			break
		}
	}

	if !validMode {
		return Result{}, fmt.Errorf("invalid install-mode %q: expected one of %s",
			mode, strings.Join(installModes, ", "))
	}

	resolved, err := resolveVersion(ctx, version)
	if err != nil {
		return Result{}, err
	}

	phase, err := choosePhase(mode, resolved)
	if err != nil {
		return Result{}, err
	}

	cacheKey := in.cacheKey(resolved)

	if phase == "binary" {
		res, binErr := in.installBinary(ctx, resolved, cacheKey)
		if binErr == nil || mode != "auto" || !errors.Is(binErr, ErrNotFound) {
			return res, binErr
		}

		// Expected while a tagged release is still a draft or not yet mirrored.
		msg := fmt.Sprintf("No prebuilt errortype binary for %s, building from source: %v", resolved, binErr)
		_, _ = fmt.Fprintf(in.logger(), "::notice::%s\n", forge.EscapeMsg(msg))
	}

	return in.sourceResult(resolved, cacheKey), nil
}

// installBinary installs the release binary into a per-version directory, reusing an earlier download.
func (in Installer) installBinary(ctx context.Context, version, cacheKey string) (Result, error) {
	dir := filepath.Join(in.BaseDir, "binary-"+sanitizeCachePart(version))
	binary := filepath.Join(dir, in.Target.binaryName())

	if !isRegularFile(binary) {
		if err := in.Client.DownloadBinary(ctx, in.Target, version, dir, in.logger()); err != nil {
			return Result{}, err
		}

		_, _ = fmt.Fprintf(in.logger(), "Installed errortype %s to %s\n", version, dir)
	}

	return Result{
		Version:    version,
		Phase:      "binary",
		InstallDir: dir,
		Binary:     binary,
		CacheKey:   cacheKey,
		Installed:  true,
	}, nil
}

// sourceResult describes where the source build installs errortype. The directory is
// cached under cacheKey, and a binary from an earlier build in the same job is reused.
func (in Installer) sourceResult(version, cacheKey string) Result {
	dir := filepath.Join(in.BaseDir, cacheKey)
	binary := filepath.Join(dir, in.Target.binaryName())

	return Result{
		Version:    version,
		Phase:      "source",
		InstallDir: dir,
		Binary:     binary,
		CacheKey:   cacheKey,
		Installed:  isRegularFile(binary),
	}
}

func isRegularFile(name string) bool {
	fi, err := os.Stat(name)

	return err == nil && fi.Mode().IsRegular()
}

// isReleaseTag reports whether version is a tagged release, for which prebuilt binaries are published.
func isReleaseTag(version string) bool {
	return semverRe.MatchString(version) && !pseudoVersionRe.MatchString(version)
}

// choosePhase decides between installing a binary and building from source.
// installMode must be one of installModes.
func choosePhase(installMode, version string) (string, error) {
	switch installMode {
	case "binary":
		if !isReleaseTag(version) {
			return "", fmt.Errorf("install-mode binary requires a release tag, but version resolved to %s: "+
				"use install-mode auto or source", version)
		}

		return "binary", nil

	case "auto":
		if isReleaseTag(version) {
			return "binary", nil
		}

		return "source", nil

	case "source":
		return "source", nil

	default:
		return "", fmt.Errorf("use install-mode auto, binary or source; got %q", installMode)
	}
}

// resolveVersion resolves a version query ("latest", a branch, or a commit) to a module version
// using the Go toolchain, which honors GOPROXY, GOPRIVATE and similar settings.
// Release tags are returned unchanged, so pinned versions need no network access.
func resolveVersion(ctx context.Context, query string) (string, error) {
	if isReleaseTag(query) {
		return query, nil
	}

	// Run outside any module or workspace, so neither the user's go.mod nor go.work interferes.
	dir, err := os.MkdirTemp("", "errortype-resolve-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	target := modulePath + "@" + query

	cmd := exec.CommandContext(ctx, "go", "list", "-m", "-json", target) // #nosec:G204,G702
	cmd.Dir = dir
	// GOFLAGS=-mod=vendor, common in vendored repositories, rejects version queries.
	// An empty GOFLAGS would not override a value set with "go env -w", so set it explicitly.
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")

	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("resolve %s: %s", target, strings.TrimSpace(string(ee.Stderr)))
		}

		return "", fmt.Errorf("resolve %s: %w", target, err)
	}

	var info struct {
		Version string
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return "", fmt.Errorf("decode go list output for %s: %w", target, err)
	}

	if !semverRe.MatchString(info.Version) {
		return "", fmt.Errorf("resolve %s: unexpected version %q", target, info.Version)
	}

	return info.Version, nil
}

var cachePartEscaper = strings.NewReplacer(" ", "-", ",", "-", ":", "-", "/", "-", "\\", "-")

func sanitizeCachePart(s string) string {
	return cachePartEscaper.Replace(s)
}
