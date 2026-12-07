<!-- verity:generated:begin. `verity sync` rewrites this block; edit outside it. -->
# CLAUDE.md (backend)

- The spec is in ../spec. Conventions are in the root CLAUDE.md.
- This folder owns criteria tagged `owner: backend`.
- Where a criterion has a `backend:` note, follow it.
- Before building a feature, read its page and follow every [[link]].
- Every criterion this folder owns must have a test whose name starts with its ID.
- Criteria listed under `pending.backend` in verity.json are not built here yet. After adding a test for one, run `go tool verity pending prune`.
- Generate API types from ../spec/api/openapi.yaml; don't hand-write them.
- If the spec is ambiguous, stop and ask. Answers go into the spec, not only into code.
- Run `go tool verity check backend` before calling a task done.
- CI: runs `go test -json ./...` here.
<!-- verity:generated:end -->

## Platform notes

Hand-written. `verity sync` never changes anything outside the generated block above.
