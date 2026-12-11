# errortype-action

[![Test](https://github.com/fillmore-labs/errortype-action/actions/workflows/test.yaml/badge.svg?branch=main)](https://github.com/fillmore-labs/errortype-action/actions/workflows/test.yaml?query=branch%3Amain)
[![Codeberg Action](https://codeberg.org/fillmore-labs/errortype-action/badges/workflows/test.yaml/badge.svg?branch=main&label=%E2%9B%B0%20Codeberg)](https://codeberg.org/fillmore-labs/errortype-action/actions?workflow=test.yaml)
[![License](https://img.shields.io/badge/license-Apache--2.0-green)](https://www.apache.org/licenses/LICENSE-2.0)

GitHub and Forgejo Action for running the [errortype](https://fillmore-labs.com/errortype) Go static analyzer.

## Quick Start

```yaml
name: errortype
on: [push, pull_request]

jobs:
  errortype:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          persist-credentials: false
      - uses: actions/setup-go@v7
        with:
          go-version: stable
      - uses: fillmore-labs/errortype-action@v1
```

The action uses the Go toolchain on `PATH`. By default, it downloads the latest `errortype` release binary, uses
`.errortype.yaml` if present, and annotates findings inline on pull requests (or prints source snippets on Forgejo).

## Usage Patterns

### Pinned Version

```yaml
- uses: fillmore-labs/errortype-action@v1
  with:
    version: v0.0.13
```

### Configuration File (`ERRORTYPE_CONFIG`)

To point `errortype` at a non-default config file (resolved relative to `working-directory`), or to disable
`.errortype.yaml` auto-discovery completely, set `ERRORTYPE_CONFIG` in the step's `env`:

```yaml
- uses: fillmore-labs/errortype-action@v1
  env:
    ERRORTYPE_CONFIG: ci/errortype.yaml
```

Set `ERRORTYPE_CONFIG: ''` to ignore `.errortype.yaml` files and run with defaults.

### Advisory `-recommended` Warnings on Pull Requests

Keep `.errortype.yaml` as your strict CI gatekeeper, and optionally add a non-blocking second step to surface
exploratory `-recommended` checks as PR warnings without failing CI:

```yaml
- name: errortype
  uses: fillmore-labs/errortype-action@v1

- name: errortype (advisory)
  uses: fillmore-labs/errortype-action@v1
  with:
    recommended: true
    severity: warning
    fail-on-error: false
```

The advisory step runs only when the strict step passes.

### Install Mode

With the default `install-mode: auto`, release tags (including `latest`) use prebuilt release binaries, and branches or
commits such as `main` are built from source, with the build cached. Versions other than pinned release tags are
resolved through your `GOPROXY`.

Release binaries are checked against the release's `checksums.txt`. This catches corrupted downloads but does not
authenticate the release. Use `install-mode: source` to build through the Go module proxy and checksum database instead.
You also need source builds on Go tip or a newer Go release that the prebuilt binary does not support:

```yaml
- uses: fillmore-labs/errortype-action@v1
  with:
    install-mode: source
```

### Forgejo and Codeberg

On Forgejo / Codeberg, reference the action directly:

```yaml
- uses: https://codeberg.org/fillmore-labs/errortype-action@v1
```

Release binaries are downloaded anonymously: from Codeberg on Forgejo runners, from GitHub everywhere else. On Forgejo,
`annotations: auto` prints source snippets with carets, because Forgejo does not render annotations.

### Install Only (Custom Commands or `go vet -vettool`)

Set `install-only: true` to put `errortype` on `PATH` for custom scripts or `go vet -vettool`:

```yaml
- uses: fillmore-labs/errortype-action@v1
  with:
    install-only: true
- run: go vet -vettool="$(command -v errortype)" ./...
```

## Go Version

The action needs **Go 1.18 or later** on `PATH` (`install-mode: source` also needs a version that can build `errortype`
itself). Test and lint on a supported release:

```yaml
- uses: actions/setup-go@v7
  with:
    go-version: stable
```

Prefer this over `go-version-file: go.mod`. Newer toolchains honor the `go` directive in your `go.mod`
([Go 1 compatibility](https://go.dev/blog/compat)). Since [Go 1.27](https://go.dev/doc/go1.27#go-test), `go test` also
runs the [`stdversion`](https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/stdversion) check, which reports
standard library APIs newer than that directive. A supported release is also what your users most likely run.

You only need an older toolchain to exercise files with build constraints such as `//go:build !go1.22`. Add it to a
[matrix strategy](https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/run-job-variations#about-matrix-strategies)
and run the action only for the `stable` entry:

```yaml
strategy:
  matrix:
    go: ["stable", "1.20"]
    include:
      - go: "stable"
        lint: true
steps:
  # checkout and setup-go with go-version: ${{ matrix.go }}
  - run: go test ./...
  - uses: fillmore-labs/errortype-action@v1
    if: ${{ matrix.lint }}
```

## Inputs

| Input               | Default  | Description                                                                                          |
| ------------------- | -------- | ---------------------------------------------------------------------------------------------------- |
| `version`           | `latest` | Release tag (`v0.0.13`), `latest`, branch (`main`), or commit SHA                                    |
| `install-mode`      | `auto`   | `auto` (binary for release tags, source otherwise), `binary`, or `source`                            |
| `install-only`      | `false`  | Install `errortype` on `PATH` without running it                                                     |
| `working-directory` | `.`      | Directory in which to run `errortype`                                                                |
| `packages`          | `./...`  | Whitespace-separated package patterns to analyze                                                     |
| `test`              | `true`   | Analyze test files (`-test=true\|false`)                                                             |
| `recommended`       | `false`  | Enable `-recommended` checks (in addition to `.errortype.yaml` if present)                           |
| `severity`          | `error`  | Annotation severity for findings (`error`, `warning`, or `notice`); ignored when annotations are off |
| `fail-on-error`     | `true`   | Fail the step when diagnostics are found (packages that fail to load always fail)                    |
| `annotations`       | `auto`   | Workflow annotations (`auto`, `true`, or `false`); `auto` uses source snippets on Forgejo            |

## Outputs

| Output         | Description                                     |
| -------------- | ----------------------------------------------- |
| `version`      | Resolved `errortype` version                    |
| `install-mode` | Effective install mode used (`binary`/`source`) |

## License

Licensed under the Apache License 2.0. See [LICENSE](LICENSE) for details.
