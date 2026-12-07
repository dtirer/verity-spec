# CLAUDE.md (verity)

- This repo is the `verity` CLI, module github.com/dtirer/verity-spec. Projects pin a tagged release with `go get -tool` and run it as `go tool verity`.
- CONVENTIONS.md is the spec format and is embedded in the binary; a change to it changes every project's rules, so keep the parser in `internal/core` in step with it.
- The generated CI workflow and CLAUDE.md blocks come from `internal/scaffold`. A change there reaches projects through `verity sync`.
- Standard library only.
- Run `gofmt -l .`, `go vet ./...` and `go test ./...` before calling a task done, and the end-to-end proof: `go build -o bin/verity ./cmd/verity && VERITY=$PWD/bin/verity testdata/demo-app/prove.sh`.
- After changing what `sync` generates, run `go run ./cmd/verity sync --root testdata/demo-app` and commit the result.
- Every rule CONVENTIONS.md marks **(checked)** needs a test in `internal/core/core_test.go`; add a fixture folder under `internal/core/testdata/fixtures` for new failure kinds.
