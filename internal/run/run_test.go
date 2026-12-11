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

//go:build go1.24

package run_test

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	. "fillmore-labs.com/errortype-action/internal/run"
)

func TestReport(t *testing.T) {
	t.Parallel()

	const duplicateJSON = `{
  "example.com/pkg": {"errortype": [{"posn": "/ws/a,b:c/main.go:15:23", "end": "/ws/a,b:c/main.go:15:30", "message": "100% broken\nline2", "related": [{"posn": "/ws/a,b:c/types.go:4:6", "message": "defined here"}]}]},
  "example.com/pkg [example.com/pkg.test]": {"errortype": [{"posn": "/ws/a,b:c/main.go:15:23", "end": "/ws/a,b:c/main.go:15:30", "message": "100% broken\nline2"}]}
}`

	tests := []struct {
		name     string
		opts     Reporter
		toolOut  string
		exitCode int
		elapsed  time.Duration
		wantOut  string
		wantExit int
	}{
		{
			name:     "deduplicates diagnostics, escapes properties and messages, appends related positions",
			opts:     Reporter{Severity: "warning", Annotations: true},
			toolOut:  duplicateJSON,
			wantOut:  "::warning file=a%2Cb%3Ac/main.go,line=15,endLine=15,col=23,endColumn=30::100%25 broken%0Aline2%0Aa,b:c/types.go:4:6: defined here\nerrortype: found 1 issue(s).\n",
			wantExit: 0,
		},
		{
			name:     "plain output when annotations disabled and fails on error",
			opts:     Reporter{FailOnError: true},
			toolOut:  duplicateJSON,
			elapsed:  1420 * time.Millisecond,
			wantOut:  "a,b:c/main.go:15:23: 100% broken\nline2\na,b:c/types.go:4:6: \tdefined here\nerrortype: found 1 issue(s) (1.4s).\n",
			wantExit: 1,
		},
		{
			name: "position formats and trailing workspace slash",
			opts: Reporter{Workspace: "/ws/"},
			toolOut: `{"example.com/pkg": {"errortype": [` +
				`{"posn": "/ws/main.go:42", "message": "line only"},` +
				`{"posn": "/other/main.go:10:5", "message": "outside"},` +
				`{"posn": "/ws/go.mod", "message": "no pos"},` +
				`{"posn": "/ws/dir:+5", "message": "signed"}` +
				`]}}`,
			wantOut: "/other/main.go:10:5: outside\n" +
				"dir:+5: signed\n" +
				"go.mod: no pos\n" +
				"main.go:42: line only\n" +
				"errortype: found 4 issue(s).\n",
		},
		{
			name:     "empty json reports no issues",
			toolOut:  "{}\n",
			elapsed:  420*time.Millisecond + 300*time.Microsecond,
			wantOut:  "errortype: no issues found (420ms).\n",
			wantExit: 0,
		},
		{
			name:     "analysis error fails even without fail-on-error",
			opts:     Reporter{Annotations: true},
			toolOut:  "{\"example.com/broken\": {\"errortype\": {\"error\": \"analysis skipped: 50% done\"}}}\n{\"example.com/ok\": {\"errortype\": []}}",
			wantOut:  "::error::errortype failed on example.com/broken: analysis skipped: 50%25 done\n",
			wantExit: 1,
		},
		{
			name:     "non-zero exit still reports results of analyzed packages",
			toolOut:  `{"example.com/broken": {"errortype": {"error": "analysis skipped due to errors in package"}}, "example.com/pkg": {"errortype": [{"posn": "/ws/pkg/a.go:3:1", "message": "finding"}]}}`,
			exitCode: 1,
			wantOut:  "pkg/a.go:3:1: finding\nexample.com/broken: errortype failed: analysis skipped due to errors in package\nerrortype: found 1 issue(s).\n",
			wantExit: 1,
		},
		{
			name:     "unparseable output with non-zero exit keeps exit code",
			toolOut:  "panic: boom\n",
			exitCode: 3,
			wantOut:  "panic: boom\n",
			wantExit: 3,
		},
		{
			name:     "unparseable output with zero exit is shown and fails",
			toolOut:  "usage: errortype [flags]\n",
			wantOut:  "usage: errortype [flags]\n",
			wantExit: -1,
		},
		{
			name:     "tool failure propagates exit code",
			exitCode: 2,
			wantExit: 2,
		},
		{
			name:     "numeric sorting and multiline omits column properties",
			opts:     Reporter{Annotations: true},
			toolOut:  `{"example.com/pkg": {"errortype": [{"posn": "/ws/a.go:10:2", "end": "/ws/a.go:12:5", "message": "multiline"}, {"posn": "/ws/a.go:2:5", "end": "/ws/a.go:2:9", "message": "line2"}]}}`,
			wantOut:  "::error file=a.go,line=2,endLine=2,col=5,endColumn=9::line2\n::error file=a.go,line=10,endLine=12::multiline\nerrortype: found 2 issue(s).\n",
			wantExit: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rep := tt.opts
			rep.Workspace = cmp.Or(rep.Workspace, "/ws")
			rep.Severity = cmp.Or(rep.Severity, "error")

			var out bytes.Buffer

			err := rep.Report(&out, []byte(tt.toolOut), tt.exitCode, tt.elapsed)

			gotExit := 0
			if err != nil {
				gotExit = -1

				var ec ExitError
				if errors.As(err, &ec) {
					gotExit = ec.Code
				}
			}

			if gotExit != tt.wantExit {
				t.Errorf("exit code got %d, want %d (err=%v)", gotExit, tt.wantExit, err)
			}

			if out.String() != tt.wantOut {
				t.Errorf("output got:\n%s\nwant:\n%s", out.String(), tt.wantOut)
			}
		})
	}
}

