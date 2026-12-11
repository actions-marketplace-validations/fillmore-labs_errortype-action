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

// Package forge contains helpers shared by GitHub and Forgejo Actions: workflow commands,
// runner environment lookup, and release download URL selection.
package forge

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

const (
	gitHubHost   = "https://github.com"
	codebergHost = "https://codeberg.org"
)

// ReleaseBaseURL returns the release asset download base URL for repo ("owner/name"),
// using Codeberg on Forgejo runners and GitHub otherwise.
func ReleaseBaseURL(repo string) string {
	host := gitHubHost
	if IsForgejo() {
		host = codebergHost
	}

	return host + "/" + strings.Trim(repo, "/") + "/releases/download"
}

// Env returns the runner variable FORGEJO_<name>, falling back to GITHUB_<name>.
func Env(name string) string {
	if val := os.Getenv("FORGEJO_" + name); val != "" {
		return val
	}

	return os.Getenv("GITHUB_" + name)
}

// IsForgejo reports whether the current environment is a Forgejo Actions runner.
func IsForgejo() bool {
	return os.Getenv("FORGEJO_ACTIONS") != "" || os.Getenv("FORGEJO_SERVER_URL") != ""
}

// KeyValue is a key=value pair.
type KeyValue struct {
	Key, Value string
}

// WriteOutputs appends key=value pairs to the runner's step output file (FORGEJO_OUTPUT or GITHUB_OUTPUT).
func WriteOutputs(pairs ...KeyValue) error {
	var buf bytes.Buffer

	for _, p := range pairs {
		if strings.ContainsAny(p.Key, "=\r\n") {
			return fmt.Errorf("output key %q contains invalid characters", p.Key)
		}

		if strings.ContainsAny(p.Value, "\r\n") {
			return fmt.Errorf("output %q contains a newline", p.Key)
		}

		fmt.Fprintf(&buf, "%s=%s\n", p.Key, p.Value)
	}

	return appendEnvFile("OUTPUT", buf.Bytes())
}

// AddPath appends dir to the runner's PATH file (FORGEJO_PATH or GITHUB_PATH).
func AddPath(dir string) error {
	if strings.ContainsAny(dir, "\r\n") {
		return fmt.Errorf("PATH entry %q contains a newline", dir)
	}

	return appendEnvFile("PATH", append([]byte(dir), '\n'))
}

func appendEnvFile(name string, data []byte) (rerr error) {
	path := Env(name)
	if path == "" {
		return fmt.Errorf("FORGEJO_%s / GITHUB_%s is not set", name, name)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err := f.Close(); err != nil && rerr == nil {
			rerr = err
		}
	}()

	_, err = f.Write(data)

	return err
}
