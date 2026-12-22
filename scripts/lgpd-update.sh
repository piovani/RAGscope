#!/usr/bin/env bash
# Downloads the compiled LGPD page from Planalto and, if the converted text differs
# from data/raw/lgpd.txt, overwrites data/sources/L13709.html and data/raw/lgpd.txt.
# Prints "changed=true" or "changed=false" on the last line (also written to $GITHUB_OUTPUT).
# The raw HTML is not compared: it varies by line endings without the law changing.
set -euo pipefail

url="https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# The site resets connections that send no User-Agent/Accept header.
curl -fsS --retry 3 --retry-delay 10 --retry-all-errors --max-time 60 \
  -A "Mozilla/5.0 (compatible; ragscope-lgpd-monitor)" -H "Accept: text/html" \
  -o "$tmp/page.html" "$url"

go build -o "$tmp/ragscope" ./cmd/ragscope
"$tmp/ragscope" convert "$tmp/page.html" "$tmp/lgpd.txt" >/dev/null

# Refuse to replace the corpus with an error page or a truncated download.
words="$(wc -w <"$tmp/lgpd.txt")"
if [ "$words" -lt 10000 ] || ! grep -q '13\.709' "$tmp/lgpd.txt"; then
  echo "converted text looks wrong ($words words); keeping the current corpus" >&2
  exit 1
fi

changed=false
if ! cmp -s "$tmp/lgpd.txt" data/raw/lgpd.txt; then
  changed=true
  cp "$tmp/page.html" data/sources/L13709.html
  cp "$tmp/lgpd.txt" data/raw/lgpd.txt
  sed -i.bak -E "s/saved on [0-9]{4}-[0-9]{2}-[0-9]{2}/saved on $(date -u +%F)/" data/README.md && rm -f data/README.md.bak
fi

echo "changed=$changed"
[ -z "${GITHUB_OUTPUT:-}" ] || echo "changed=$changed" >>"$GITHUB_OUTPUT"
