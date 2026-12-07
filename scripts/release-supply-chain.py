#!/usr/bin/env python3
"""Generate release supply-chain artifacts offline: CycloneDX SBOM and notices.

The component list comes from the released binaries themselves (`go version -m`),
so the SBOM describes what is actually shipped rather than the full test graph of
the module set. License text is read from the local module cache; nothing is
fetched. No third-party tool, no CGO, and no secret values are printed.
"""
import argparse
import hashlib
import json
import re
import subprocess
import sys
import tempfile
from pathlib import Path

SPDX_MARKERS = (
    ("MIT", ("Permission is hereby granted, free of charge",)),
    ("Apache-2.0", ("Apache License", "Version 2.0")),
    ("MPL-2.0", ("Mozilla Public License Version 2.0",)),
    ("ISC", ("Permission to use, copy, modify", "distribute this software")),
    ("Unlicense", ("This is free and unencumbered software released into the public domain",)),
    ("BSD-3-Clause", ("Redistribution and use in source and binary forms", "Neither the name")),
    ("BSD-2-Clause", ("Redistribution and use in source and binary forms",)),
)
LICENSE_NAMES = re.compile(r"^(LICEN[CS]E|COPYING|NOTICE)(\..*)?$", re.I)
PURL_SAFE = re.compile(r"^[A-Za-z0-9._~/-]+$")


def binary_modules(path):
    """Return [(module path, version)] from the build info embedded in a binary."""
    result = subprocess.run(
        ["go", "version", "-m", str(path)],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False,
    )
    if result.returncode != 0:
        raise SystemExit(f"release-supply-chain: not a Go binary: {path}")
    return parse_build_info(result.stdout.decode("utf-8", "replace"))


def parse_build_info(text):
    modules = []
    for line in text.splitlines():
        fields = line.split()
        if len(fields) >= 3 and fields[0] in {"dep", "mod"}:
            modules.append((fields[1], fields[2]))
    return modules


def module_dirs():
    result = subprocess.run(
        ["go", "list", "-m", "-json", "all"],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False,
    )
    if result.returncode != 0:
        raise SystemExit("release-supply-chain: go list failed")
    text = result.stdout.decode("utf-8", "replace")
    decoder, index, known = json.JSONDecoder(), 0, {}
    while index < len(text):
        while index < len(text) and text[index].isspace():
            index += 1
        if index >= len(text):
            break
        obj, index = decoder.raw_decode(text, index)
        if obj.get("Dir"):
            known[obj["Path"]] = obj["Dir"]
    return known


def license_files(directory):
    try:
        entries = sorted(Path(directory).iterdir())
    except (OSError, TypeError):
        return []
    return [p for p in entries if p.is_file() and LICENSE_NAMES.match(p.name)]


def spdx_id(files):
    for path in files:
        try:
            text = path.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        for spdx, markers in SPDX_MARKERS:
            if all(marker in text for marker in markers):
                return spdx
    return "NOASSERTION"


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def purl(path, version):
    if not PURL_SAFE.match(path):
        return None
    return f"pkg:golang/{path}@{version}" if version else f"pkg:golang/{path}"


def selected_modules(binaries, main_path="github.com/camem2442/keycli"):
    seen, selected = set(), []
    for _, path in binaries:
        for module, version in binary_modules(path):
            if module == main_path or (module, version) in seen:
                continue
            seen.add((module, version))
            selected.append((module, version))
    return sorted(selected)


def license_choice(files):
    """CycloneDX license choice: an SPDX id, or the NOASSERTION expression."""
    spdx = spdx_id(files)
    if spdx == "NOASSERTION":
        return [{"expression": "NOASSERTION"}]
    return [{"license": {"id": spdx}}]


def schema_validate(document, schema_path):
    """Optional strict check against a CycloneDX JSON schema (needs jsonschema)."""
    try:
        import jsonschema
    except ImportError:
        raise SystemExit("release-supply-chain: jsonschema is not installed")
    schema = json.loads(Path(schema_path).read_text(encoding="utf-8"))
    errors = sorted(jsonschema.Draft7Validator(schema).iter_errors(document),
                    key=lambda e: list(e.path))
    if errors:
        first = errors[0]
        where = "/".join(str(p) for p in first.path)
        raise SystemExit(f"release-supply-chain: schema error at {where}: {first.message}")
    return document


