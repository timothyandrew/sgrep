#!/usr/bin/env bash
# Compare sgrep (AVX-512), sgrep --scalar, GNU grep, and ripgrep on the same
# corpus, all reading from stdin. Run on an AVX-512 host for the AVX path to
# be exercised; check with: ./sgrep --info
set -euo pipefail

cd "$(dirname "$0")/.."

CORPUS="${CORPUS:-bench/corpus.txt}"
PATTERN="${PATTERN:-needleneedle}"
SIZE_MB="${SIZE_MB:-1024}"

if [[ ! -f "$CORPUS" ]]; then
    echo "==> generating $SIZE_MB MB corpus at $CORPUS"
    mkdir -p "$(dirname "$CORPUS")"
    go run ./cmd/gencorpus -size "$SIZE_MB" -pattern "$PATTERN" > "$CORPUS"
fi

if [[ ! -x ./sgrep ]]; then
    echo "==> building ./sgrep"
    go build -o sgrep ./cmd/sgrep
fi

echo "==> impl info: $(./sgrep --info)"
echo "==> corpus: $(wc -c < "$CORPUS" | tr -d ' ') bytes, pattern=$PATTERN"
echo "==> sanity counts:"
printf '  grep   -c : %s\n' "$(grep -c "$PATTERN" "$CORPUS" || true)"
printf '  rg     -c : %s\n' "$(rg -c -F "$PATTERN" "$CORPUS" || true)"
printf '  sgrep     : %s\n' "$(./sgrep --advise=none "$PATTERN" "$CORPUS")"
printf '  sgrep -s  : %s\n' "$(./sgrep --advise=none --scalar "$PATTERN" "$CORPUS")"
echo

# All commands write the count to a real file instead of the hyperfine-default
# /dev/null, because GNU grep short-circuits when stdout is /dev/null and
# reports a fake ~1 ms time.
#
# sgrep is invoked with --advise=none so all four tools use the same mmap
# strategy (none of them issue MADV_HUGEPAGE), keeping the comparison
# apples-to-apples on the warm-cache scan. Drop --advise=none (or set
# --advise=hugepage explicitly) to see sgrep's cold-cache I/O advantage.
OUT=/tmp/sgrep_bench_out

hyperfine \
    --warmup 3 \
    --runs 10 \
    --export-markdown bench/results.md \
    -n "sgrep (AVX-512)" "./sgrep --advise=none '$PATTERN' '$CORPUS' > $OUT" \
    -n "sgrep (scalar)"  "./sgrep --advise=none --scalar '$PATTERN' '$CORPUS' > $OUT" \
    -n "grep -c"         "grep -c '$PATTERN' '$CORPUS' > $OUT" \
    -n "rg -c -F"        "rg -c -F '$PATTERN' '$CORPUS' > $OUT"
