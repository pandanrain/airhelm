#!/usr/bin/env python3
"""Airhelm external engine plugin for Aider CLI (https://aider.chat)."""

import json
import shutil
import subprocess
import sys


def emit(obj: dict) -> None:
    sys.stdout.write(json.dumps(obj, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def probe() -> None:
    binary = shutil.which("aider")
    if not binary:
        emit({"available": False, "reason": "aider CLI not found in PATH"})
        return
    emit({"available": True, "account": "local", "model": ""})


def run() -> None:
    req = json.loads(sys.stdin.read() or "{}")
    prompt = (req.get("prompt") or "").strip()
    repo_path = req.get("repo_path") or "."
    model = (req.get("model") or "").strip()
    read_only = bool(req.get("read_only"))

    cmd = ["aider", "--yes-always", "--no-auto-commits", "--no-pretty"]
    if read_only:
        cmd += ["--chat-mode", "ask"]
    if model:
        cmd += ["--model", model]
    cmd += ["--message", prompt]

    emit({"type": "system", "subtype": "init", "session_id": req.get("task_id", "")})

    proc = subprocess.Popen(
        cmd,
        cwd=repo_path,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        bufsize=1,
    )
    chunks = []
    assert proc.stdout is not None
    for line in proc.stdout:
        chunks.append(line)
        emit({"type": "text", "text": line})

    code = proc.wait()
    full_output = "".join(chunks).strip()
    if code != 0:
        emit({"type": "result", "is_error": True, "result": full_output or f"aider exited with code {code}"})
        sys.exit(code)
    emit({"type": "result", "result": full_output})


if __name__ == "__main__":
    action = sys.argv[1] if len(sys.argv) > 1 else "run"
    if action == "probe":
        probe()
    else:
        run()
