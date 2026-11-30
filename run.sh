#!/usr/bin/env bash
# Chạy LN-ARC với biến môi trường trong .env (binary Go không tự đọc .env).
# Usage:
#   ./run.sh                 # chạy nền: nohup tự thêm, log vào ln-arc.log
#   ./run.sh -addr :9000     # thêm tham số khác cho ln-arc
set -euo pipefail
cd "$(dirname "$0")"

[ -x ./ln-arc ] || { echo "[run] Không tìm thấy ./ln-arc — hãy chạy ./build.sh trước" >&2; exit 1; }

# Nạp toàn bộ biến trong .env vào môi trường (set -a = export tự động).
if [ -f .env ]; then
	set -a
	# shellcheck disable=SC1091
	. ./.env
	set +a
fi

exec ./ln-arc "$@"
