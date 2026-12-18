"""Publish and restore verified analytical bundles through the R2 S3 API."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile

ALLOWED = re.compile(
    r"(normalized/geocables-latency-daily-[A-Za-z0-9]+\.(csv|manifest\.json)|"
    r"normalized/ripe-(ping|traceroute)-msm-[0-9]+-[A-Za-z0-9]+\.(jsonl|manifest\.json)|"
    r"analysis/([0-9]{8}|duckdb-coverage-[0-9]{8}|path-analysis|cross-source-comparison)\.json)"
)
SHA = re.compile(r"[0-9a-f]{64}")


def checksum(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def remote(*args):
    endpoint = os.environ["R2_ENDPOINT"]
    bucket = os.environ["R2_BUCKET"]
    if not re.fullmatch(r"https://[a-f0-9]{32}\.r2\.cloudflarestorage\.com", endpoint):
        raise ValueError("invalid R2 endpoint")
    if not re.fullmatch(r"[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]", bucket):
        raise ValueError("invalid bucket")
    subprocess.run(["aws", "--endpoint-url", endpoint, "--region", "auto",
                    "s3", "cp", "--only-show-errors", *[
                        str(arg).replace("{bucket}", bucket) for arg in args
                    ]], check=True)


def pack(root, bundle):
    files = sorted(p for p in root.rglob("*") if p.is_file()
                   and not p.is_symlink() and ALLOWED.fullmatch(p.relative_to(root).as_posix()))
    names = [p.relative_to(root).as_posix() for p in files]
    if not any(n.startswith("normalized/") and n.endswith(".csv") for n in names):
        raise ValueError("missing daily observations")
    if not any(re.fullmatch(r"analysis/[0-9]{8}\.json", n) for n in names):
        raise ValueError("missing analysis")
    if not any(n.startswith("analysis/duckdb-coverage-") for n in names):
        raise ValueError("missing coverage")
    if not any(n.endswith(".manifest.json") for n in names):
        raise ValueError("missing source manifest")
    with tarfile.open(bundle, "w:gz") as archive:
        for path, name in zip(files, names):
            archive.add(path, arcname=name, recursive=False)


def unpack(bundle, output):
    output.mkdir(parents=True, exist_ok=False)
    with tarfile.open(bundle, "r:gz") as archive:
        members = archive.getmembers()
        if not members or any(not m.isfile() or not ALLOWED.fullmatch(m.name) for m in members):
            raise ValueError("invalid bundle member")
        if len({m.name for m in members}) != len(members):
            raise ValueError("duplicate bundle member")
        if sum(m.size for m in members) > 5_000_000_000:
            raise ValueError("bundle exceeds extraction limit")
        archive.extractall(output, members=members, filter="data")


def fetch(sha, bundle):
    if not SHA.fullmatch(sha):
        raise ValueError("invalid snapshot digest")
    remote(f"s3://{{bucket}}/snapshots/{sha}/bundle.tar.gz", bundle)
    if checksum(bundle) != sha:
        raise ValueError("snapshot checksum mismatch")


def point(sha, directory):
    pointer = directory / "latest.json"
    pointer.write_text(json.dumps({"sha256": sha, "key": f"snapshots/{sha}/bundle.tar.gz"}) + "\n")
    remote(pointer, "s3://{bucket}/snapshots/latest.json")


def main():
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="command", required=True)
    publish = commands.add_parser("publish")
    publish.add_argument("root", type=Path)
    rollback = commands.add_parser("rollback")
    rollback.add_argument("sha")
    restore = commands.add_parser("restore")
    restore.add_argument("output", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        directory = Path(temp)
        bundle = directory / "bundle.tar.gz"
        if args.command == "publish":
            pack(args.root, bundle)
            sha = checksum(bundle)
            remote(bundle, f"s3://{{bucket}}/snapshots/{sha}/bundle.tar.gz")
            fetch(sha, directory / "verified.tar.gz")
            point(sha, directory)
        elif args.command == "rollback":
            fetch(args.sha, bundle)
            unpack(bundle, directory / "checked")
            point(args.sha, directory)
        else:
            pointer = directory / "latest.json"
            remote("s3://{bucket}/snapshots/latest.json", pointer)
            details = json.loads(pointer.read_text())
            sha = details["sha256"]
            if details["key"] != f"snapshots/{sha}/bundle.tar.gz":
                raise ValueError("invalid pointer")
            fetch(sha, bundle)
            unpack(bundle, args.output)


if __name__ == "__main__":
    main()
