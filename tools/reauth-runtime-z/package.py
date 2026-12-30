"""Collect a relocatable Python + Node + poxiao33/toSub2 runtime bundle without archive symlinks."""

import json
import platform
import shutil
import subprocess
import sys
from pathlib import Path

out = Path(sys.argv[1])
out.mkdir(parents=True, exist_ok=True)
shutil.copytree(
    "/usr/local/lib/python3.12",
    out / "python-root/lib/python3.12",
    symlinks=False,
    ignore=shutil.ignore_patterns("__pycache__", "*.pyc"),
)
(out / "python-root/bin").mkdir(parents=True)
shutil.copy2("/usr/local/bin/python3.12", out / "python-root/bin/python3")
shutil.copy2("/usr/local/bin/node", out / "node.bin")
shutil.copytree("/build/tosub2/src", out / "tosub2/src")
transport = out / "tosub2/src/tls-transport.mjs"
transport.write_text(
    transport.read_text().replace(
        "nodeCommand: process.execPath,",
        "nodeCommand: process.env.NODE_EXECUTABLE || process.execPath,",
    )
)
shutil.copytree("/build/tosub2/node_modules", out / "tosub2/node_modules", symlinks=False)
if Path("/build/tosub2/LICENSE").is_file():
    shutil.copy2("/build/tosub2/LICENSE", out / "tosub2/LICENSE")
for name in (
    "worker.py",
    "openai_codex_oauth_adapter.py",
    "openai_codex_login.mjs",
    "openai_codex_diagnostics.mjs",
):
    shutil.copy2(Path("/build") / name, out / name)

shutil.copy2("/etc/ssl/certs/ca-certificates.crt", out / "ca-certificates.crt")
lib = out / "lib"
lib.mkdir()
queue = [out / "node.bin", out / "python-root/bin/python3"]
queue += list((out / "python-root").rglob("*.so"))
seen = set()
while queue:
    path = queue.pop()
    real = path.resolve()
    if real in seen:
        continue
    seen.add(real)
    result = subprocess.run(["ldd", str(real)], capture_output=True, text=True, check=False)
    for line in result.stdout.splitlines():
        words = line.replace("=>", " ").split()
        dep = next((Path(w) for w in words if w.startswith("/") and Path(w).is_file()), None)
        if dep is None:
            continue
        target = lib / dep.name
        if not target.exists():
            shutil.copy2(dep.resolve(), target)
            queue.append(dep)

loader = next(lib.glob("ld-linux*.so.*"))
for name, binary in (("python", "python-root/bin/python3"), ("node", "node.bin")):
    script = out / name
    script.write_text(
        '#!/bin/sh\nset -eu\nroot=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)\n'
        'export PYTHONHOME="$root/python-root"\n'
        'export SSL_CERT_FILE="$root/ca-certificates.crt"\n'
        'export CURL_CA_BUNDLE="$root/ca-certificates.crt"\n'
        f'exec "$root/lib/{loader.name}" --library-path "$root/lib" "$root/{binary}" "$@"\n'
    )
    script.chmod(0o755)

manifest = {
    "tosub2_commit": "8548397e89bf80e508eda64a87e0d556d43abc84",
    "architecture": platform.machine(),
    "python": platform.python_version(),
    "node": subprocess.check_output(["node", "--version"], text=True).strip(),
}
(out / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
