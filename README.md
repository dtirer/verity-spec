# verity

CLI for linked-spec development: product behavior lives in linked markdown pages under `spec/`, every acceptance criterion has an ID, and every platform folder must have a test named with each ID it owns. verity defines the spec format ([CONVENTIONS.md](CONVENTIONS.md), embedded in the binary), scaffolds projects, and checks coverage.

## Install

```bash
go install github.com/dtirer/verity-spec/cmd/verity@v0.1.0
verity init notes-app            # spec/, verity.json, go.mod, CLAUDE.md, CI workflow
cd notes-app
go tool verity init-platform backend
```

`verity init` pins the version that ran it: it writes `tool` and `require` lines into the new project's `go.mod` and runs `go get -tool` to fill in `go.sum`. From then on, run it inside the project as `go tool verity <command>`, locally and in CI, so everyone uses the pinned version.

**Upgrade** a project with `go get -tool github.com/dtirer/verity-spec/cmd/verity@vX.Y.Z`, then `go tool verity sync` to regenerate the CI workflow and the generated CLAUDE.md blocks. Commit both; CI's `sync --check` catches a forgotten sync.

**Working on verity and a project together:** point the project at a checkout with `go mod edit -replace github.com/dtirer/verity-spec=../verity-spec`, and drop the replace before committing. `verity init --local-tool <path>` sets up a new project this way.

## Commands

```bash
verity init <dir>                               # new project: spec/, verity.json, go.mod (pins this version), CLAUDE.md, CI workflow
verity init-platform web                        # add a platform: folder, CLAUDE.md, CI job (--stack, --server/--client, --group)
verity check                                    # lint the spec
verity check --strict --against origin/main     # also: stale Used by is an error; no ID deleted or reused
verity check web                                # web/'s tests cover every criterion web owns; no orphans
verity check backend --results out.json --json report.json   # add pass/failing from test results
verity parity                                   # criterion × platform table; --results web=junit.xml; --format json
verity used-by [--write]                        # derived "Used by" lists
verity sync [--check]                           # regenerate CI workflow + generated CLAUDE.md blocks
verity pending [add|remove|prune] [IDs] [--platforms a,b]   # criteria a platform may lack for now
verity conventions                              # print the spec format
```

Exit codes: `0` OK, `1` check failed (or `sync --check` found stale files), `2` usage or setup error (no `verity.json`, unknown platform, missing platform folder). A missing results file is a warning: its tests show as not run.

`verity check <platform>` fails on:

- a criterion the platform owns with no test whose name starts with its ID, unless it is in the platform's `pending` list
- a pending criterion that has a test now (run `verity pending prune`)
- a test whose name starts with an ID that doesn't exist or is removed (orphan)
- a `[[link]]` that doesn't resolve, or any other spec or `verity.json` error
- with `--results`: a failing or not-run criterion (see "How results are matched" in CONVENTIONS.md)

Results: JUnit XML (Vitest, Jest, `node --test --test-reporter=junit`, Gradle, XCTest via `xcresultparser`) or `go test -json` output, as files or folders.

## Generated files

`verity sync` writes `.github/workflows/verity.yml` from `verity.json`, and the block between the `verity:generated` markers in the root and platform CLAUDE.md files. Text outside the markers is never touched. Upgrading verity and running `sync` brings existing projects up to date; CI runs `sync --check` so nobody forgets.

The workflow caches Go builds by what each job compiles: jobs that only run verity share one cache keyed on the root `go.mod` and `go.sum`; a Go platform's job has its own, which also hashes that platform's `go.mod` and `go.sum` if they exist. When dependencies change, the key changes, the job starts from the previous cache and saves a new one.

## Develop

```bash
gofmt -l . && go vet ./... && go test ./...
go build -o bin/verity ./cmd/verity && VERITY=$PWD/bin/verity testdata/demo-app/prove.sh
```

Standard library only. `internal/core` parses, lints and checks; `internal/scaffold` writes projects; `internal/core/testdata/fixtures` holds small spec folders (passing, missing-test, orphan-test, broken-link).

`testdata/demo-app` is a copy of the demo project (Go backend, TypeScript web; needs Node 22). `prove.sh` runs the end-to-end proof against the verity just built. After changing what `sync` generates, regenerate the copy with `go run ./cmd/verity sync --root testdata/demo-app`, or the proof's `sync --check` fails. CI (`.github/workflows/ci.yml`) runs all of this on every push and pull request.

The separate [demo-app](https://github.com/dtirer/demo-app) repo is a real consumer pinned to a release: its green CI shows the generated workflow runs on GitHub and the upgrade path works.

## Release

Tag `main` once CI is green: `git tag vX.Y.Z && git push origin vX.Y.Z`. Then upgrade demo-app to it as above.
