"""Check startup and orderly termination of the native macOS executable."""
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import time

with tempfile.TemporaryDirectory(prefix="agent1337-smoke-") as root:
    work = Path(root) / "work"
    env = dict(os.environ, HOME=root, AGENT1337_WORKSPACE=str(work))
    with subprocess.Popen([Path(sys.argv[1]).resolve()], env=env, cwd=root) as app:
        try:
            deadline = time.monotonic() + 30
            while not (work / ".skills").is_dir():
                if app.poll() is not None or time.monotonic() >= deadline:
                    raise RuntimeError("Desktop startup failed")
                time.sleep(0.1)
            time.sleep(2)
            if app.poll() is not None:
                raise RuntimeError("Desktop exited during startup")
            app.terminate()
            if app.wait(timeout=25):
                raise RuntimeError("Desktop shutdown failed")
        finally:
            if app.poll() is None:
                app.kill()
    with sqlite3.connect(f"file:{work}/app.db?mode=ro", uri=True) as db:
        if db.execute("PRAGMA quick_check").fetchone() != ("ok",):
            raise RuntimeError("Failed database integrity check")
