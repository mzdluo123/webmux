#!/bin/sh
set -eu
src=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
dst=$(mktemp -d)
trap 'rm -rf -- "$dst"' EXIT HUP INT TERM
python3 - "$src/pam_linux.go" "$dst/pam_bridge.c" <<'PY'
from pathlib import Path
import sys
bridge = Path(sys.argv[1]).read_text().split("/*\n",1)[1].split("\n*/",1)[0]
Path(sys.argv[2]).write_text("\n".join(line for line in bridge.splitlines() if not line.startswith("#cgo"))+"\n")
PY
${CC:-cc} -std=c11 -Wall -Wextra -Werror -I "$dst" "$src/testdata/pam_callback_fixture.c" -lpam -o "$dst/pam_callback"
"$dst/pam_callback"
${CC:-cc} -std=c11 -Wall -Wextra -Werror -I "$dst" "$src/testdata/pam_hooks_mock.c" -o "$dst/pam_hooks_mock"
"$dst/pam_hooks_mock"
