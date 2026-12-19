"""Host-owned Python Authority and guarded verifier for the MockTimer source test.

This fixture holds one shared Worker resource registration for upload and
activation across two mutations, with a single two-unit Grant. It serves the
ordinary KeyCLI Authority socket and the guarded execution socket for the
duration of one complete upload-then-activation Gateway sequence.
"""
import json
import os
import sys
import threading
import time
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import test_keycli_gateway_authority as fixtures
from tooling import keycli_authority_guard as guard
from tooling import keycli_gateway_authority as gateway
from tooling import keycli_guarded_execution as guarded
from tooling.goal_execution_store import SqliteClaimStore
from tooling.keycli_admission_decisions import AdmissionDecisionStore
from tooling.keycli_authority_journal import AuthorityJournal
from tooling.keycli_go_journal import GoJournal

if not __debug__:
    raise RuntimeError("fixture assertions must be enabled")


def fixture_at(root):
    fixture = fixtures.GatewayAuthorityTests()
    directory = SimpleNamespace(name=str(root), cleanup=lambda: None)
    tempfile = SimpleNamespace(TemporaryDirectory=lambda: directory)
    with patch.object(fixtures, "tempfile", tempfile):
        fixture.setUp()
    return fixture


def main():
    args = sys.argv[1:]
    if len(args) not in (6, 7, 8):
        raise SystemExit("usage: mocktimer_authority.py STATE JOURNAL AUTHORITY_SOCKET GUARD_SOCKET UPLOAD_MARKER DEPLOY_MARKER [PLAN_FILE [GUARD_PID_FILE]]")
    (state_root, journal_root, authority_socket, guard_socket,
     upload_marker, deploy_marker) = map(Path, args[:6])
    plan_file = None if len(args) < 7 or args[6] == "-" else Path(args[6])
    guard_pid_file = None if len(args) < 8 or args[7] == "-" else Path(args[7])
    fixture = fixture_at(state_root)
    fixture.grant["budget"]["limit"] = 2
    fixture.write_grant()

    resource = {
        "provider": "cloudflare",
        "account_id": "a3f7ae5cc3a22033fa53964e935c413a",
        "resolved_worker_name": "mocktimer-members-production",
        "binding_name": "worker-artifact",
    }
    canonical = "a3f7ae5cc3a22033fa53964e935c413a/mocktimer-members-production"
    plan_digest = "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539"
    if plan_file is not None:
        plan_digest = json.loads(plan_file.read_text(encoding="utf-8"))["planDigest"]
        assert isinstance(plan_digest, str) and len(plan_digest) == 64 and plan_digest == plan_digest.lower()
    requests = {}
    for operation, provider_operation, action, mutation in (
        ("upload-worker-artifact", "upload-worker-artifact-version", "stage", "mt-fixture-upload"),
        ("activate-worker-artifact", "activate-worker-artifact-version", "issue", "mt-fixture-activate"),
    ):
        manifest = {
            **fixture.manifest,
            "operation": operation,
            "provider_operation": provider_operation,
            "action": action,
            "canonical_target": canonical,
            "resource": resource,
            "plan_digest": plan_digest,
            "plan_binding": str(state_root / f"{operation}-plan-binding.json"),
        }
        plan = {key: manifest[key] for key in gateway.PLAN_FIELDS if key in manifest}
        plan["resource_digest"] = gateway._resource_digest("cloudflare", resource)
        plan["target_digest"] = gateway._target_digest(manifest)
        fixture.write(Path(manifest["plan_binding"]), plan)
        path = state_root / f"{operation}-manifest.json"
        fixture.write(path, manifest)
        assert fixture.registry.register(path) == "REGISTERED"
        enrolled = fixture.registry.lookup(operation)
        requests[operation] = {
            "v": 1, "request_id": f"request-{mutation}", "method": "admit",
            "goal_id": fixtures.GOAL, "mutation_id": mutation,
            "writer_generation": 1, "owner": fixtures.OWNER, "session": fixtures.SESSION,
            "provider": "cloudflare", "operation": operation,
            "resource_digest": gateway._resource_digest("cloudflare", resource),
            "target_digest": gateway._target_digest(manifest),
            "plan_digest": plan_digest,
            "grant_digest": enrolled["grant_digest"],
        }

    journal_root.mkdir(mode=0o700, exist_ok=True)
    lock = journal_root / ".lock"
    if not lock.exists():
        os.close(os.open(lock, os.O_CREAT | os.O_WRONLY, 0o600))
    os.chmod(lock, 0o600)
    decisions = state_root / "decisions"
    decisions.mkdir(mode=0o700)

    def observe_terminal(intent, _record, *, deadline):
        gateway._remaining(deadline)
        if intent["operation"] == "upload-worker-artifact":
            observed = upload_marker.is_file()
        elif intent["operation"] == "activate-worker-artifact":
            observed = upload_marker.is_file() and deploy_marker.is_file()
        else:
            observed = False
        return "ACK" if observed else "UNKNOWN"

    journal = AuthorityJournal(
        GoJournal(journal_root), AdmissionDecisionStore(decisions, os.geteuid()),
        fixtures.ROOT_DIGEST, observe_terminal=observe_terminal,
    )
    claims = SqliteClaimStore(fixture.store.path)
    authority = gateway.Authority(
        fixture.registry, claims.path, repository_slugs={"keycli": "example/keycli"},
        verify_plan=lambda *_args, **_kwargs: True,
        observe_head=lambda *_args, **_kwargs: fixture.head,
        read_journal=fixture.read_journal,
        guarded_runtime=gateway.GuardedMutationRuntime(claims, journal),
    )

    authority_connections = int(os.environ.get("MOCKTIMER_AUTHORITY_CONNECTIONS", "6"))
    guard_connections = int(os.environ.get("MOCKTIMER_GUARD_CONNECTIONS", "2"))
    if authority_connections < 1 or guard_connections < 1:
        raise RuntimeError("fixture connection quotas must be positive")
    uid = os.geteuid()
    authority_listener = gateway.listen(authority_socket)
    guard_listener = gateway.listen(guard_socket)
    authority_listener.settimeout(30)
    guard_listener.settimeout(30)
    failures = []

    def serve_authority():
        try:
            for _ in range(authority_connections):
                connection, _ = authority_listener.accept()
                with connection:
                    gateway.serve_connection(connection, authority, allowed_uids={uid})
        except BaseException as exc:
            failures.append(exc)

    def serve_guard():
        try:
            if guard_pid_file is None:
                allowed_pids = {os.getppid()}
            else:
                deadline = time.monotonic() + 25
                while not guard_pid_file.is_file():
                    if time.monotonic() >= deadline:
                        raise RuntimeError("guard client pid file was not supplied")
                    time.sleep(0.02)
                raw = guard_pid_file.read_text(encoding="utf-8").replace(",", " ")
                allowed_pids = {int(part) for part in raw.split()}
                if not allowed_pids or any(pid <= 0 for pid in allowed_pids):
                    raise RuntimeError("guard client pid is invalid")
            def verify(wire, lock_fd, deadline):
                return guard.guarded_verdict(
                    authority, wire, lock_fd, deadline, peer_uid=uid,
                )
            for _ in range(guard_connections):
                connection, _ = guard_listener.accept()
                matched = None
                for candidate in allowed_pids:
                    try:
                        guarded._check_peer(connection, uid, candidate)
                    except Exception:
                        continue
                    matched = candidate
                    break
                if matched is None:
                    connection.close()
                    raise RuntimeError("guard peer pid is not allowed")
                guarded.serve_connection(
                    connection, peer_uid=uid, peer_pid=matched, verify=verify,
                )
        except BaseException as exc:
            failures.append(exc)

    threads = [threading.Thread(target=serve_authority), threading.Thread(target=serve_guard)]
    for thread in threads:
        thread.start()
    ready = {"pid": os.getpid()}
    for name, operation in (("upload", "upload-worker-artifact"), ("activate", "activate-worker-artifact")):
        ready[name] = {field: requests[operation][field] for field in gateway.BINDINGS}
    print(json.dumps(ready), flush=True)
    for thread in threads:
        thread.join(35)
    if failures:
        print(f"fixture failure: {failures[0]!r}", file=sys.stderr, flush=True)
        sys.exit(1)
    if any(thread.is_alive() for thread in threads):
        print("fixture connection quota not reached", file=sys.stderr, flush=True)
        sys.exit(1)
    if os.environ.get("MOCKTIMER_SKIP_FINAL_CLAIMS", "0") != "1":
        for operation in ("upload-worker-artifact", "activate-worker-artifact"):
            row = claims.reservation(fixtures.GOAL, requests[operation]["mutation_id"])
            assert row is not None and row["state"] == "DONE" and row["execution_claimed"] == 1, row


if __name__ == "__main__":
    main()
