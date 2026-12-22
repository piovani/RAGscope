#!/usr/bin/env bash
# Starts the MCP server image on stdio, does the initialize handshake and checks
# that the search_lgpd tool is listed. Usage: scripts/mcp-smoke.sh <image>
set -euo pipefail

image="${1:?usage: mcp-smoke.sh <image>}"

out="$(
  {
    printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}'
    printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
    printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
    sleep 5   # keep stdin open until both answers arrive
  } | timeout 90 docker run --rm -i "$image" || true
)"

echo "$out"
grep -q '"id":1' <<<"$out" || { echo "FAIL: no initialize response" >&2; exit 1; }
grep -q 'search_lgpd' <<<"$out" || { echo "FAIL: search_lgpd tool not listed" >&2; exit 1; }
echo "OK: MCP handshake works and search_lgpd is listed"
