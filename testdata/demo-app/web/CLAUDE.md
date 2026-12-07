<!-- verity:generated:begin. `verity sync` rewrites this block; edit outside it. -->
# CLAUDE.md (web)

- The spec is in ../spec. Conventions are in the root CLAUDE.md.
- This folder owns criteria tagged `owner: web`, or `owner: clients`.
- Where a criterion has a `web:` note, follow it.
- Before building a feature, read its page and follow every [[link]].
- Every criterion this folder owns must have a test whose name starts with its ID.
- Criteria listed under `pending.web` in verity.json are not built here yet. After adding a test for one, run `go tool verity pending prune`.
- Generate API types from ../spec/api/openapi.yaml; don't hand-write them.
- If the spec is ambiguous, stop and ask. Answers go into the spec, not only into code.
- Run `go tool verity check web` before calling a task done.
- CI: runs `npm run test:ci` here; it must write JUnit XML to `../verity-results/web.xml`.
<!-- verity:generated:end -->

## Platform notes

Hand-written. `verity sync` never changes anything outside the generated block above.
