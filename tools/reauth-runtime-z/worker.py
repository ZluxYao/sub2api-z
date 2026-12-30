#!/usr/bin/env python3
"""sub2api-z browserless local 2FA login worker for Credential Pool.

Polls /api/v1/internal/credential-pool-worker/claim with a per-process worker token
and executes password + TOTP OpenAI Codex OAuth login via pinned poxiao33/toSub2
pure HTTP protocol (zero browser). Secrets are passed strictly via child env and
never logged.
"""

from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

from openai_codex_oauth_adapter import prepare_codex_runtime, read_protocol_diagnostic

STOP_EVENT = threading.Event()
MAX_OUTPUT_BYTES = 1_048_576


def _env_int(name: str, default: int, lo: int, hi: int) -> int:
    try:
        v = int(os.getenv(name, str(default)).strip())
        return max(lo, min(hi, v))
    except Exception:
        return default


def api_post(base_url: str, token: str, path: str, payload: dict, timeout: int = 30) -> dict:
    url = base_url.rstrip("/") + path
    body = json.dumps(payload).encode("utf-8")
    req = Request(
        url,
        data=body,
        method="POST",
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
            "Accept": "application/json",
        },
    )
    with urlopen(req, timeout=timeout) as resp:
        raw = resp.read(MAX_OUTPUT_BYTES)
        return json.loads(raw.decode("utf-8")) if raw else {}


def report_progress(base_url: str, token: str, worker_id: str, job_id: int, stage: str) -> None:
    try:
        api_post(
            base_url,
            token,
            f"/api/v1/internal/credential-pool-worker/jobs/{job_id}/progress",
            {"worker_id": worker_id, "stage": stage},
            timeout=10,
        )
    except Exception:
        pass


def report_fail(base_url: str, token: str, worker_id: str, job_id: int, stage: str, code: str, msg: str) -> None:
    try:
        api_post(
            base_url,
            token,
            f"/api/v1/internal/credential-pool-worker/jobs/{job_id}/fail",
            {
                "worker_id": worker_id,
                "stage": stage[:60],
                "error_code": code[:64],
                "error_message": msg[:240],
            },
            timeout=15,
        )
    except Exception:
        pass


def extract_oauth_fields(data: dict) -> dict:
    # Support both top-level credential dict and sub2api export envelope {"accounts":[{credentials:{...}}]}.
    if isinstance(data.get("accounts"), list) and data["accounts"]:
        first = data["accounts"][0]
        if isinstance(first, dict) and isinstance(first.get("credentials"), dict):
            data = first["credentials"]
    elif isinstance(data.get("credentials"), dict):
        data = data["credentials"]
    return {
        "access_token": str(data.get("access_token") or "").strip(),
        "refresh_token": str(data.get("refresh_token") or "").strip(),
        "id_token": str(data.get("id_token") or "").strip(),
        "expires_in": int(data.get("expires_in") or 3600),
        "email": str(data.get("email") or "").strip(),
        "plan_type": str(data.get("plan_type") or "").strip(),
        "chatgpt_account_id": str(data.get("chatgpt_account_id") or "").strip(),
        "chatgpt_user_id": str(data.get("chatgpt_user_id") or "").strip(),
        "organization_id": str(data.get("organization_id") or "").strip(),
    }


