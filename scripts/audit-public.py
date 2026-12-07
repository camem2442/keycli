#!/usr/bin/env python3
"""Read-only, redacted screening of local Git history and downloaded releases."""
import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

# Candidates, not a complete secret detector. Never print matches or paths.
PATTERNS = {
    "age_identity": re.compile(rb"AGE-" + rb"SECRET-KEY-" + rb"[A-Z0-9]{20,}"),
    "github_token": re.compile(rb"(?:gh[pousr]_" + rb"|github_pat_)[A-Za-z0-9_]{20,}"),
    "api_token": re.compile(rb"sk" + rb"-[A-Za-z0-9_-]{20,}"),
    "private_key": re.compile(rb"-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----"),
    "aws_access_id": re.compile(rb"(?:AKIA|ASIA)[A-Z0-9]{16}"),
    "personal_path": re.compile(rb"/(?:Users|home)/[A-Za-z0-9_.-]+/"),
    "email": re.compile(rb"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}"),
}
NAME = re.compile(rb"^(?:\.env(?:\..*)?|id_(?:rsa|ed25519)|credentials(?:\..*)?|.+\.(?:pem|key|p12|pfx|kdbx|sqlite3?|db))$", re.I)
SAFE = re.compile(r"[A-Za-z0-9][A-Za-z0-9._+-]*\Z")
LIMIT = 32 * 1024 * 1024

def git(repo, *args):
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update(GIT_NO_LAZY_FETCH="1", GIT_TERMINAL_PROMPT="0",
               GIT_OPTIONAL_LOCKS="0", GIT_CONFIG_NOSYSTEM="1",
               GIT_CONFIG_GLOBAL=os.devnull)
    return ["git", "--no-replace-objects", "-C", str(repo), *args], env

def run(repo, *args, allowed=(0,)):
    command, env = git(repo, *args)
    result = subprocess.run(command, env=env, stdout=subprocess.PIPE,
                            stderr=subprocess.DEVNULL)
    if result.returncode not in allowed:
        raise ValueError("Git command failed")
    return result