def require_mapping(value, label):
    if not isinstance(value, dict):
        raise ValueError(f"{label} must be a JSON object")
    return value


def validate_document(document):
    """Fail closed on the SBOM mistakes this generator must not repeat."""
    require_mapping(document, "the SBOM")
    if document.get("bomFormat") != "CycloneDX":
        raise ValueError("not a CycloneDX document")
    spec_version = document.get("specVersion")
    if not isinstance(spec_version, str) or not re.fullmatch(r"1\.[0-9]+", spec_version):
        raise ValueError("missing or unsupported specVersion")
    metadata_component = require_mapping(
        require_mapping(document.get("metadata"), "metadata").get("component"),
        "metadata.component",
    )
    if not metadata_component.get("name") or not metadata_component.get("version"):
        raise ValueError("metadata component needs a name and version")
    components = document.get("components")
    if not isinstance(components, list) or not components:
        raise ValueError("no components: an empty SBOM proves nothing")
    for component in components:
        require_mapping(component, "component")
        name = component.get("name", "?")
        if component.get("type") != "library":
            raise ValueError(f"component must be a library: {name}")
        # Every library component here comes from a module linked into a shipped
        # binary, so any other scope is a false statement about the artifact.
        if component.get("scope") != "required":
            raise ValueError(f"library component must be required: {name}")
        if "hashes" in component:
            raise ValueError(f"library component carries file hashes: {name}")
        choices = component.get("licenses")
        if not choices:
            raise ValueError(f"missing license choice for {name}")
        for choice in choices:
            if "expression" in choice:
                if choice["expression"] != "NOASSERTION":
                    raise ValueError(f"unexpected license expression for {name}")
                continue
            license_id = choice.get("license", {}).get("id")
            if not license_id or license_id == "NOASSERTION":
                raise ValueError(f"license id must be an SPDX id: {name}")
    binaries = metadata_component.get("components")
    if not isinstance(binaries, list) or not binaries:
        raise ValueError("SBOM needs at least one binary subcomponent")
    for subcomponent in binaries:
        require_mapping(subcomponent, "binary subcomponent")
        if subcomponent.get("type") != "application":
            raise ValueError(
                f"binary subcomponent must be an application: {subcomponent.get('name', '?')}"
            )
        hashes = subcomponent.get("hashes") or []
        if not any(
            entry.get("alg") == "SHA-256"
            and isinstance(entry.get("content"), str)
            and re.fullmatch(r"[0-9a-fA-F]{64}", entry["content"])
            for entry in hashes
        ):
            raise ValueError(f"binary subcomponent needs a SHA-256: {subcomponent.get('name', '?')}")
    return document


def sbom(binaries, version, source_sha):
    known = module_dirs()
    components = []
    for module, module_version in selected_modules(binaries):
        ref = purl(module, module_version)
        if ref is None:
            continue
        directory = known.get(module, "")
        files = license_files(directory) if directory else []
        component = {
            "type": "library",
            "bom-ref": ref,
            "name": module,
            "version": module_version,
            "purl": ref,
            # Every module here is linked into a shipped binary, so it is a
            # required component. `Indirect` only says whether our own source
            # imports it directly; it says nothing about the artifact scope.
            "scope": "required",
            "licenses": license_choice(files),
        }
        if files:
            # A license file is not the component, so its hash belongs in a
            # namespaced property rather than component.hashes.
            component["properties"] = [
                {"name": "keycli:license_file", "value": files[0].name},
                {"name": "keycli:license_sha256", "value": digest(files[0])},
            ]
        components.append(component)

    subcomponents = [
        {
            "type": "application",
            "name": name,
            "version": version,
            "hashes": [{"alg": "SHA-256", "content": digest(path)}],
        }
        for name, path in binaries
    ]
    return {
        "bomFormat": "CycloneDX",
        "specVersion": "1.5",
        "version": 1,
        "metadata": {
            "component": {
                "type": "application",
                "bom-ref": f"keycli@{version}",
                "name": "keycli",
                "version": version,
                "purl": f"pkg:golang/github.com/camem2442/keycli@{version}",
                "properties": [{"name": "keycli:source_sha", "value": source_sha}],
                "components": subcomponents,
            }
        },
        "components": components,
    }


