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

package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"fillmore-labs.com/errortype-action/internal/forge"
)

// Reporter formats errortype JSON output as workflow annotations or plain text
// and determines the step's exit error.
type Reporter struct {
	Workspace   string
	Severity    string
	FailOnError bool
	Annotations bool
}

// Report writes annotations or plain lines for errortype's JSON output and decides the step result.
func (r Reporter) Report(w io.Writer, toolOut []byte, exitCode int, elapsed time.Duration) error {
	// Parse the output even on a non-zero exit: when some packages fail to load,
	// errortype still reports results for the others.
	diags, failures, err := decodeAndDeduplicate(toolOut)
	if err != nil {
		// Show what the tool printed instead of JSON, typically a panic or usage message.
		_, _ = w.Write(toolOut)

		if exitCode != 0 {
			return ExitError{Code: exitCode, Err: fmt.Errorf("errortype exited with status %d", exitCode)}
		}

		return fmt.Errorf("parse errortype JSON output: %w", err)
	}

	var src sourceCache
	if !r.Annotations && len(diags) > 0 {
		src = make(sourceCache)
	}

	for _, d := range diags {
		if r.Annotations {
			writeAnnotation(w, r.Severity, r.Workspace, d)
		} else {
			writePlainLines(w, r.Workspace, src, d)
		}
	}

	for _, f := range failures {
		if r.Annotations {
			_, _ = fmt.Fprintf(w, "::error::%s\n", forge.EscapeMsg("errortype failed on "+f.pkg+": "+f.message))
		} else {
			_, _ = fmt.Fprintf(w, "%s: errortype failed: %s\n", f.pkg, f.message)
		}
	}

	var dur string
	if elapsed > 0 {
		dur = " (" + formatElapsed(elapsed) + ")"
	}

	switch {
	case len(diags) > 0:
		_, _ = fmt.Fprintf(w, "errortype: found %d issue(s)%s.\n", len(diags), dur)
	case len(failures) == 0 && exitCode == 0:
		_, _ = fmt.Fprintf(w, "errortype: no issues found%s.\n", dur)
	}

	// Failures to analyze are not findings, so they fail the step regardless of fail-on-error.
	switch {
	case len(failures) > 0:
		code := exitCode
		if code < 1 {
			code = 1
		}

		return ExitError{
			Code: code,
			Err:  fmt.Errorf("errortype could not analyze %d package(s)", len(failures)),
		}

	case exitCode != 0:
		return ExitError{Code: exitCode, Err: fmt.Errorf("errortype exited with status %d", exitCode)}

	case len(diags) > 0 && r.FailOnError:
		return ExitError{Code: 1}
	}

	return nil
}

func formatElapsed(d time.Duration) string {
	if d >= time.Second {
		return d.Round(100 * time.Millisecond).String()
	}

	return d.Round(time.Millisecond).String()
}

type diagnostic struct {
	Posn    string `json:"posn"`
	End     string `json:"end"`
	Message string `json:"message"`
	Related []struct {
		Posn    string `json:"posn"`
		Message string `json:"message"`
	} `json:"related"`
}

func (d diagnostic) compare(o diagnostic) int {
	pd, po := parsePosn(d.Posn, ""), parsePosn(o.Posn, "")
	if c := strings.Compare(pd.file, po.file); c != 0 {
		return c
	}

	if c := compareInt(pd.line, po.line); c != 0 {
		return c
	}

	if c := compareInt(pd.col, po.col); c != 0 {
		return c
	}

	return strings.Compare(d.Message, o.Message)
}

func compareInt(a, b uint64) int {
	if a < b {
		return -1
	}

	if a > b {
		return 1
	}

	return 0
}

type parsedPosn struct {
	file string
	line uint64
	col  uint64
}

