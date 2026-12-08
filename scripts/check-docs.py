#!/usr/bin/env python3
"""Check English documentation; report common local Markdown link issues."""
import argparse
from collections import Counter
from pathlib import Path
import re
import subprocess
import tempfile
import unicodedata
from urllib.parse import unquote, urlsplit

ROOT_DOCS = ("README.md", "AGENTS.md", "HANDOFF.md", "CONTRIBUTING.md", "SECURITY.md")
HANGUL = re.compile(r"[\u1100-\u11ff\u3130-\u318f\ua960-\ua97f\uac00-\ud7ff]")
# Exact path and line, with a one-occurrence budget. No whole-file exemptions.
EXCEPTIONS = {
    "docs/contracts/cli.md": (
        "Name resolution: the alias table (`github` = `gh` = `GITHUB_TOKEN` = `GH_TOKEN`) and case-insensitive matching. If not found, one line to stderr: `kc: NAME 없음. 사용자에게 'kc set NAME' 실행을 요청하세요.`",
    ),
    "docs/guides/agent-login.md": (
        '''| `accounts.google.com` | `["다른 방법 시도", "비밀번호 입력"]` | 2026-12-06, re-checked 2026-12-08 | `/challenge/pk` (passkey) → `/challenge/selection` → `/challenge/pwd` → second-factor screen. A two-step-verification account does have a password step on this path, but the second factor is still a human handoff (`passkey`/phone/SMS). On 2026-12-08 Google's challenge pages rendered the method choice several seconds late, so the automatic clicks timed out with `otp_path_missing` and a human chose the method. |''',
    ),
    "docs/planning/keycli-passkey-2fa-2026-12-05.md": (
        "  `지문`, `Face ID`), and if it is not found return",
    ),
    "docs/contracts/portable-native-oauth-discovery-fetch-r0.md": (
        "→ issuer/ token/ revoke 3개 엔드포인트 수용 (0.68s)",
    ),
    "docs/reviews/2026-11-10-v010-source-landing/git-blob-parity-report.md": (
        "-## K10-04R: 공급자별 이전 세대 Identity 재검증 (후속 Draft)",
        "-... (Provider별 대상/금지 혼동 표, 회귀 범위, NOT VERIFIED 문구)",
    ),
}

def language_issues(path, content):
    remaining = Counter(EXCEPTIONS.get(path, ()))
    issues = []
    for number, line in enumerate(content.splitlines(), 1):
        if HANGUL.search(line):
            if remaining[line]:
                remaining[line] -= 1
            else:
                issues.append(f"{path}:{number}: unapproved Hangul in documentation")
    return issues

def prose_lines(content):
    fence = None
    for number, line in enumerate(content.splitlines(), 1):
        mark = re.match(r"^ {0,3}(`{3,}|~{3,})(.*)$", line)
        if mark:
            token, tail = mark.groups()
            if fence is None:
                fence = token
                continue
            if token[0] == fence[0] and len(token) >= len(fence) and not tail.strip():
                fence = None
                continue
        if fence is None:
            yield number, line

def slug(text):
    text = re.sub(r"<[^>]*>", "", text).strip().lower()
    return "".join(c for c in text if c in "-_ " or unicodedata.category(c)[0] in "LMN").replace(" ", "-")

def anchors(content):
    result, counts = set(), Counter()
    for _, line in prose_lines(content):
        heading = re.match(r"^ {0,3}#{1,6}\s+(.+?)\s*$", line)
        if heading:
            base = slug(re.sub(r"\s+#+$", "", heading[1]))
            name = base if not counts[base] else f"{base}-{counts[base]}"
            while name in result:
                counts[base] += 1
                name = f"{base}-{counts[base]}"
            result.add(name)
            counts[base] += 1
    return result

# Limited to common inline links and ATX headings, not a complete Markdown parser.
LINK = re.compile(r"!?\[[^\]\n]*\]\(<?([^\s<>()]+)>?(?:\s+[^)]*)?\)")

def link_issues(root, path, content):
    issues = []
    for number, line in prose_lines(content):
        line = re.sub(r"`[^`]*`", "", line)
        for match in LINK.finditer(line):
            raw = match[1]
            try:
                url = urlsplit(raw)
            except ValueError:
                continue
            if url.scheme or url.netloc or raw.startswith("//"):
                continue
            target = ((root / unquote(url.path.lstrip("/"))) if url.path.startswith("/") else
                      (root / path).parent / unquote(url.path)) if url.path else root / path
            target = target.resolve()
            if not target.is_relative_to(root) or not target.exists():
                issues.append(f"{path}:{number}: missing local target {raw}")
            elif url.fragment and target.is_file() and target.suffix.lower() == ".md":
                if unquote(url.fragment) not in anchors(target.read_text(encoding="utf-8")):
                    issues.append(f"{path}:{number}: unresolved heading {raw}")
    return issues

def tracked_docs(root):
    files = subprocess.check_output(["git", "ls-files", "-z", "--", *ROOT_DOCS, "docs"], cwd=root)
    return sorted({p for p in files.decode("utf-8").split("\0") if p.endswith(".md")})

def self_test():
    example = "docs/contracts/cli.md"
    allowed = EXCEPTIONS[example][0]
    assert not language_issues(example, allowed)
    assert len(language_issues(example, allowed + "\n" + allowed)) == 1
    assert len(language_issues("README.md", allowed)) == 1
    assert len(language_issues(example, allowed + " changed")) == 1
    assert len(language_issues("README.md", "English\n한글")) == 1
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp).resolve()
        (root / "docs").mkdir()
        (root / "README.md").write_text("# Root\n", encoding="utf-8")
        (root / "docs" / "guide.md").write_text("# Hello, world!\n# Hello, world!\n", encoding="utf-8")
        content = "[good](guide.md#hello-world-1) [root](../README.md#root)\n"
        content += "[missing](missing.md) [bad](guide.md#absent)\n"
        content += "[remote](https://example.org/a)\n```md\n[ignore](missing.md)\n```\n"
        problems = link_issues(root, "docs/index.md", content)
        assert len(problems) == 2 and all(":2:" in p for p in problems), problems
        assert link_issues(root, "docs/index.md", "[escape](../../outside.md)")
    print("check-docs: synthetic self-test passed")

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--self-test", action="store_true")
    parser.add_argument("--strict-links", action="store_true", help="fail on common inline link/heading issues")
    args = parser.parse_args()
    if args.self_test:
        self_test()
        return 0
    root = Path(__file__).resolve().parent.parent
    language, links = [], []
    for path in tracked_docs(root):
        content = (root / path).read_text(encoding="utf-8")
        language.extend(language_issues(path, content))
        links.extend(link_issues(root, path, content))
    for issue in language:
        print(issue)
    for issue in links:
        print(f"link candidate: {issue}")
    print(f"check-docs: {len(language)} language issues; {len(links)} link candidates")
    return int(bool(language or (args.strict_links and links)))

if __name__ == "__main__":
    raise SystemExit(main())