def run_job(base_url: str, token: str, worker_id: str, tosub2_root: Path, node_bin: str, job: dict) -> None:
    job_id = int(job["job_id"])
    email = str(job.get("email") or "").strip()
    password = str(job.get("password") or "")
    totp_secret = str(job.get("totp_secret") or "").strip()
    proxy_url = str(job.get("proxy_url") or "").strip()

    if not email or not password:
        report_fail(base_url, token, worker_id, job_id, "starting", "credentials_missing", "任务缺少邮箱或密码")
        return

    report_progress(base_url, token, worker_id, job_id, "connecting")
    with tempfile.TemporaryDirectory(prefix="sub2api-z-cred-") as tmp_dir:
        tmp = Path(tmp_dir)
        out_path = tmp / "oauth.json"
        diag_path = tmp / "diagnostic.json"
        try:
            script = prepare_codex_runtime(tosub2_root, tmp)
        except Exception as exc:
            report_fail(base_url, token, worker_id, job_id, "starting", "runtime_layout_error", str(exc))
            return

        cmd = [
            node_bin,
            str(script),
            "--email",
            email,
            "--output-mode",
            "sub2api",
            "--sub2api-out",
            str(out_path),
            "--sub2api-name",
            f"cred-pool-{job_id}",
        ]
        if proxy_url:
            cmd.extend(["--proxy", proxy_url])

        env = os.environ.copy()
        env.pop("SUB2API_CREDENTIAL_WORKER_TOKEN", None)
        env["SUB2API_PROTOCOL_DIAGNOSTIC_PATH"] = str(diag_path)
        env["SUB2API_PROTOCOL_TASK_ID"] = str(job_id)
        env["CHATGPT_PROXY_MAX_ATTEMPTS"] = "1"
        env["CHATGPT_LOGIN_PASSWORD"] = password
        if totp_secret:
            env["CHATGPT_TOTP_SECRET"] = totp_secret
        else:
            env.pop("CHATGPT_TOTP_SECRET", None)
        for k in ("CHATGPT_BASE", "AUTH_BASE", "CHATGPT_PROXY_URL", "OPENAI_CODEX_EXPECTED_WORKSPACE"):
            env.pop(k, None)

        report_progress(base_url, token, worker_id, job_id, "password_submitted")
        try:
            proc = subprocess.run(
                cmd,
                cwd=tmp_dir,
                env=env,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=15 * 60,
                check=False,
            )
        except subprocess.TimeoutExpired:
            report_fail(base_url, token, worker_id, job_id, "timeout", "worker_timeout", "本地登录超时")
            return
        except OSError:
            report_fail(base_url, token, worker_id, job_id, "starting", "runtime_error", "无法启动 Node 登录进程")
            return

        diag = read_protocol_diagnostic(diag_path, job_id)
        if proc.returncode != 0 or (diag and diag.get("reason") not in (None, "", "none")):
            stage = (diag or {}).get("stage") or "failed"
            reason = (diag or {}).get("reason") or f"protocol_exit_{proc.returncode}"
            report_fail(base_url, token, worker_id, job_id, stage, reason, f"登录失败（阶段：{stage}，原因：{reason}）")
            return

        try:
            raw = out_path.read_bytes()
            if len(raw) > MAX_OUTPUT_BYTES:
                raise ValueError("output_too_large")
            fields = extract_oauth_fields(json.loads(raw.decode("utf-8")))
            if not fields["access_token"] or not fields["refresh_token"]:
                raise ValueError("credentials_incomplete")
        except Exception as exc:
            report_fail(base_url, token, worker_id, job_id, "exchanging_token", "output_invalid", f"未能读取有效 OAuth 凭据：{exc}")
            return

        report_progress(base_url, token, worker_id, job_id, "exchanging_token")
        try:
            fields["worker_id"] = worker_id
            api_post(
                base_url,
                token,
                f"/api/v1/internal/credential-pool-worker/jobs/{job_id}/complete",
                fields,
                timeout=30,
            )
        except Exception as exc:
            report_fail(base_url, token, worker_id, job_id, "creating_account", "submit_failed", f"回传凭据失败：{exc}")


def self_check(tosub2_root: Path, node_bin: str) -> int:
    if not tosub2_root.is_dir():
        print(f"missing TOSUB2_ROOT: {tosub2_root}", file=sys.stderr)
        return 2
    if not (tosub2_root / "src" / "protocol-login.mjs").is_file():
        print("missing src/protocol-login.mjs", file=sys.stderr)
        return 3
    if shutil.which(node_bin) is None and not Path(node_bin).is_file():
        print(f"missing node executable: {node_bin}", file=sys.stderr)
        return 4
    with tempfile.TemporaryDirectory(prefix="sub2api-z-check-") as tmp:
        prepare_codex_runtime(tosub2_root, Path(tmp))
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="sub2api-z credential pool local 2FA worker")
    parser.add_argument("--check", action="store_true", help="verify runtime layout and exit")
    args = parser.parse_args()

    tosub2_root = Path(os.getenv("TOSUB2_ROOT", str(Path(__file__).resolve().parent / "tosub2"))).resolve()
    node_bin = os.getenv("NODE_EXECUTABLE", "node").strip() or "node"
    if args.check:
        return self_check(tosub2_root, node_bin)

    base_url = os.getenv("SUB2API_BASE_URL", "http://127.0.0.1:8080").strip()
    token = os.getenv("SUB2API_CREDENTIAL_WORKER_TOKEN", "").strip()
    worker_id = os.getenv("SUB2API_CREDENTIAL_WORKER_ID", f"worker-{os.getpid()}").strip()
    concurrency = _env_int("SUB2API_CREDENTIAL_WORKER_CONCURRENCY", 2, 1, 8)
    if not token:
        print("SUB2API_CREDENTIAL_WORKER_TOKEN is required", file=sys.stderr)
        return 1

    def _handle_stop(_signum, _frame):
        STOP_EVENT.set()

    signal.signal(signal.SIGTERM, _handle_stop)
    signal.signal(signal.SIGINT, _handle_stop)

    with concurrent.futures.ThreadPoolExecutor(max_workers=concurrency) as pool:
        in_flight: set[concurrent.futures.Future] = set()
        while not STOP_EVENT.is_set():
            in_flight = {f for f in in_flight if not f.done()}
            if len(in_flight) >= concurrency:
                STOP_EVENT.wait(1.0)
                continue
            try:
                resp = api_post(
                    base_url,
                    token,
                    "/api/v1/internal/credential-pool-worker/claim",
                    {"worker_id": worker_id},
                    timeout=15,
                )
                job = resp.get("job")
                if job and isinstance(job, dict) and job.get("job_id"):
                    in_flight.add(pool.submit(run_job, base_url, token, worker_id, tosub2_root, node_bin, job))
                    continue
            except (HTTPError, URLError, OSError, ValueError):
                pass
            STOP_EVENT.wait(3.0)

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
