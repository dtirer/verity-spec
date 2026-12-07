<!-- verity:generated:begin. `verity sync` rewrites this block; edit outside it. -->
# CLAUDE.md

Project-wide rules for agents. Each platform folder has its own CLAUDE.md on top of this.

## Where things are

- `spec/` is the source of truth for product behavior: `features/`, `components/`, `api/` (with `openapi.yaml`). No platform's code is.
- The spec format is defined by verity. Run `go tool verity conventions` and read it before writing or changing a spec page.
- `verity.json` lists the platforms. Now: `backend/` (go), `web/` (node, clients).

## Rules

- Read the feature page and every linked page, recursively, before writing code.
- Review the spec before building: list contradictions, gaps and questions, and stop for answers.
- Never decide an ambiguous behavior in code. Propose a criterion (or add the question to the page's `## Notes`) and wait for approval. Answers go into the spec, so every platform inherits them.
- Criterion IDs are never renumbered or reused. Retire one with `status: removed` (and `replaced_by:` if a new criterion takes its place).
- Criteria go only in `## Acceptance criteria` and `## Flow: ...` sections.
- One test per criterion minimum, named with its ID (`test('QP-3: ...')`, `TestQP3_...`, `test_QP3_...`), one ID per test, at the level the criterion's `level:` asks for.
- Build in order: API and backend, then components, then features.
- Backend changes stay compatible with client versions still in use.
- When a component changes, check every feature in its "Used by" list and report questions per consumer.
- After adding a criterion, run `go tool verity pending add <ID>` so platforms that don't implement it yet aren't blocked. The pending list in `verity.json` can only shrink.
- After editing spec pages, run `go tool verity used-by --write` and `go tool verity check --strict`.
- Run `go tool verity check <platform>` before calling any task done. A spec change and its implementations can land in one commit.
- Add a platform with `go tool verity init-platform <name>`. Don't edit `.github/workflows/verity.yml` or the generated blocks of CLAUDE.md files; change `verity.json` and run `go tool verity sync`.

## Reviewing a spec page

Prompt: "Read this page and every page it links to. List contradictions, missing cases, and questions." Build nothing. Write the answers into the spec as criteria.

## Reviewing tests

For a criterion and its test, describe a broken implementation that would still pass. If there is one, the test is hollow: rewrite it.
<!-- verity:generated:end -->

## Project notes

Hand-written. `verity sync` never changes anything outside the generated block above.
