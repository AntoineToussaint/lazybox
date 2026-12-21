#!/bin/sh
# Launch the isolated bench using explicitly chosen local research tools.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
case "${1:-}" in
  web) exec make -C "$root" web ;;
  sample|runner) ;;
  *) echo "Usage: $0 web | {sample|runner} PROBE_DIR [RANKER.py [CONFIG.json]]" >&2; exit 2 ;;
esac
action=$1
shift
LAZYBOX_SILENT_COMMANDS=$(python3 - "$@" <<'PY'
import json
from pathlib import Path
import sys

if not 2 <= len(sys.argv) <= 4:
    sys.exit("Expected a probe directory and optional ranker and configuration")
probe = Path(sys.argv[1]).resolve(strict=True)
python = probe / ".venv/bin/python"
if not python.is_file():
    sys.exit("Run the probe setup before starting the demo")
commands = [[str(python), str((probe / "recognize.py").resolve(strict=True))]]
if len(sys.argv) >= 3:
    commands.append([sys.executable, str(Path(sys.argv[2]).resolve(strict=True))])
if len(sys.argv) == 4:
    commands[1].extend(["--config", str(Path(sys.argv[3]).resolve(strict=True))])
print(json.dumps(commands))
PY
)
export LAZYBOX_SILENT_COMMANDS
if [ "$action" = runner ]; then
  exec make -C "$root" run
fi
: "${LAZYBOX_TEST_SILENT_CLIP:?Set an absolute path to a public silent sample}"
: "${LAZYBOX_TEST_SILENT_EXCERPT:?Set an expected phrase}"
cd "$root/services/runner/code"
exec env GOMAXPROCS=1 node ../../../scripts/go-test-guard.mjs -count=1 -run '^TestSilent' ./internal/transport