def history(repo):
    if run(repo, "rev-parse", "--is-shallow-repository").stdout.strip() != b"false":
        raise ValueError("shallow repository")
    if run(repo, "config", "--get-regexp",
           r"^(extensions\.partialclone|remote\..*\.promisor)$",
           allowed=(0, 1)).returncode == 0:
        raise ValueError("partial/promisor repository")
    refs = run(repo, "for-each-ref", "--format=%(refname)").stdout.splitlines()
    if not refs:
        raise ValueError("no refs")
    fmt = run(repo, "rev-parse", "--show-object-format").stdout.strip()
    width = {b"sha1": 20, b"sha256": 32}.get(fmt)
    if not width:
        raise ValueError("unsupported object format")
    ids = run(repo, "rev-list", "--objects", "--all", "--no-object-names",
              "--missing=print").stdout.splitlines()
    if not ids or any(not re.fullmatch(rb"[0-9a-f]{%d}" % (width * 2), x) for x in ids):
        raise ValueError("missing or invalid object IDs")
    counts, hits = Counter(), Counter()
    with tempfile.TemporaryFile() as request:
        request.write(b"\n".join(sorted(set(ids))) + b"\n")
        request.seek(0)
        command, env = git(repo, "cat-file", "--batch")
        with subprocess.Popen(command, env=env, stdin=request, stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL) as process:
            assert process.stdout is not None
            for oid in sorted(set(ids)):
                parts = process.stdout.readline().split()
                if len(parts) != 3 or parts[0] != oid:
                    raise ValueError("missing or malformed object")
                kind, size = parts[1].decode("ascii"), int(parts[2])
                counts[kind] += 1
                if size > LIMIT:
                    counts["oversize"] += 1
                    for _ in range((size + 65535) // 65536):
                        process.stdout.read(min(size, 65536))
                        size -= min(size, 65536)
                    data = None
                else:
                    data = process.stdout.read(size)
                    if len(data) != size:
                        raise ValueError("short object")
                if process.stdout.read(1) != b"\n":
                    raise ValueError("invalid object separator")
                if data is None:
                    continue
                if kind == "tree":
                    pos = 0
                    while pos < len(data):
                        end = data.find(b"\0", pos)
                        if end < 0 or end + 1 + width > len(data):
                            raise ValueError("malformed tree")
                        entry = data[pos:end].split(b" ", 1)
                        if len(entry) != 2:
                            raise ValueError("malformed tree entry")
                        if NAME.fullmatch(entry[1]):
                            hits["sensitive_filename"] += 1
                        pos = end + 1 + width
                elif kind in ("blob", "commit", "tag"):
                    for label, pattern in PATTERNS.items():
                        if pattern.search(data):
                            hits[label] += 1
                else:
                    raise ValueError("unsupported object type")
            if process.stdout.read(1) or process.wait():
                raise ValueError("incomplete object stream")
    return {"refs": len(refs), "objects": dict(counts), "candidate_objects_or_entries": dict(hits),
            "complete_for_local_reachable_objects": not counts["oversize"]}

def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()

def releases(metadata, root):
    items = json.loads(metadata.read_text(encoding="utf-8"))
    if not isinstance(items, list) or not items:
        raise ValueError("expected release metadata array")
    seen, checked, hits = set(), 0, Counter()
    for item in items:
        tag = item["tag_name"]
        if not SAFE.fullmatch(tag) or tag in seen or item.get("draft"):
            raise ValueError("invalid release tag")
        seen.add(tag)
        directory = root / tag
        if not directory.is_dir() or directory.is_symlink():
            raise ValueError("missing or linked release directory")
        assets = {}
        for asset in item["assets"]:
            name = asset["name"]
            if not SAFE.fullmatch(name) or name in assets:
                raise ValueError("invalid asset name")
            assets[name] = asset
        if "SHA256SUMS" not in assets or len(assets) < 2:
            raise ValueError("missing checksum manifest or binary")
        if set(assets) != {p.name for p in directory.iterdir()}:
            raise ValueError("asset set mismatch")
        observed = {}
        for name, asset in assets.items():
            path = directory / name
            if path.is_symlink() or not path.is_file() or path.stat().st_size != asset["size"]:
                raise ValueError("asset type or size mismatch")
            observed[name] = digest(path)
            if path.stat().st_size > LIMIT:
                raise ValueError("asset exceeds screening size limit")
            data = path.read_bytes()
            for label, pattern in PATTERNS.items():
                if pattern.search(data):
                    hits[label] += 1
            if asset.get("digest") != "sha256:" + observed[name]:
                raise ValueError("missing or mismatched API digest")
        sums = {}
        for line in (directory / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
            match = re.fullmatch(r"([a-fA-F0-9]{64}) [ *]([A-Za-z0-9][A-Za-z0-9._+-]*)", line)
            if not match or match[2] in sums:
                raise ValueError("invalid or duplicate checksum record")
            sums[match[2]] = match[1].lower()
        if sums != {k: v for k, v in observed.items() if k != "SHA256SUMS"}:
            raise ValueError("manifest and asset bytes disagree")
        checked += len(assets)
    return {"release_count": len(seen), "assets_verified_by_bytes": checked,
            "candidate_assets": dict(hits)}

def self_test():
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        repo = root / "repo"
        repo.mkdir()
        run(repo, "init", "-q")
        fixture = repo / "fixture.txt"
        fixture.write_bytes(b"ghp_" + b"A" * 36)
        run(repo, "add", "fixture.txt")
        run(repo, "-c", "user.name=Synthetic", "-c", "user.email=test@example.invalid",
            "commit", "-qm", "synthetic fixture")
        fixture.unlink()
        run(repo, "add", "-u")
        run(repo, "-c", "user.name=Synthetic", "-c", "user.email=test@example.invalid",
            "commit", "-qm", "delete synthetic fixture")
        report = history(repo)
        assert report["candidate_objects_or_entries"]["github_token"] == 1
        assert report["objects"]["commit"] == 2
        directory = root / "v0.test"
        directory.mkdir()
        binary = directory / "kc-test"
        binary.write_bytes(b"not an executable")
        sums = directory / "SHA256SUMS"
        sums.write_text(digest(binary) + "  kc-test\n", encoding="utf-8")
        meta = root / "releases.json"
        meta.write_text(json.dumps([{"tag_name": directory.name, "draft": False,
            "assets": [{"name": p.name, "size": p.stat().st_size,
                        "digest": "sha256:" + digest(p)} for p in (binary, sums)]}]),
            encoding="utf-8")
        assert releases(meta, root)["assets_verified_by_bytes"] == 2
        binary.write_bytes(b"x" * binary.stat().st_size)
        try:
            releases(meta, root)
        except ValueError:
            pass
        else:
            raise AssertionError("tampered asset accepted")
    print("audit-public: synthetic self-test passed")

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="mode", required=True)
    h = sub.add_parser("history")
    h.add_argument("repo", type=Path)
    r = sub.add_parser("releases")
    r.add_argument("metadata", type=Path)
    r.add_argument("root", type=Path)
    sub.add_parser("self-test")
    args = parser.parse_args()
    try:
        if args.mode == "self-test":
            self_test()
            return 0
        if args.mode == "history":
            report = history(args.repo)
            print(json.dumps(report, sort_keys=True))
            if not report["complete_for_local_reachable_objects"]:
                return 2
            return int(bool(report["candidate_objects_or_entries"]))
        report = releases(args.metadata, args.root)
        print(json.dumps(report, sort_keys=True))
        return int(bool(report["candidate_assets"]))
    except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError):
        # Do not expose filenames, source bytes, identifiers or subprocess output.
        print("audit-public: incomplete or inconsistent input; no clean verdict")
        return 2

if __name__ == "__main__":
    raise SystemExit(main())
