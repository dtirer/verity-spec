# CLAUDE.md (verity)

- This folder is the `verity` CLI, module github.com/dtirer/verity-spec. It lives in the first project's `tools/verity/` for now and will move to its own `verity-spec` repo unchanged, so never import anything from outside this folder.
- CONVENTIONS.md is the spec format and is embedded in the binary; a change to it changes every project's rules, so keep the parser in `internal/core` in step with it.
- The generated CI workflow and CLAUDE.md blocks come from `internal/scaffold`. A change there reaches projects through `verity sync`.
- Standard library only.
- Run `gofmt -l .`, `go vet ./...` and `go test ./...` here before calling a task done.
- Every rule CONVENTIONS.md marks **(checked)** needs a test in `internal/core/core_test.go`; add a fixture folder under `internal/core/testdata/fixtures` for new failure kinds.