func (p parsedPosn) String() string {
	switch {
	case p.line > 0 && p.col > 0:
		return p.file + ":" + strconv.FormatUint(p.line, 10) + ":" + strconv.FormatUint(p.col, 10)
	case p.line > 0:
		return p.file + ":" + strconv.FormatUint(p.line, 10)
	default:
		return p.file
	}
}

// analysisError is a package the analyzer failed to analyze.
type analysisError struct {
	pkg     string
	message string
}

func (a analysisError) compare(o analysisError) int {
	if c := strings.Compare(a.pkg, o.pkg); c != 0 {
		return c
	}

	return strings.Compare(a.message, o.message)
}

type analyzerResult struct {
	diags   []diagnostic
	failure string
}

func (r *analyzerResult) UnmarshalJSON(data []byte) error {
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '{' {
		var e struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}

		r.failure = e.Error
		if r.failure == "" {
			r.failure = "unknown analysis error"
		}

		return nil
	}

	return json.Unmarshal(data, &r.diags)
}

// decodeAndDeduplicate decodes the -json output of an analysis driver: a stream of
// {"package": {"analyzer": result}} objects, where result is either a list of diagnostics
// or {"error": "..."} when the analysis of that package failed.
func decodeAndDeduplicate(data []byte) ([]diagnostic, []analysisError, error) {
	type dedupKey struct {
		posn    string
		message string
	}

	seen := make(map[dedupKey]diagnostic)

	var failures []analysisError

	for dec := json.NewDecoder(bytes.NewReader(data)); ; {
		var pkgMap map[string]map[string]analyzerResult

		err := dec.Decode(&pkgMap)
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, nil, err
		}

		for pkgName, analyzers := range pkgMap {
			for _, res := range analyzers {
				if res.failure != "" {
					failures = append(failures, analysisError{pkg: pkgName, message: res.failure})

					continue
				}

				for _, d := range res.diags {
					key := dedupKey{posn: d.Posn, message: d.Message}
					if prev, ok := seen[key]; !ok || len(d.Related) > len(prev.Related) {
						seen[key] = d
					}
				}
			}
		}
	}

	result := make([]diagnostic, 0, len(seen))
	for _, d := range seen {
		result = append(result, d)
	}

	sort.Slice(result, func(i, j int) bool { return result[i].compare(result[j]) < 0 })

	sort.Slice(failures, func(i, j int) bool { return failures[i].compare(failures[j]) < 0 })

	failures = compact(failures)

	return result, failures, nil
}

// compact removes consecutive duplicates from s in place.
func compact(s []analysisError) []analysisError {
	out := s[:0]

	for _, e := range s {
		if len(out) == 0 || e != out[len(out)-1] {
			out = append(out, e)
		}
	}

	return out
}

// writeAnnotation emits one annotation per diagnostic. Related positions are appended to the
// message rather than emitted as annotations of their own, which would count against the
// per-step annotation limit and crowd out findings.
func writeAnnotation(w io.Writer, severity, workspace string, d diagnostic) {
	start := parsePosn(d.Posn, workspace)

	props := []string{
		"file=" + forge.EscapeProp(start.file),
	}
	if start.line > 0 {
		props = append(props, "line="+strconv.FormatUint(start.line, 10))
	}

	var (
		hasEnd bool
		end    parsedPosn
	)
	if start.line > 0 && d.End != "" {
		end = parsePosn(d.End, workspace)
		hasEnd = end.line >= start.line && end.file == start.file
	}

	if hasEnd {
		props = append(props, "endLine="+strconv.FormatUint(end.line, 10))
	}

	if (!hasEnd || end.line == start.line) && start.col > 0 {
		props = append(props, "col="+strconv.FormatUint(start.col, 10))

		if hasEnd && end.col >= start.col {
			props = append(props, "endColumn="+strconv.FormatUint(end.col, 10))
		}
	}

	var msg strings.Builder
	msg.WriteString(d.Message)

	for _, rel := range d.Related {
		msg.WriteByte('\n')
		msg.WriteString(parsePosn(rel.Posn, workspace).String())
		msg.WriteString(": ")
		msg.WriteString(rel.Message)
	}

	_, _ = fmt.Fprintf(w, "::%s %s::%s\n", severity, strings.Join(props, ","), forge.EscapeMsg(msg.String()))
}

