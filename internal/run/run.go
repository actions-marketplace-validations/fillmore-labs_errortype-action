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

// Package run runs errortype and turns its JSON output into workflow annotations.
package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"fillmore-labs.com/errortype-action/internal/forge"
)

type runner struct {
	binary      string
	version     string
	workingDir  string
	packages    []string
	test        bool
	recommended bool
	reporter    Reporter
}

// Main runs errortype as configured by the action's environment and reports its findings.
func Main(ctx context.Context) error {
	return Run(ctx, os.Stdout)
}

// Run reads the action's environment, executes errortype, and writes findings to w.
func Run(ctx context.Context, w io.Writer) error {
	r, err := runnerFromEnv()
	if err != nil {
		return err
	}

	return r.run(ctx, w)
}

func runnerFromEnv() (runner, error) {
	binary := os.Getenv("ERRORTYPE_BIN")
	if binary == "" {
		return runner{}, errors.New("ERRORTYPE_BIN is not set")
	}

	severity := envOrDefault("INPUT_SEVERITY", "error")
	switch severity {
	case "error", "warning", "notice":
	default:
		return runner{}, fmt.Errorf("invalid severity %q: expected one of error, warning, notice", severity)
	}

	packages := strings.Fields(os.Getenv("INPUT_PACKAGES"))
	if len(packages) == 0 {
		packages = []string{"./..."}
	}

	workspace := forge.Env("WORKSPACE")
	if workspace == "" {
		workspace, _ = os.Getwd()
	}

	r := runner{
		binary:     binary,
		version:    os.Getenv("ERRORTYPE_VERSION"),
		workingDir: envOrDefault("INPUT_WORKING_DIRECTORY", "."),
		packages:   packages,
		test:       true,
		reporter: Reporter{
			Workspace:   workspace,
			Severity:    severity,
			FailOnError: true,
			Annotations: !forge.IsForgejo(),
		},
	}

	for _, b := range [...]struct {
		env  string
		name string
		dst  *bool
	}{
		{"INPUT_TEST", "test", &r.test},
		{"INPUT_RECOMMENDED", "recommended", &r.recommended},
		{"INPUT_FAIL_ON_ERROR", "fail-on-error", &r.reporter.FailOnError},
	} {
		if err := parseBoolEnv(b.env, b.name, b.dst); err != nil {
			return runner{}, err
		}
	}

	if err := parseAnnotationsEnv("INPUT_ANNOTATIONS", &r.reporter.Annotations); err != nil {
		return runner{}, err
	}

	return r, nil
}

func envOrDefault(key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}

	return def
}

// args returns the errortype command line arguments.
func (r runner) args() []string {
	args := []string{"-json", "-test=" + strconv.FormatBool(r.test)}
	if r.recommended {
		args = append(args, "-recommended")
	}

	return append(args, r.packages...)
}

// startLine returns a concise one-line summary of the errortype invocation for CI logs.
func (r runner) startLine() string {
	var b strings.Builder

	b.WriteString("Running errortype")

	if r.version != "" {
		b.WriteByte(' ')
		b.WriteString(r.version)
	}

	if len(r.packages) > 0 {
		b.WriteString(" on ")
		b.WriteString(strings.Join(r.packages, " "))
	}

	if r.workingDir != "" && r.workingDir != "." {
		b.WriteString(" in ")
		b.WriteString(r.workingDir)
	}

	var flags []string
	if !r.test {
		flags = append(flags, "-test=false")
	}

	if r.recommended {
		flags = append(flags, "-recommended")
	}

	if len(flags) > 0 {
		b.WriteString(" (")
		b.WriteString(strings.Join(flags, ", "))
		b.WriteByte(')')
	}

	return b.String()
}

// run executes errortype, streaming its stderr, and reports the results to w.
func (r runner) run(ctx context.Context, w io.Writer) error {
	_, _ = fmt.Fprintln(w, r.startLine())

	cmd := exec.CommandContext(ctx, r.binary, r.args()...) // #nosec:G204
	cmd.Dir = r.workingDir
	cmd.Stderr = os.Stderr

	start := time.Now()
	out, err := cmd.Output()
	elapsed := time.Since(start)

	var exitCode int

	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return fmt.Errorf("run errortype: %w", err)
		}

		exitCode = ee.ExitCode()
	}

	return r.reporter.Report(w, out, exitCode, elapsed)
}

func parseBoolEnv(envVar, name string, dst *bool) error {
	val, ok := os.LookupEnv(envVar)
	if !ok || val == "" {
		return nil
	}

	b, err := strconv.ParseBool(val)
	if err != nil {
		return fmt.Errorf("invalid boolean value %q for %s: %w", val, name, err)
	}

	*dst = b

	return nil
}

func parseAnnotationsEnv(envVar string, dst *bool) error {
	val, ok := os.LookupEnv(envVar)
	if !ok || val == "" || val == "auto" {
		return nil
	}

	b, err := strconv.ParseBool(val)
	if err != nil {
		return fmt.Errorf("invalid value %q for annotations: expected auto, true, or false", val)
	}

	*dst = b

	return nil
}