func TestReportPlainSourceSnippets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fileBody string
		toolOut  string
		wantOut  string
	}{
		{
			name:     "single-line span with tabs and related line",
			fileBody: "package p\n\tvar errX *MyErr\n\tif errors.As(err, &errX) {",
			toolOut:  `{"example.com/p": {"errortype": [{"posn": "main.go:3:20", "end": "main.go:3:25", "message": "bad target", "related": [{"posn": "main.go:2:6", "end": "main.go:2:6", "message": "use value"}]}]}}`,
			wantOut: "main.go:3:20: bad target\n" +
				"  3 | \tif errors.As(err, &errX) {\n" +
				"    | \t                  ^\n" +
				"main.go:2:6: \tuse value\n" +
				"  2 | \tvar errX *MyErr\n" +
				"    | \t    ^\n" +
				"errortype: found 1 issue(s).\n",
		},
		{
			name:     "line-only position omits caret",
			fileBody: "package p\nvar x = 1\n",
			toolOut:  `{"example.com/p": {"errortype": [{"posn": "main.go:2", "message": "line only"}]}}`,
			wantOut: "main.go:2: line only\n" +
				"  2 | var x = 1\n" +
				"errortype: found 1 issue(s).\n",
		},
		{
			name:     "utf8 before column and crlf line ending",
			fileBody: "package p\r\n/* äöü */ foo()\r\n",
			// "/* äöü */ " is 10 runes and 13 bytes, so "foo" starts at col 14.
			toolOut: `{"example.com/p": {"errortype": [{"posn": "main.go:2:14", "message": "utf8"}]}}`,
			wantOut: "main.go:2:14: utf8\n" +
				"  2 | /* äöü */ foo()\n" +
				"    |           ^\n" +
				"errortype: found 1 issue(s).\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ws := t.TempDir()

			srcFile := filepath.Join(ws, "main.go")
			if err := os.WriteFile(srcFile, []byte(tt.fileBody), 0o600); err != nil {
				t.Fatalf("WriteFile(%q): %v", srcFile, err)
			}

			var out bytes.Buffer

			if err := (Reporter{Workspace: ws}).Report(&out, []byte(tt.toolOut), 0, 0); err != nil {
				t.Fatalf("Report() error = %v", err)
			}

			if out.String() != tt.wantOut {
				t.Errorf("output got:\n%s\nwant:\n%s", out.String(), tt.wantOut)
			}
		})
	}
}

