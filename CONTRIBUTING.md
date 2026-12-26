# Contributing Guide

Thank you for your interest in contributing to `opensubsonic-mcp`! We welcome contributions from everyone.

## Code of Conduct

Please be respectful, constructive, and considerate of others when participating in this project's discussions and development.

## Reporting Bugs

Before submitting a new issue, please search existing issues to see if the bug has already been reported. If you believe you have found a security vulnerability, please follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

When filing a bug report, please create an issue that includes:
- **A clear summary** of the problem.
- **Expected behavior**: What you expected to happen.
- **Observed behavior**: What actually happened.
- **Steps to reproduce**: Minimal step-by-step instructions to reproduce the issue.
- **Supporting details**:
  - Relevant logs, stack traces, or terminal output (**with secrets redacted** — please ensure you remove `OPENSUBSONIC_PASSWORD`, `OPENSUBSONIC_API_KEY`, and `*_FILE` contents).
  - Environment and system details (OS, architecture, Go and Nix versions, OpenSubsonic server type and version).

## Submitting Improvements (Pull Requests)

We gladly accept improvements, bug fixes, and feature enhancements via Pull Requests. See [DEVELOPMENT.md](DEVELOPMENT.md) for dev shell, build, and test commands.

To submit a pull request:
1. **Fork or branch**: Create a descriptive feature branch from `main`.
2. **Follow project guidelines**:
   - Adhere to formatting and linting standards (`gofmt`, `nixfmt` via `nix fmt` / `nix fmt -- --ci`, `golangci-lint`, and `nix flake check` — stage new files with `git add` first so Nix sees them).
   - Follow Test-Driven Development (TDD): cover changes with Go table-driven unit tests and stateful `internal/testfake` integration/E2E tests where appropriate.
   - Keep changes focused and minimal: avoid unnecessary refactorings or code movements.
   - Follow the [Elephant-Goldfish Model](https://github.com/google/elephant-goldfish-model): include updates to the design specification ([docs/designs/opensubsonic-mcp.md](docs/designs/opensubsonic-mcp.md)) whenever changes affect design, behavior, or interfaces.
   - Keep production builds pure Go (`CGO_ENABLED=0`) and send logs only to `stderr` via `log/slog` so `stdout` MCP JSON-RPC framing is preserved.
3. **Commit clearly**: Write meaningful commit messages explaining *why* the change was made.
4. **Open a PR**:
   - Provide a clear description of the problem solved or feature added.
   - Reference any relevant issue numbers.
   - Verify that all CI checks and tests pass (`go test -race ./...` and `nix flake check`).
