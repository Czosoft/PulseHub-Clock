"""Upgrade an integrated Clock installation with python3 PulseHub-Clock.zip update."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
from zipfile import ZipFile

CLOCK = Path("plugins/clock")
CONFIG = CLOCK / "clock.json"
OVERRIDE = Path("compose.override.yaml")
SERVICES = ("clock", "clock-ptp")


def compose(*args, capture=False):
    return subprocess.run(["docker", "compose", *args], check=True,
                          stdout=subprocess.PIPE if capture else None).stdout


def read_config(*args):
    return json.loads(compose(*args, "config", "--format", "json", capture=True))


def encode(data):
    return (json.dumps(data, ensure_ascii=False, indent=2) + "\n").encode()


def enable_raw(raw):
    """Keep other services, formatting and comments intact."""
    lines = raw.decode().splitlines(keepends=True)
    hits = [i for i, line in enumerate(lines)
            if re.fullmatch(r" +['\"]?clock-ptp['\"]?: *(?:#.*)?", line.rstrip())]
    if len(hits) != 1:
        raise ValueError("无法定位唯一的 clock-ptp 服务")
    start = hits[0]
    indent = len(lines[start]) - len(lines[start].lstrip())
    for i in range(start + 1, len(lines)):
        line = lines[i]
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        if len(line) - len(line.lstrip()) <= indent:
            break
        match = re.fullmatch(r"( +)cap_add: *(.*)", line.rstrip())
        if not match:
            continue
        value = match[2].split("#", 1)[0].strip()
        if value.startswith("[") and value.endswith("]"):
            end = line.index("]")
            add = ", NET_RAW" if value[1:-1].strip() else "NET_RAW"
            lines[i] = line[:end] + add + line[end:]
        elif not value:
            lines.insert(i + 1, match[1] + "  - NET_RAW\n")
        else:
            raise ValueError("无法安全调整 clock-ptp 权限")
        return "".join(lines).encode()
    raise ValueError("未找到 clock-ptp 的 cap_add 配置")


def replace_file(path, data):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as out:
        tmp = Path(out.name)
        out.write(data)
    try:
        if path.exists():
            st = path.stat()
            if hasattr(os, "chown"):
                os.chown(tmp, st.st_uid, st.st_gid)
            os.chmod(tmp, st.st_mode & 0o777)
        else:
            os.chmod(tmp, 0o755 if path.suffix == ".sh" else 0o644)
        os.replace(tmp, path)
    finally:
        if tmp.exists():
            tmp.unlink()


def payload(archive):
    files = {}
    with ZipFile(archive) as z:
        for name in z.namelist():
            path = Path(name)
            if path == Path("pulsehub-clock.sh") or (
                    path.parent == CLOCK and path != CONFIG):
                files[path] = z.read(name)
    manifest = CLOCK / "plugin.json"
    info = json.loads(files[manifest])
    old = json.loads(manifest.read_bytes())
    if old["id"] != "clock" or info["id"] != "clock":
        raise ValueError("请检查插件 ID")
    for key in ("enabled", "overview"):
        if key in old:
            info[key] = old[key]
    files[manifest] = encode(info)
    return files


def restart():
    compose("up", "-d", "--no-deps", "--no-build", "--force-recreate", *SERVICES)


def upgrade(archive):
    for path in (Path("plugins"), CLOCK, CONFIG, CLOCK / "state", OVERRIDE):
        if path.is_symlink() or not path.exists():
            raise ValueError(f"请在已有 Clock 的 Hub-Docker 目录执行，检查 {path}")
    before = read_config()
    svc = before["services"]
    if (not all(k in svc for k in (*SERVICES, "hub")) or svc["clock"].get("ports")
            or svc["clock-ptp"].get("network_mode") != "host"
            or Path(svc["clock"]["build"]["context"]).resolve() != CLOCK.resolve()
            or svc["clock"]["image"] != svc["clock-ptp"]["image"]
            or any(v.get("image") == svc["clock"]["image"] for k, v in svc.items()
                   if k not in SERVICES)):
        raise ValueError("当前部署不是已接入 Hub 的独立 Clock 服务")
    files = payload(archive)
    cfg = json.loads(CONFIG.read_bytes())
    settings = CLOCK / "state/detection.json"
    detection = json.loads(settings.read_bytes())["Devices"] if settings.is_file() else {}
    need_raw = any(
        detection.get(f"{d['IP']}/{d.get('Domain', 0)}", {}).get("Direct") or
        ((d.get("PTPTransport") or "AUTO").upper() != "L4" and d.get("MonitorPTP") is not False)
        for d in cfg["Devices"]
    )
    caps = svc["clock-ptp"].get("cap_add", [])
    if need_raw and not {"NET_RAW", "CAP_NET_RAW", "ALL"}.intersection(caps):
        files[OVERRIDE] = enable_raw(OVERRIDE.read_bytes())
        # Verify that the effective project differs by exactly one capability.
        with tempfile.NamedTemporaryFile(dir=".", suffix=".yaml", delete=False) as candidate:
            candidate.write(files[OVERRIDE])
        try:
            after = read_config("-f", "compose.yaml", "-f", candidate.name)
        finally:
            Path(candidate.name).unlink()
        svc["clock-ptp"].setdefault("cap_add", []).append("NET_RAW")
        if after != before:
            raise ValueError("检测到其他服务可能发生变化，已取消更新")
    if any(p.is_symlink() or (p.exists() and not p.is_file()) for p in files):
        raise ValueError("更新目标含符号链接或非普通文件")
    backup = Path(tempfile.mkdtemp(prefix="clock-backup-", dir="."))
    print("Clock 备份目录", backup, flush=True)
    for p in set(files) | {OVERRIDE, CONFIG}:
        if p.is_file():
            dest = backup / p
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(p, dest)
    touched = []
    activating = False
    try:
        for path, data in files.items():
            replace_file(path, data)
            touched.append(path)
        if read_config() != before:
            raise ValueError("实际 Compose 配置与预检不符")
        compose("build", "clock")
        compose("run", "--rm", "--no-deps", "-T", "clock", "check")
        activating = True
        restart()
    except BaseException:
        print("更新未完成，正在恢复 Clock 文件", file=sys.stderr)
        for p in reversed(touched):
            saved = backup / p
            if saved.exists():
                replace_file(p, saved.read_bytes())
            else:
                p.unlink()
        if activating:
            compose("build", "clock")
            restart()
        raise
    compose("ps", *SERVICES)
    print("Clock 更新完成。请刷新页面，查看授时设备的实时报文。")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="只更新 Clock，保留其他服务和历史记录")
    parser.add_argument("action", choices=["update"])
    args = parser.parse_args()
    try:
        upgrade(sys.argv[0])
    except (OSError, ValueError, KeyError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Clock 更新失败，{exc}")
