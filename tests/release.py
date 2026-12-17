"""Verify the download set and the documentation inside every Hatch archive."""
from __future__ import annotations

import hashlib
import posixpath
import re
import sys
import tarfile
import zipfile
from pathlib import Path
from urllib.parse import unquote, urlsplit

ARCHIVES = {
    f"hatch_{system}_{machine}." + ("zip" if system == "windows" else "tar.gz")
    for system in ("darwin", "linux", "windows")
    for machine in ("amd64", "arm64")
}
REQUIRED = {
    "LICENSE", "NOTICES.txt", "README.md", "CONTRIBUTING.md", "ROADMAP.md", "docs/FEATURES.md",
    "docs/UPGRADING.md", "assets/brand/banner.svg", "assets/banner.gif",
    "examples/returns/README.md", "examples/returns/check.py", "examples/returns/build.sh",
    "examples/returns/accounting.go.example", "examples/returns/journal.go.example",
    "examples/returns/openapi.yaml", "examples/returns/schema.sql",
    "examples/settlement/build.sh", "tests/browser/testdata/versioned-inventory.yaml",
    "tests/browser/testdata/shipping.yaml",
}


def check(condition: bool, message: str) -> None:
    if not condition:
        raise ValueError(message)


def verify_guide(file: str, data: bytes, paths: set[str]) -> None:
    for link in re.findall(r'\]\(([^()\s]+)\)|(?:src|srcset)="([^"]+)"', data.decode()):
        raw = link[0] or link[1]
        url = urlsplit(raw)
        if url.scheme or url.netloc or not url.path:
            continue
        path = posixpath.normpath(posixpath.join(posixpath.dirname(file), unquote(url.path)))
        check(path in paths, f"{file} links to missing {path}")


def verify_archive(file: Path, pin: bytes) -> dict[str, bytes]:
    """Compare every non-executable file across operating systems."""
    if file.suffix == ".zip":
        with zipfile.ZipFile(file) as package:
            names = package.namelist()
            check("hatch.exe" in names, f"{file.name} lacks hatch.exe")
            files = {name: package.read(name) for name in names if name != "hatch.exe"}
    else:
        with tarfile.open(file) as package:
            names = package.getnames()
            for exe in ("hatch", "examples/returns/build.sh", "examples/settlement/build.sh"):
                check(package.getmember(exe).mode & 0o111, f"{file.name} cannot run {exe}")
            files = {name: package.extractfile(name).read() for name in names if name != "hatch"}
    check(len(names) == len(set(names)), f"{file.name} has duplicate entries")
    check(REQUIRED <= files.keys(), f"{file.name} lacks {REQUIRED - files.keys()}")
    check(b"go install " + pin in files["README.md"], "README and Starter pins differ")
    for component in (b"github.com/drblury/protoflow", b"github.com/drblury/apiweaver", b"js-yaml"):
        check(component in files["NOTICES.txt"], f"{file.name} lacks notices for {component!r}")
    paths = set(files)
    for name in files:
        paths.update(parent.as_posix() for parent in Path(name).parents)
    for name, data in files.items():
        if name.endswith(".md"):
            verify_guide(name, data, paths)
    print(f"{file.name} contains {len(files)} supporting files")
    return {name: hashlib.sha256(data).digest() for name, data in files.items()}


def verify(directory: Path) -> None:
    names: set[str] = set()
    for line in (directory / "checksums.txt").read_text().splitlines():
        digest, name = line.split()
        check(re.fullmatch(r"[a-zA-Z0-9._~-]+", name) and name not in names, f"Bad filename {name}")
        actual = hashlib.sha256((directory / name).read_bytes()).hexdigest()
        check(digest == actual, f"Checksum mismatch for {name}")
        names.add(name)
    check(ARCHIVES <= names and len(names) == 11, f"Unexpected download set {names}")
    for suffix in ("_amd64.deb", "_arm64.deb", ".aarch64.rpm", ".x86_64.rpm", "hatch-start.html"):
        check(sum(name.endswith(suffix) for name in names) == 1, f"Expected one {suffix} download")
    page = (directory / "hatch-start.html").read_bytes()
    pins = set(re.findall(rb"github\.com/drblury/hatch/cmd/hatch@v[\w.-]+", page))
    check(len(pins) == 1, "Expected one CLI version in Starter")
    pin = pins.pop()
    expected = None
    for name in sorted(ARCHIVES):
        files = verify_archive(directory / name, pin)
        if expected is None:
            expected = files
        check(files == expected, f"{name} contains different guides or assets")
    print(f"Verified {len(names)} downloads and {pin.decode()}")


if __name__ == "__main__":
    verify(Path(sys.argv[1]) if len(sys.argv) > 1 else Path("dist/packages"))
