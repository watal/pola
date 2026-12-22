# Contributing

Thank you for contributing to Pola PCE! Guidelines below.

## Creating Pull Requests

All updates must be reviewed via pull request.

## Creating Issues

If you have a bug report, feature request, or other question, please create an issue.
However, please refer to the [security policy](SECURITY.md)
for vulnerabilities.

## Development Workflow (Make)

This project uses Make for development tasks.

### Show Available Targets

```bash
make help
```

### Initial Setup

Go tools (golangci-lint, buf, actionlint, pinact, ...) are pinned in [tools/go.mod](tools/go.mod) and built on first use.
`make setup` installs the rest: ruff (through uv), markdownlint (through npm) and the `gh actions-lock` extension.
It requires Go, uv, npm and the [GitHub CLI](https://cli.github.com/) (logged in with `gh auth login`).

```bash
make setup
```

### Common Commands

```bash
# Build binaries (bin/pola, bin/polad)
make build

# Format, and apply automatic fixes (also updates actions and actions.lock)
make fmt
make fix

# Run every linter
make lint

# Verify generated files: protobuf code, go.mod tidiness, license reports
make check

# Run unit tests with the race detector in every Go module
make test

# Run unit tests and print a coverage summary
make test-coverage

# Same, then open the line-by-line report in a browser
make test-coverage-html

# Report lines this branch adds that no test exercises
make test-coverage-diff

# Coverage covers the main application packages under `cmd/`, `internal/`, and `pkg/`.
# Generated protobuf code under `api/` and standalone examples under `examples/` are excluded.

# Generate protobuf code
make proto

# Run go mod tidy in every Go module, then regenerate the license files
# (run after adding or updating dependencies)
make sync-deps

# Regenerate .github/workflows/actions.lock (run after adding or changing a `uses:` entry)
make actions-lock

# Run everything CI runs
make ci
```

### Test Coverage

CI checks **patch coverage**: what percentage of *new* lines your branch adds are exercised by tests (default 90% minimum). This is a better signal than total coverage changes.

To see what your branch would be flagged for:

```bash
make test-coverage-diff
```

It prints the offending lines and a summary:

```text
internal/gobgp/interface.go: uncovered added lines 122-123,185
diff coverage: 99.3% (2371/2388 changed instrumented lines covered since 318d86a86ef3)
```

Then use `make test-coverage-html` to see those lines in context.

> [!NOTE]
>
> * Comparison starts at the merge base of your branch and `DIFF_BASE` (default `origin/develop`) — the same changes a PR shows under "Files changed".
> * Coverage is measured against your working tree, not `HEAD`, so uncommitted changes to tracked files are included. Untracked files must be staged with `git add` to be included.
> * Only instrumented lines count (Go skips declarations, comments, blanks, closing braces).
> * Threshold is `DIFF_COVER_MIN` (default `90`). Override with `make test-coverage-diff DIFF_BASE=origin/develop DIFF_COVER_MIN=85`.

For untestable lines, mention it in the PR rather than working around the check.

### Scenario Tests

Scenario tests run with containerlab and pytest.

```bash
make test-scenario
```

You can pass extra pytest arguments:

```bash
make test-scenario PYTEST_ARGS='-k dynamic_path -s'
```

Run scenario tests in parallel:

```bash
make test-scenario-parallel
```

See [test/README.md](test/README.md) for details.

### Dependencies and GitHub Actions

* Workflows pin every action to a full commit SHA with its version in a trailing comment
  (`actions/checkout@<sha> # v7.0.1`); `make lint-workflows` checks this with pinact.
* [.github/workflows/actions.lock](.github/workflows/actions.lock) also records the commit, owner id and repository id
  of every action, including the actions they call in turn, and the runner executes the locked commit.
  Never edit it by hand: after adding or changing a `uses:` entry, run `make actions-lock`
  (`gh actions-lock` rewrites SHA pins to tags, so the target pins them back and re-keys the lockfile by SHA).
  CI fails if the lockfile does not match the workflows (`make lint-actions-lock`).
* The **Dependabot Sync** workflow finishes Dependabot PRs and pushes the result to the PR branch:
  * Go modules: Dependabot only updates the root `go.mod`, while `examples/` replaces `github.com/nttcom/pola` with `../`,
    so it runs `make sync-deps`.
  * GitHub Actions: it runs `make actions-lock` so the lockfile matches the new SHA pins.

  Maintainers store a fine-grained personal access token with *Contents* and *Workflows* read and write
  on this repository as the Dependabot secret `DEPENDABOT_PUSH_TOKEN`. Without it, CI does not re-run on the pushed
  commit, and lockfile updates cannot be pushed at all.

### Documentation

User-facing documentation lives only in [docs/](docs/) and is published from `develop` at <https://nttcom.github.io/pola/>.
Update it in the same pull request as the behavior it describes; see [docs/README.md](docs/README.md).

```bash
make docs-setup   # install dependencies (Hugo, Node.js 24 and Go required)
make docs-serve   # preview at http://localhost:1313/
make docs-build   # production build with the /pola/ base path, plus link check
```

### Building Docker Images

Run from the repository root. `make image` builds `pola:latest` using `build/package/Dockerfile`. `make image-debug` builds `pola:latest-debug` using `build/package/Dockerfile.debug`, which includes network tools, Vim, and Bash completion.

```bash
make image IMAGE=<image-name> TAG=<tag>
make image-debug IMAGE=<image-name> TAG=<tag>
```

To run an image, see [Installation](https://nttcom.github.io/pola/docs/user/installation/#container-image).

### Cleanup

```bash
make clean
```

### Notes

> [!NOTE]
>
> * The authoritative list of targets and behavior is in [Makefile](Makefile).
