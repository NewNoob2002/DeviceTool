#!/bin/sh
# 运行前端测试，并确认确实执行了用例。
# npm test 的入口曾因参数写法失效（13a1310）；没有匹配到用例时不能当作通过。
set -eu

log=$(mktemp)
trap 'rm -f -- "$log"' EXIT
status=0
NO_COLOR=1 npm --prefix frontend test >"$log" 2>&1 || status=$?
cat "$log"
[ "$status" -eq 0 ] || exit "$status"
passed=$(sed -n 's/^.* pass \([0-9][0-9]*\)$/\1/p' "$log" | tail -n 1)
if [ "${passed:-0}" -eq 0 ]; then
    printf '%s\n' '前端测试没有执行任何用例。' >&2
    exit 1
fi
