#!/bin/sh
# LN-ARC supervisor script (Linux / macOS / Docker ENTRYPOINT)
#
# Usage:
#   ./start.sh                       Run in the foreground (Ctrl-C to stop)
#   nohup ./start.sh >ln-arc.log 2>&1 &   Run in the background
#   ./start.sh -addr :9000           Pass extra arguments through to ln-arc unchanged
#
# Run ln-arc and decide whether to restart it based on its exit code.
#
#   0      Normal user stop       → Exit the loop
#   2      Permanent failure      → Exit the loop (e.g. the listen port is already in use)
#   75     Restart requested      → Restart immediately (after "One-click Update" or "Rollback" in the UI)
#   Other  Crash                  → Restart with backoff (1→2→4… up to 60 seconds)
#
# Downloads, SHA256 verification, and binary replacement stay in Go to avoid duplicating critical
# logic in sh and bat. Replacing the executable with a broken binary would leave this script
# restarting it endlessly, requiring manual recovery. ln-arc handles verification and replacement
# at startup in the selfupdate package, keeping the script simple.
set -u

cd "$(dirname "$0")" || exit 1

# Load .env (same as run.sh) so credentials such as OPENAI_API_KEY are available.
# The Go binary itself does not read .env.
if [ -f .env ]; then
	set -a
	# shellcheck disable=SC1091
	. ./.env
	set +a
fi

BIN=./ln-arc
[ -x "$BIN" ] || { echo "[ln-arc] Executable not found: $BIN" >&2; exit 1; }

RESTART_CODE=75
MAX_DELAY=60

child=0
stopping=0

# Forward stop signals to ln-arc.
#
# Docker requires this: docker stop only sends SIGTERM to PID 1 (this script), not its child.
# Without forwarding, ln-arc cannot shut down gracefully and is forcibly killed with SIGKILL
# after 10 seconds, interrupting running tasks.
forward() {
	stopping=1
	if [ "$child" -ne 0 ]; then
		kill -TERM "$child" 2>/dev/null || true
	fi
}
trap forward INT TERM

delay=1
while :; do
	"$BIN" "$@" &
	child=$!

	# A signal interrupts wait with a status >128 while the child is still shutting down gracefully.
	# Wait again to get the child's actual exit code.
	wait "$child"
	code=$?
	if [ "$code" -gt 128 ]; then
		wait "$child"
		code=$?
	fi
	child=0

	if [ "$stopping" -eq 1 ]; then
		echo "[ln-arc] Stopped"
		exit 0
	fi

	case "$code" in
		0)
			echo "[ln-arc] Exited normally"
			exit 0
			;;
		2)
			# Permanent startup failure (for example the listen port is already in
			# use). Retrying cannot fix it and only repeats the error every backoff tick.
			echo "[ln-arc] Startup failed permanently; not restarting" >&2
			exit 2
			;;
		"$RESTART_CODE")
			# Update/rollback is ready: ln-arc replaces the binary at the next startup (see selfupdate.Bootstrap).
			echo "[ln-arc] Restart requested (applying the new version)…"
			delay=1
			;;
		*)
			echo "[ln-arc] Unexpected exit (code=$code); restarting in ${delay}s" >&2
			sleep "$delay"
			delay=$((delay * 2))
			[ "$delay" -gt "$MAX_DELAY" ] && delay=$MAX_DELAY
			;;
	esac
done
