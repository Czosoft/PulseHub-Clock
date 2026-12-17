"""Build deployment assets from an explicit allowlist. Run with Python 3.9+."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
from zipfile import ZIP_DEFLATED, ZipFile

root = Path(__file__).resolve().parent
dist = root / "dist"
build = root / "build"
dist.mkdir(exist_ok=True)
build.mkdir(exist_ok=True)
plugin = "plugins/clock/"
files = {
    "compose.override.yaml": root / "compose.override.yaml",
    plugin + "clock.json": root / "clock.example.json",
}
for name in ["README.md", "LICENSE", "Dockerfile", ".dockerignore", "main.go",
             "go.mod", "profiles.go", "profiles_test.go", "probe.go", "ptp.go", "history.go", "ptp_test.go", "clock.js", "clock.css", "clock_test.go"]:
    files[plugin + name] = root / name

example = json.loads(files[plugin + "clock.json"].read_text(encoding="utf-8"))
if example["ShowPosition"] is not False or [d["IP"] for d in example["Devices"]] != ["填写设备内网IPv4"]:
    raise ValueError("Release requires a blank device template with positions disabled")

for arch in ("amd64", "arm64"):
    binary = build / ("clock-linux-" + arch)
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
                    "-o", str(binary), "."], cwd=root, check=True,
                   env=dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH=arch))
    files[plugin + binary.name] = binary

archive = dist / "PulseHub-Clock.zip"
with ZipFile(archive, "w", compression=ZIP_DEFLATED) as z:
    for dest, path in files.items():
        z.write(path, dest)
with ZipFile(archive) as z:
    if set(z.namelist()) != set(files) or z.testzip() is not None:
        raise ValueError("Invalid archive")
checksum = hashlib.sha256(archive.read_bytes()).hexdigest()
(dist / "SHA256SUMS").write_bytes(f"{checksum}  {archive.name}\n".encode("ascii"))
print(archive.name, checksum)
