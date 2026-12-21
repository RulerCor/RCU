"""Build portable RCU archives with a fixed, public file list."""

import argparse
import gzip
import hashlib
import io
import os
from pathlib import Path
import re
import shutil
import stat
import struct
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
TARGETS = (
    "windows-amd64", "windows-arm64", "linux-amd64", "linux-arm64",
    "linux-arm", "darwin-amd64", "darwin-arm64",
)
FILES = (
    "README.md", "README.en.md", "CHANGELOG.md", "LICENSE", "THIRD_PARTY.md",
    "docs/deployment.md", "docs/deployment.en.md", "docs/modules.md",
    "docs/modules.en.md", "docs/build.md", "deploy/rcu.service",
    "profiles/local.json", "profiles/windows.json", "profiles/linux.json", "profiles/hosts.json",
    "internal/rcu/catalog/rcfrp.json", "internal/rcu/catalog/rcproxy.json",
    "internal/rcu/catalog/rcremote.json", "schemas/plan.schema.json",
    "schemas/module.schema.json", "licenses/Go-LICENSE.txt", "internal/web/static/Saira-OFL.txt",
)
STATIC = ("Saira.ttf", "Saira-OFL.txt", "index.html", "mark.svg",
          "style.css", "app.js", "ui.js", "assembly.js", "icons.js")
VERSION = re.search(r'^const Version = "([0-9]+\.[0-9]+\.[0-9]+)"$',
                    (ROOT / "internal/rcu/types.go").read_text("utf-8"), re.M)[1]


def clean_sources(dst):
    for name in ["go.mod", "go.sum", *FILES, *("internal/web/static/" + f for f in STATIC)]:
        path = ROOT / name
        if path.is_symlink() or not path.is_file():
            raise ValueError(name)
        (dst / name).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(path, dst / name)
    for directory in ("cmd/rcu", "internal/rcu", "internal/core", "internal/web"):
        for file in (ROOT / directory).glob("*.go"):
            if file.is_symlink() or file.name.endswith("_test.go"):
                continue
            (dst / directory).mkdir(parents=True, exist_ok=True)
            shutil.copyfile(file, dst / directory / file.name)


def windows_resources(src, arch):
    """Use Windows SDK and MSVC from a Developer Command Prompt."""
    tools = [shutil.which(tool) for tool in ("rc.exe", "cvtres.exe")]
    if not all(tools):
        raise SystemExit("Put the Windows SDK rc.exe and MSVC cvtres.exe on PATH")
    work = src / "resources"
    work.mkdir(exist_ok=True)
    for file in ("app.rc", "rcu.ico", "app.manifest"):
        shutil.copyfile(ROOT / "packaging/windows" / file, work / file)
    (work / "version.h").write_text(
        '#define RCU_VERSION "' + VERSION + '"\n#define RCU_FILE_VERSION ' +
        VERSION.replace(".", ",") + ",0\n", encoding="ascii")
    machine = "x64" if arch == "amd64" else "arm64"
    obj = src / "cmd/rcu" / f"resource_windows_{arch}.syso"
    subprocess.run([tools[0], "/nologo", "/fo", "app.res", "app.rc"], cwd=work, check=True)
    subprocess.run([tools[1], "/nologo", "/machine:" + machine, "/out:" + str(obj),
                    "app.res"], cwd=work, check=True)
    # Recent MSVC emits an absolute @comp.id symbol for compiler metadata.
    # Go's internal COFF linker accepts it as a debug symbol. Keep symbol
    # indices, relocations and both .rsrc sections intact.
    data = bytearray(obj.read_bytes())
    start, count = struct.unpack_from("<II", data, 8)
    i = 0
    while i < count:
        offset = start + i * 18
        name, _, section, _, _, aux = struct.unpack_from("<8sIhHBB", data, offset)
        if name == b"@comp.id" and section == -1:
            struct.pack_into("<h", data, offset + 12, -2)
        i += 1 + aux
    obj.write_bytes(data)


def archive(path, prefix, files):
    if path.suffix == ".zip":
        with zipfile.ZipFile(path, "w") as z:
            for name, data, perm in files:
                info = zipfile.ZipInfo(prefix + "/" + name, (2000, 1, 1, 0, 0, 0))
                info.create_system = 3
                info.external_attr = (stat.S_IFREG | perm) << 16
                z.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
        with zipfile.ZipFile(path) as z:
            if z.testzip() or z.namelist() != [prefix + "/" + f[0] for f in files]:
                raise ValueError(path)
    else:
        with path.open("wb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as g:
            with tarfile.open(fileobj=g, mode="w", format=tarfile.USTAR_FORMAT) as tf:
                for name, data, perm in files:
                    info = tarfile.TarInfo(prefix + "/" + name)
                    info.size, info.mode = len(data), perm
                    tf.addfile(info, io.BytesIO(data))
        with tarfile.open(path) as tf:
            for member, (name, data, perm) in zip(tf.getmembers(), files, strict=True):
                if member.name != prefix + "/" + name or member.mode != perm or tf.extractfile(member).read() != data:
                    raise ValueError(member.name)


def build(src, target, resources):
    system, arch = target.split("-")
    env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0", GOWORK="off",
               GOARM="7", GOAMD64="v1", GOFLAGS="")
    if resources and system == "windows":
        windows_resources(src, arch)
    exe = "rcu.exe" if system == "windows" else "rcu"
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly",
                    "-ldflags=-s -w -buildid=", "-o", exe, "./cmd/rcu"],
                   cwd=src, env=env, check=True)
    platform = "linux-armv7" if target == "linux-arm" else target
    prefix = f"RCU-v{VERSION}-{platform}"
    path = src / (prefix + (".zip" if system == "windows" else ".tar.gz"))
    files = [(exe, (src / exe).read_bytes(), 0o755)]
    files += [(name, (src / name).read_bytes(), 0o644) for name in FILES]
    archive(path, prefix, files)
    return path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target", choices=TARGETS, action="append")
    parser.add_argument("--windows-resources", action="store_true",
                        help="embed Windows icon, version and application manifest")
    parser.add_argument("--out", default=str(ROOT / "dist"), type=Path)
    opt = parser.parse_args()
    out = opt.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="rcu-build-") as tmp:
        src = Path(tmp)
        clean_sources(src)
        results = []
        for target in dict.fromkeys(opt.target or TARGETS):
            print("Building", target, flush=True)
            results.append(build(src, target, opt.windows_resources))
        lines = []
        for path in sorted(results):
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            lines.append(f"{digest}  {path.name}\n")
            shutil.copyfile(path, out / path.name)
        (out / "SHA256SUMS").write_text("".join(lines), encoding="ascii", newline="\n")
        print("".join(lines), end="")


if __name__ == "__main__":
    main()