def notices(binaries):
    known = module_dirs()
    lines = [
        "keycli — third-party license notices",
        "",
        "Generated from the module list embedded in the released binaries.",
        "Each entry reproduces the upstream license file shipped with the module.",
        "",
    ]
    entries = 0
    for module, module_version in selected_modules(binaries):
        directory = known.get(module, "")
        files = license_files(directory) if directory else []
        if not files:
            continue
        entries += 1
        lines.append("=" * 78)
        lines.append(f"{module} {module_version} ({spdx_id(files)})")
        lines.append("=" * 78)
        lines.append("")
        for path in files:
            lines.append(path.read_text(encoding="utf-8", errors="replace").strip())
            lines.append("")
    lines.append(f"-- {entries} module(s) with an upstream license file")
    return "\n".join(lines) + "\n"


def self_test():
    build_info = (
        "kc: go1.22.12\n"
        "\tpath\tgithub.com/camem2442/keycli/cmd/kc\n"
        "\tmod\tgithub.com/camem2442/keycli\t(devel)\t\n"
        "\tdep\texample.com/mit\tv1.0.0\th1:aaa=\n"
        "\tdep\texample.com/unknown\tv2.0.0\th1:bbb=\n"
        "\tdep\texample.com/bare\tv3.0.0\th1:ccc=\n"
    )
    parsed = parse_build_info(build_info)
    assert ("example.com/mit", "v1.0.0") in parsed, parsed
    assert len(parsed) == 4, parsed

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        mit, unknown, bare = root / "mit", root / "unknown", root / "bare"
        for directory in (mit, unknown, bare):
            directory.mkdir()
        (mit / "LICENSE").write_text(
            "MIT License\n\nPermission is hereby granted, free of charge, to any person\n"
            "obtaining a copy of this software.\n", encoding="utf-8")
        (unknown / "LICENSE").write_text("All rights reserved.\n", encoding="utf-8")
        (bare / "README").write_text("no license\n", encoding="utf-8")
        binary = root / "kc-test"
        binary.write_bytes(b"not a real binary")

        global module_dirs, binary_modules
        original = (module_dirs, binary_modules)
        module_dirs = lambda: {
            "example.com/mit": str(mit),
            "example.com/unknown": str(unknown),
            "example.com/bare": str(bare),
        }
        binary_modules = lambda path: parsed
        try:
            document = sbom([("kc-test", binary)], "v0.0.0-test", "a" * 40)
            validate_document(document)
            by_name = {c["name"]: c for c in document["components"]}
            assert len(by_name) == 3

            # A known license is an SPDX id; an unresolved one is the expression.
            assert by_name["example.com/mit"]["licenses"] == [{"license": {"id": "MIT"}}]
            assert by_name["example.com/unknown"]["licenses"] == [{"expression": "NOASSERTION"}]
            assert by_name["example.com/bare"]["licenses"] == [{"expression": "NOASSERTION"}]

            # Linked modules are required regardless of direct-import status.
            assert {c["scope"] for c in document["components"]} == {"required"}

            # A license file hash must not be published as the component hash.
            for component in document["components"]:
                assert "hashes" not in component, component["name"]
            assert by_name["example.com/mit"]["properties"] == [
                {"name": "keycli:license_file", "value": "LICENSE"},
                {"name": "keycli:license_sha256", "value": digest(mit / "LICENSE")},
            ]
            assert "properties" not in by_name["example.com/bare"]

            # Binary subcomponents do carry real artifact hashes.
            subcomponent = document["metadata"]["component"]["components"][0]
            assert subcomponent["hashes"][0]["alg"] == "SHA-256"

            # The validator must fail closed on the mistakes this fix addresses.
            for mutate in (
                lambda d: d["components"][0].__setitem__(
                    "hashes", [{"alg": "SHA-256", "content": "0" * 64}]),
                lambda d: d["components"][1].__setitem__(
                    "licenses", [{"license": {"id": "NOASSERTION"}}]),
                lambda d: d["components"][0].__setitem__("licenses", []),
                lambda d: d["components"][0].__setitem__("scope", "optional"),
                lambda d: d["components"][0].__setitem__("scope", "excluded"),
                lambda d: d["components"][0].__setitem__("scope", "required-ish"),
                lambda d: d["metadata"]["component"]["components"][0].__setitem__("hashes", []),
                lambda d: d["metadata"]["component"]["components"][0].__setitem__(
                    "hashes", [{"alg": "SHA-256", "content": "invalid"}]),
                lambda d: d["metadata"]["component"].__setitem__("components", []),
                lambda d: d.__setitem__("components", []),
                lambda d: d.pop("bomFormat"),
                lambda d: d.pop("metadata"),
                lambda d: d["metadata"]["component"].pop("version"),
                lambda d: d.__setitem__("specVersion", "9.9"),
                lambda d: d.__setitem__("specVersion", "1.invalid"),
                lambda d: d.__setitem__("specVersion", 1.5),
                lambda d: d.__setitem__("metadata", "not-an-object"),
                lambda d: d["components"][0].__setitem__("type", "operating-system"),
                lambda d: d["components"][0].pop("type"),
                lambda d: d["metadata"]["component"]["components"][0].__setitem__(
                    "type", "library"),
            ):
                broken = json.loads(json.dumps(document))
                mutate(broken)
                try:
                    validate_document(broken)
                except ValueError:
                    pass
                else:
                    raise AssertionError("validator accepted an invalid document")

            text = notices([("kc-test", binary)])
            assert "example.com/mit v1.0.0 (MIT)" in text
            assert "example.com/bare" not in text
            assert "2 module(s) with an upstream license file" in text
            assert "PRIVATE KEY" not in json.dumps(document)
        finally:
            module_dirs, binary_modules = original
    print("release-supply-chain: synthetic self-test passed")