type sourceCache map[string][]string

func (c sourceCache) line(rawFile, workspace string, lineNum uint64) (string, bool) {
	if c == nil || lineNum == 0 || rawFile == "" {
		return "", false
	}

	path := rawFile
	if !filepath.IsAbs(path) && workspace != "" {
		path = filepath.Join(workspace, path)
	}

	lines, ok := c[path]
	if !ok {
		data, err := os.ReadFile(path)
		if err != nil {
			c[path] = nil

			return "", false
		}

		lines = strings.Split(string(data), "\n")
		c[path] = lines
	}

	if lines == nil || lineNum > uint64(len(lines)) {
		return "", false
	}

	return strings.TrimSuffix(lines[lineNum-1], "\r"), true
}

func writePlainLines(w io.Writer, workspace string, src sourceCache, d diagnostic) {
	_, _ = fmt.Fprintf(w, "%s: %s\n", parsePosn(d.Posn, workspace), d.Message)
	writeSourceLine(w, src, workspace, d.Posn)

	for _, rel := range d.Related {
		_, _ = fmt.Fprintf(w, "%s: \t%s\n", parsePosn(rel.Posn, workspace), rel.Message)
		writeSourceLine(w, src, workspace, rel.Posn)
	}
}

func writeSourceLine(w io.Writer, src sourceCache, workspace, rawPosn string) {
	rawFile, startLine, startCol := splitPosn(rawPosn)

	srcLine, ok := src.line(rawFile, workspace, startLine)
	if !ok {
		return
	}

	num := strconv.FormatUint(startLine, 10)
	_, _ = fmt.Fprintf(w, "  %s | %s\n", num, srcLine)

	if startCol == 0 {
		return
	}

	var (
		startIdx = colOffset(startCol, len(srcLine))
		prefix   strings.Builder
	)

	for _, r := range srcLine[:startIdx] {
		if r == '\t' {
			prefix.WriteByte('\t')
		} else {
			prefix.WriteByte(' ')
		}
	}

	_, _ = fmt.Fprintf(w, "  %s | %s^\n", strings.Repeat(" ", len(num)), prefix.String())
}

func colOffset(col uint64, limit int) int {
	if col == 0 || limit <= 0 {
		return 0
	}

	if idx := col - 1; idx < uint64(limit) {
		return int(idx) // #nosec:G115 -- bounded by limit > 0
	}

	return limit
}

func parsePosn(raw, workspace string) parsedPosn {
	file, line, col := splitPosn(raw)

	return parsedPosn{
		file: RelPath(file, workspace),
		line: line,
		col:  col,
	}
}

func splitPosn(raw string) (file string, line, col uint64) {
	lastColon := strings.LastIndexByte(raw, ':')
	if lastColon <= 0 {
		return raw, 0, 0
	}

	tail, ok := parsePositive(raw[lastColon+1:])
	if !ok {
		return raw, 0, 0
	}

	prefix := raw[:lastColon]
	if prevColon := strings.LastIndexByte(prefix, ':'); prevColon > 0 {
		if line, ok := parsePositive(prefix[prevColon+1:]); ok {
			return prefix[:prevColon], line, tail
		}
	}

	return prefix, tail, 0
}

// RelPath returns p relative to workspace when p is inside it, otherwise p unchanged, with forward slashes.
func RelPath(p, workspace string) string {
	if workspace != "" {
		// filepath.Rel returns a clean path, so it leaves the workspace exactly when it starts with "..".
		if rel, err := filepath.Rel(workspace, p); err == nil &&
			rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}

	return filepath.ToSlash(p)
}

func parsePositive(s string) (uint64, bool) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return 0, false
	}

	return n, true
}
