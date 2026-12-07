#!/usr/bin/env bash
# End-to-end proof for verity on this project (made with `verity init` and `verity init-platform`).
# Runs what CI runs and asserts the expected outcome:
#   - generated files are current and the spec lints clean
#   - backend passes every criterion it owns
#   - web passes every criterion it owns, and parity shows both platforms at parity
#   - on a copy with QP-5's web test deleted, web fails with exactly that one error and parity shows the gap
#   - marking QP-5 pending in that copy makes web pass and parity show it as pending
set -uo pipefail
cd "$(dirname "$0")"
rm -rf verity-results && mkdir -p verity-results
fail() { echo "PROVE FAILED: $*" >&2; exit 1; }
# The pinned tool by default. verity-spec's own CI sets VERITY to the binary it just built.
verity() { if [ -n "${VERITY:-}" ]; then "$VERITY" "$@"; else go tool verity "$@"; fi; }

echo "== verity sync --check"
verity sync --check || fail "generated files are stale"

echo "== verity check --strict"
verity check --strict || fail "spec lint should pass"

echo "== tests"
(cd backend && go test -json ./... > ../verity-results/backend.json) || fail "backend tests failed"
(cd web && npm run --silent test:ci) || fail "web tests failed"

echo "== verity check backend"
verity check backend --results verity-results/backend.json || fail "backend should pass"

echo "== verity check web"
verity check web --results verity-results/web.xml --json verity-results/web.report.json || fail "web should pass"

echo "== verity parity"
verity parity --results backend=verity-results/backend.json --results web=verity-results/web.xml \
  | tee verity-results/parity.md
grep -q '| \*\*At parity (pass/owned)\*\* | 4/4 | 8/8 |' verity-results/parity.md || fail "both platforms should be at parity"

# The rest runs on a copy of the project with QP-5's web test deleted, so the real files are never touched.
echo "== copy without QP-5's web test: verity check web (expected to fail)"
copy=verity-results/missing-qp5
mkdir -p "$copy/web"
cp -R verity.json spec "$copy/" && cp -R web/test "$copy/web/"
perl -0pi -e 's/test\("QP-5:.*?\n\}\);\n//s' "$copy/web/test/quantity-picker.test.ts"
grep -q 'QP-5' "$copy/web/test/quantity-picker.test.ts" && fail "could not delete QP-5's test from the copy"
verity check web --root "$copy" 2> verity-results/web.err
code=$?
cat verity-results/web.err
[ "$code" -eq 1 ] || fail "web check should exit 1, got $code"
grep -q '^error: missing test: QP-5 ' verity-results/web.err || fail "expected 'missing test: QP-5'"
[ "$(grep -c '^error:' verity-results/web.err)" -eq 1 ] || fail "expected exactly one error"
verity parity --root "$copy" --platforms web | grep -q '| \*\*QP-5\*\* .* | ⚠️ missing |' \
  || fail "parity should show QP-5 missing on web"

echo "== copy: verity pending add QP-5"
verity pending add QP-5 --platforms web --root "$copy" || fail "pending add failed"
verity check web --root "$copy" || fail "web should pass with QP-5 pending"
verity parity --root "$copy" --platforms web | grep -q '| \*\*QP-5\*\* .* | ⏳ pending |' \
  || fail "parity should show QP-5 pending on web"

echo
echo "PROVED: backend and web at parity; without QP-5's test web fails on exactly that, and passes once QP-5 is pending."