def parse_binaries(values):
    binaries = []
    for item in values:
        name, _, path = item.partition("=")
        if not name or not path or not Path(path).is_file():
            raise SystemExit("release-supply-chain: bad --binary argument")
        binaries.append((name, path))
    if not binaries:
        raise SystemExit("release-supply-chain: at least one --binary NAME=PATH is required")
    return binaries


def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="command", required=True)

    sb = sub.add_parser("sbom")
    sb.add_argument("--output", type=Path, required=True)
    sb.add_argument("--version", required=True)
    sb.add_argument("--source-sha", required=True)
    sb.add_argument("--binary", action="append", default=[], metavar="NAME=PATH")
    sb.add_argument("--schema", type=Path,
                    help="optional CycloneDX JSON schema for a strict check")

    nt = sub.add_parser("notices")
    nt.add_argument("--output", type=Path, required=True)
    nt.add_argument("--binary", action="append", default=[], metavar="NAME=PATH")

    vf = sub.add_parser("verify")
    vf.add_argument("--file", type=Path, required=True)

    sub.add_parser("self-test")

    args = parser.parse_args()
    if args.command == "self-test":
        self_test()
        return 0
    if args.command == "verify":
        try:
            document = json.loads(args.file.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            raise SystemExit(f"release-supply-chain: unreadable SBOM: {args.file}")
        try:
            validate_document(document)
        except ValueError as error:
            raise SystemExit(f"release-supply-chain: {error}")
        print(f"ok {args.file}: {len(document.get('components', []))} components")
        return 0
    binaries = parse_binaries(args.binary)
    if args.command == "notices":
        args.output.write_text(notices(binaries), encoding="utf-8")
        print(f"wrote {args.output}")
        return 0
    document = validate_document(sbom(binaries, args.version, args.source_sha))
    if args.schema:
        document = schema_validate(document, args.schema)
    args.output.write_text(json.dumps(document, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(f"wrote {args.output} ({len(document['components'])} components)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
