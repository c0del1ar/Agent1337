"""Test a Linux release pair on one disposable v2 → v3 → v2 workspace."""
import argparse
from contextlib import closing, contextmanager
from pathlib import Path
import sqlite3
import subprocess
import tempfile

from smoke import check, main_window, private_desktop, wait_for


@contextmanager
def session(binary, root, env):
    with main_window(binary, env) as (process, window, xdo, click):
        def request_close():
            subprocess.run([root / "close-window", window], check=True, timeout=5, env=env)

        yield process, window, request_close, xdo, click
        request_close()
        if process.wait(15) != 0:
            raise RuntimeError("Window close failed")


def transient_for(env, dialog, window):
    owner = subprocess.check_output(["xprop", "-id", dialog, "WM_TRANSIENT_FOR"],
                                    env=env, text=True, timeout=5)
    return owner.strip().endswith(" " + hex(int(window)))


def cancel_picker(root, env, window, request_close, xdo, click):
    click(523, 553)
    click(231, 742)
    picker = xdo("search", "--sync", "--onlyvisible", "--name", "^Attach file$").splitlines()[0]
    if not transient_for(env, picker, window):
        raise RuntimeError("File dialog has the wrong parent")
    request_close()
    xdo("sleep", "0.5", "windowfocus", picker, "key", "Escape")

    def dismissed():
        windows = xdo("search", "--onlyvisible", "--name", ".").splitlines()
        return window in windows and picker not in windows

    wait_for(dismissed, "Closing the parent while picking a file lost the window")
    with closing(sqlite3.connect(root / "work/app.db")) as db:
        if db.execute("SELECT COUNT(*) FROM attachments").fetchone() != (0,):
            raise RuntimeError("Cancel registered an attachment")


def verify(path):
    with closing(sqlite3.connect(path)) as db:
        checks = [
            ("SELECT content FROM messages WHERE id='old'", [("notes from v2",)]),
            ("SELECT id FROM conversations WHERE id='private'", []),
            ("""SELECT submission_state, coalesce(run_id,'') FROM messages
                WHERE id='orphan'""", [("interrupted", "")]),
            ("SELECT COUNT(*) FROM runs", [(2,)]),
            ("""SELECT COUNT(*) FROM messages WHERE role='assistant'
                AND content LIKE '%Meeting complete.%'""", [(1,)]),
            ("PRAGMA quick_check", [("ok",)]),
            ("PRAGMA foreign_key_check", []),
        ]
        for query, expected in checks:
            if db.execute(query).fetchall() != expected:
                raise RuntimeError("Failed recovery check for " + query)


def exercise(baseline, candidate, root, env):
    subprocess.run(["cc", Path(__file__).with_name("close-window.c"), "-o", root / "close-window",
                    "-lX11"], check=True)
    path = root / "work/app.db"
    with session(baseline, root, env), closing(sqlite3.connect(path, isolation_level=None)) as db:
        db.execute("""INSERT INTO conversations(id,title,created_at,updated_at)
                      VALUES('normal','Meeting from v2',1,1)""")
        db.execute("""INSERT INTO messages(id,conversation_id,role,content,created_at)
                      VALUES('old','normal','user','notes from v2',1)""")

    # Exercise the default WebKit GPU policy on the same software-backed X display.
    env.pop("AGENT1337_SOFTWARE_RENDER")

    def cancel_quit(xdo):
        window = xdo("search", "--onlyvisible", "--name", "^Agent1337$").splitlines()[0]
        for _ in range(2):
            subprocess.run([root / "close-window", window], check=True, timeout=5, env=env)
        # GTK uses the process name for this dialog and may show tooltips
        # as extra X11 windows. Only count modal windows owned by the app.
        def prompts():
            return [w for w in xdo("search", "--onlyvisible", "--name", ".").splitlines()
                    if w != window and transient_for(env, w, window)]

        wait_for(prompts, "Missing quit confirmation", timeout=8)
        xdo("sleep", "0.4")
        dialogs = prompts()
        if len(dialogs) != 1:
            raise RuntimeError("Expected one quit confirmation")
        xdo("windowfocus", dialogs[0], "key", "Escape")
        wait_for(lambda: not prompts(), "Cancel did not dismiss the quit confirmation")
        xdo("windowfocus", window)

    check(candidate, root, env, cancel_quit)
    with main_window(candidate, env) as (process, *_):
        # Persist known crash residues without racing a live scheduler for the queued row.
        with closing(sqlite3.connect(path, isolation_level=None)) as db:
            db.execute("""INSERT INTO conversations(id,title,created_at,updated_at,ephemeral)
                          VALUES('private','Private',1,1,1)""")
            db.execute("""INSERT INTO messages(id,conversation_id,role,content,created_at,
                          submission_id,submission_state)
                          VALUES('orphan','normal','user','queued test',5,'queued-recovery','queued')""")
        process.kill()
        process.wait(10)

    with session(candidate, root, env) as (_, window, request_close, xdo, click):
        verify(path)
        cancel_picker(root, env, window, request_close, xdo, click)
    with session(baseline, root, env):
        verify(path)
    verify(path)
    print("PASS: picker Cancel, window close, crash recovery and v2 rollback")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="agent1337-restore-") as tmp, private_desktop(Path(tmp)) as env:
        exercise(args.baseline.resolve(strict=True), args.candidate.resolve(strict=True), Path(tmp), env)
