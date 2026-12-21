#!/bin/sh
# 在隔离库跑完整测试。相同代码块可能分别出现在多个测试二进制中，只计一次。
# 节点包的 sing-box 端到端测试需要 DTROS_SINGBOX 指向 sing-box 1.12 及以上可执行文件，未设置时 nodeagent 达不到 85%。
set -eu
all=$(go list ./internal/...)
packages=$(printf '%s\n' "$all" | grep -v '/platform/')
cover=$(printf '%s\n' "$packages" | paste -sd ,)
mkdir -p bin
# shellcheck disable=SC2086
go test -count=1 -tags=integration -timeout=5m -covermode=atomic -coverpkg="$cover" -coverprofile=bin/core.cover $packages ./tests
awk -v packages="$cover" '
NR == 1 { next }
{
    file = $1
    sub(/\/[^/]+:[0-9].*$/, "", file)
    if (!seen[$1]++) total[file] += $2
    if ($3 > 0 && !covered[$1]++) hit[file] += $2
}
END {
    n = split(packages, names, ",")
    for (i=1; i<=n; i++) {
        p = names[i]
        if (!total[p]) { print p, "missing"; failed=1; continue }
        printf "%-44s %4d/%4d %6.2f%%\n", p, hit[p], total[p], 100*hit[p]/total[p]
        if (100*hit[p] < 85*total[p]) failed=1
        count+=total[p]
        done+=hit[p]
    }
    if (count) printf "%-44s %4d/%4d %6.2f%%\n", "total", done, count, 100*done/count
    exit failed
}' bin/core.cover