// TestMain lets the test binary act as a fake errortype for TestRun.
func TestMain(m *testing.M) {
	if out, ok := os.LookupEnv("FAKE_ERRORTYPE_STDOUT"); ok {
		if argsFile := os.Getenv("FAKE_ERRORTYPE_ARGS_FILE"); argsFile != "" {
			wd, _ := os.Getwd()
			content := wd + "\n" + strings.Join(os.Args[1:], "\n") + "\n"
			_ = os.WriteFile(argsFile, []byte(content), 0o600)
		}

		_, _ = os.Stdout.WriteString(out)
		code, _ := strconv.Atoi(os.Getenv("FAKE_ERRORTYPE_EXIT"))
		os.Exit(code)
	}

	os.Exit(m.Run())
}

func TestRun(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skipf("cannot locate test binary: %v", err)
	}

	tmpDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(tmpDir, "sub"), 0o755); err != nil { // #nosec:G301
		t.Fatal(err)
	}

	t.Chdir(tmpDir)

	tests := []struct {
		name         string
		env          map[string]string
		wantStart    string
		wantFinding  string
		wantSubdir   string
		wantArgs     []string
		wantExitCode int
	}{
		{
			name:         "github defaults",
			env:          map[string]string{"ERRORTYPE_VERSION": "v0.0.14"},
			wantStart:    "Running errortype v0.0.14 on ./...\n",
			wantFinding:  "::error file=a.go,line=1,col=2::finding\n",
			wantArgs:     []string{"-json", "-test=true", "./..."},
			wantExitCode: 1,
		},
		{
			name:         "forgejo auto uses plain output",
			env:          map[string]string{"FORGEJO_ACTIONS": "true", "INPUT_ANNOTATIONS": "auto"},
			wantStart:    "Running errortype on ./...\n",
			wantFinding:  "a.go:1:2: finding\n",
			wantArgs:     []string{"-json", "-test=true", "./..."},
			wantExitCode: 1,
		},
		{
			name:         "forgejo explicit annotations",
			env:          map[string]string{"FORGEJO_ACTIONS": "true", "INPUT_ANNOTATIONS": "true"},
			wantStart:    "Running errortype on ./...\n",
			wantFinding:  "::error file=a.go,line=1,col=2::finding\n",
			wantArgs:     []string{"-json", "-test=true", "./..."},
			wantExitCode: 1,
		},
		{
			name: "explicit options",
			env: map[string]string{
				"ERRORTYPE_VERSION":       "v0.0.14",
				"INPUT_WORKING_DIRECTORY": "sub",
				"INPUT_PACKAGES":          "./a ./b",
				"INPUT_TEST":              "false",
				"INPUT_RECOMMENDED":       "true",
				"INPUT_SEVERITY":          "warning",
				"INPUT_FAIL_ON_ERROR":     "false",
				"INPUT_ANNOTATIONS":       "true",
			},
			wantStart:    "Running errortype v0.0.14 on ./a ./b in sub (-test=false, -recommended)\n",
			wantFinding:  "::warning file=a.go,line=1,col=2::finding\n",
			wantSubdir:   "sub",
			wantArgs:     []string{"-json", "-test=false", "-recommended", "./a", "./b"},
			wantExitCode: 0,
		},
		{
			name:         "propagates tool exit code",
			env:          map[string]string{"FAKE_ERRORTYPE_EXIT": "3", "INPUT_FAIL_ON_ERROR": "false"},
			wantStart:    "Running errortype on ./...\n",
			wantFinding:  "::error file=a.go,line=1,col=2::finding\n",
			wantArgs:     []string{"-json", "-test=true", "./..."},
			wantExitCode: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			argsFile := filepath.Join(t.TempDir(), "args.txt")

			setInputs(t, self, tt.env)
			t.Setenv("FAKE_ERRORTYPE_STDOUT", `{"example.com/pkg": {"errortype": [{"posn": "/ws/a.go:1:2", "message": "finding"}]}}`)
			t.Setenv("FAKE_ERRORTYPE_ARGS_FILE", argsFile)

			var (
				out     bytes.Buffer
				gotExit int
			)

			err := Run(t.Context(), &out)
			if err != nil {
				var ec ExitError
				if !errors.As(err, &ec) {
					t.Fatalf("Run() error = %v, want ExitError", err)
				}

				gotExit = ec.Code
			}

			if gotExit != tt.wantExitCode {
				t.Errorf("Run() exit code = %d, want %d (err=%v)", gotExit, tt.wantExitCode, err)
			}

			wantPrefix := tt.wantStart + tt.wantFinding + "errortype: found 1 issue(s) ("
			if gotOut := out.String(); !strings.HasPrefix(gotOut, wantPrefix) || !strings.HasSuffix(gotOut, ").\n") {
				t.Errorf("Run() output = %q, want prefix %q and timed summary", gotOut, wantPrefix)
			}

			rawArgs, readErr := os.ReadFile(argsFile)
			if readErr != nil {
				t.Fatalf("read recorded args: %v", readErr)
			}

			lines := strings.Split(strings.TrimSuffix(string(rawArgs), "\n"), "\n")
			if tt.wantSubdir != "" && filepath.Base(lines[0]) != tt.wantSubdir {
				t.Errorf("subprocess cwd = %q, want basename %q", lines[0], tt.wantSubdir)
			}

			if gotArgs := lines[1:]; !slices.Equal(gotArgs, tt.wantArgs) {
				t.Errorf("subprocess args = %v, want %v", gotArgs, tt.wantArgs)
			}
		})
	}

	errTests := []struct {
		name, key, val string
	}{
		{name: "missing binary env", key: "ERRORTYPE_BIN"},
		{name: "missing binary executable", key: "ERRORTYPE_BIN", val: filepath.Join(t.TempDir(), "missing")},
		{name: "invalid severity", key: "INPUT_SEVERITY", val: "fatal"},
		{name: "invalid test bool", key: "INPUT_TEST", val: "yes"},
		{name: "invalid annotations bool", key: "INPUT_ANNOTATIONS", val: "maybe"},
	}

	for _, tt := range errTests {
		t.Run(tt.name, func(t *testing.T) {
			setInputs(t, self, nil)
			t.Setenv(tt.key, tt.val)

			if err := Run(t.Context(), io.Discard); err == nil {
				t.Errorf("Run() succeeded, want error")
			}
		})
	}
}

func setInputs(tb testing.TB, bin string, vars map[string]string) {
	tb.Helper()

	for _, k := range [...]string{
		"ERRORTYPE_VERSION",
		"FAKE_ERRORTYPE_EXIT",
		"FORGEJO_ACTIONS",
		"FORGEJO_SERVER_URL",
		"FORGEJO_WORKSPACE",
		"INPUT_WORKING_DIRECTORY",
		"INPUT_PACKAGES",
		"INPUT_TEST",
		"INPUT_RECOMMENDED",
		"INPUT_SEVERITY",
		"INPUT_FAIL_ON_ERROR",
		"INPUT_ANNOTATIONS",
	} {
		tb.Setenv(k, "")
	}

	tb.Setenv("ERRORTYPE_BIN", bin)
	tb.Setenv("GITHUB_WORKSPACE", "/ws")

	for k, v := range vars {
		tb.Setenv(k, v)
	}
}
