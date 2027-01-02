"""Exercise the production WebKit window and real SQLite store on a private X11 display."""
from contextlib import closing, contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time


def wait_for(check, label, timeout=20):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        if check():
            return
        time.sleep(0.05)
    raise TimeoutError(label)


@contextmanager
def child(*args, **kwargs):
    with subprocess.Popen(args, **kwargs) as process:
        try:
            yield process
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(5)
                except subprocess.TimeoutExpired:
                    process.kill()


@contextmanager
def private_desktop(root):
    env = dict(PATH=os.environ["PATH"], HOME=str(root), LANG="C.UTF-8",
               AGENT1337_WORKSPACE=str(root / "work"), GTK_A11Y="none",
               GDK_BACKEND="x11", GDK_SCALE="1", GSK_RENDERER="cairo",
               AGENT1337_SOFTWARE_RENDER="1", LIBGL_ALWAYS_SOFTWARE="1",
               XDG_RUNTIME_DIR=str(root))
    config = root / "dbus.conf"
    config.write_text("""<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen>
        <auth>EXTERNAL</auth><policy context="default"><allow send_destination="*"/>
        <allow receive_sender="*"/><allow own="*"/></policy></busconfig>""")
    with child("dbus-daemon", "--nofork", "--print-address=1", "--config-file=" + str(config),
               stdout=subprocess.PIPE, env=env) as bus, child(
            "Xvfb", "-displayfd", "1", "-screen", "0", "1600x1000x24",
            "-nolisten", "tcp", stdout=subprocess.PIPE, env=env) as x:
        address = bus.stdout.readline().decode().strip()
        display = x.stdout.readline().decode().strip()
        if not address or not display.isdigit():
            raise RuntimeError("Private display or bus did not start")
        env.update(DISPLAY=":" + display, DBUS_SESSION_BUS_ADDRESS=address)
        yield env


@contextmanager
def main_window(binary, env):
    def xdo(*args):
        return subprocess.check_output(["xdotool", *args], env=env, timeout=20, text=True).strip()

    with child(binary, env=env, cwd=env["HOME"]) as process:
        window = xdo("search", "--all", "--sync", "--onlyvisible", "--pid", str(process.pid),
                     "--name", "^Agent1337$").splitlines()[0]
        xdo("windowfocus", window)

        def click(x, y):
            xdo("mousemove", "--window", window, str(x), str(y), "click", "1", "sleep", "0.45")

        # Only pace GUI actions. Assertions wait for the request and committed Run state.
        time.sleep(2)
        yield process, window, xdo, click


@contextmanager
def desktop(binary, env):
    with main_window(binary, env) as (process, _, xdo, click):
        yield xdo, click
        process.terminate()  # Wails handles SIGTERM even without a window manager.
        if process.wait(15) != 0:
            raise RuntimeError("Desktop shutdown failed")


def check(binary, root, env, before_stop=None):
    started = {key: threading.Event() for key in ("A", "B")}
    release = threading.Event()

    class Provider(BaseHTTPRequestHandler):
        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            text = request["messages"][-1]["content"]
            if request.get("tools") or text not in ("meeting A", "meeting B"):
                self.send_error(400)
                return
            key = text[-1]
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def chunk(body, finish=None):
                data = {"choices": [{"index": 0, "delta": {"content": body}, "finish_reason": finish}]}
                self.wfile.write(("data: " + json.dumps(data) + "\n\n").encode())
                self.wfile.flush()

            chunk("Minutes " + key + ". " + "Review the agenda. " * 8)
            started[key].set()
            if not release.wait(60):
                return
            if key == "A":
                chunk("Meeting complete.", "stop")
                self.wfile.write(b"data: [DONE]\n\n")

    with desktop(binary, env):
        pass  # Create a clean database using the application's own migrations.
    with closing(sqlite3.connect(root / "work/app.db", isolation_level=None)) as db, \
            ThreadingHTTPServer(("127.0.0.1", 0), Provider) as server:
        provider = dict(id="local", name="Meeting", model="demo",
                        baseUrl=f"http://127.0.0.1:{server.server_port}/v1")
        settings = {"provider.custom": [provider], "provider.custom_active": "local", "tools.deny": ".*"}
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)",
                       [(k, json.dumps(v)) for k, v in settings.items()])

        def statuses():
            return dict(db.execute("""SELECT m.content, r.status FROM runs r
                JOIN messages m ON m.id=r.initiating_message_id"""))

        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        try:
            with desktop(binary, env) as (xdo, click):
                click(523, 553)  # Dismiss the drawer at the default 1180 x 820 size.
                for key in started:
                    xdo("key", "ctrl+n", "sleep", "0.7")
                    click(333, 695)
                    xdo("type", "--delay", "100", "meeting " + key)
                    xdo("sleep", "0.6", "key", "Return")
                    wait_for(started[key].is_set, "No provider request for " + key)
                wait_for(lambda: statuses() == {"meeting A": "executing", "meeting B": "executing"},
                         "Two distinct live chats expected")
                if db.execute("SELECT COUNT(DISTINCT conversation_id) FROM runs").fetchone()[0] != 2:
                    raise RuntimeError("Chats share a conversation")
                if before_stop:
                    before_stop(xdo)
                    if statuses() != {"meeting A": "executing", "meeting B": "executing"}:
                        raise RuntimeError("Cancel quit interrupted an active chat")
                click(687, 742)  # Stop the visible chat B.
                wait_for(lambda: statuses() == {"meeting A": "executing", "meeting B": "canceled"},
                         "Stop must affect only B")
                release.set()
                wait_for(lambda: statuses().get("meeting A") == "completed", "A did not finish")
        finally:
            release.set()
            server.shutdown()
            thread.join()
        rows = db.execute("""SELECT m.submission_state, e.error_kind FROM messages m
          JOIN messages e ON m.run_id=e.run_id AND e.role='system_error' WHERE m.content='meeting B'""").fetchall()
        if rows != [("interrupted", "stopped")] or db.execute("PRAGMA quick_check").fetchone() != ("ok",):
            raise RuntimeError("Unexpected persisted Stop outcome or database integrity failure")
        print("PASS: native Composer, two concurrent chats, scoped Stop and persisted outcomes")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="agent1337-ipc-") as tmp, private_desktop(Path(tmp)) as isolated:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp), isolated)
