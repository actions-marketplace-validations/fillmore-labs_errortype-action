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

// Command errortype-action implements the steps of the errortype GitHub and Forgejo action.
//
// Usage:
//
//	errortype-action install   resolve the version, install a release binary, and write step outputs
//	errortype-action run       run errortype and report its findings as workflow annotations
//
// Both subcommands are configured through the environment set up by action.yml.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"fillmore-labs.com/errortype-action/internal/forge"
	"fillmore-labs.com/errortype-action/internal/install"
	"fillmore-labs.com/errortype-action/internal/run"
)

func main() {
	var arg string
	if len(os.Args) == 2 {
		arg = os.Args[1]
	}

	var err error

	switch arg {
	case "install":
		err = install.Main(context.Background())
	case "run":
		err = run.Main(context.Background())
	default:
		err = fmt.Errorf("usage: %s install|run", os.Args[0])
	}

	if err != nil {
		code := 1

		var ec run.ExitError
		if errors.As(err, &ec) {
			err, code = ec.Err, ec.Code
		}

		if err != nil {
			_, _ = fmt.Fprintf(os.Stdout, "::error::%s\n", forge.EscapeMsg(err.Error()))
		}

		os.Exit(code)
	}
}
