"""Exercise the shipped UI with ChromeDriver, Python 3, and the Linux executable."""

import base64
import json
import os
import socket
import sqlite3
import shutil
import signal
import select
import subprocess
import sys
import time
from contextlib import ExitStack
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import Request, urlopen


def wait(check, description):
    end = time.monotonic() + 15
    while time.monotonic() < end:
        try:
            result = check()
            if result:
                return result
        except (ConnectionError, URLError, FileNotFoundError):
            pass
        time.sleep(0.05)
    raise AssertionError("Timed out waiting for " + description)


def driver(path, method="GET", data=None):
    raw = None if data is None else json.dumps(data).encode()
    request = Request("http://127.0.0.1:9515" + path, raw, method=method,
                      headers={"Content-Type": "application/json"})
    try:
        with urlopen(request, timeout=15) as response:
            return json.load(response)["value"]
    except HTTPError as err:
        # WebDriver diagnostics can contain the contents of credential inputs.
        raise RuntimeError("WebDriver failed on " + path.split("/")[-1]) from err


class Browser:
    def __init__(self, stack, url=None, debug_port=None):
        caps = {"browserName": "chrome", "goog:chromeOptions": {"args": ["--headless=new", "--disable-dev-shm-usage", "--window-size=1280,960"]}}
        if debug_port:
            caps["goog:chromeOptions"] = {"debuggerAddress": "127.0.0.1:" + debug_port}
        result = driver("/session", "POST", {"capabilities": {"alwaysMatch": caps}})
        self.path = "/session/" + result["sessionId"]
        stack.callback(driver, self.path, "DELETE")
        if url:
            driver(self.path + "/url", "POST", {"url": url})

    def js(self, source, *args):
        return driver(self.path + "/execute/sync", "POST", {"script": source, "args": args})

    def ready(self, selector):
        wait(lambda: self.js("""const e=document.querySelector(arguments[0]);
          return !!(e && e.getClientRects().length && !e.disabled && !e.closest('[inert]'));""", selector), selector)

    def click(self, selector):
        self.ready(selector)
        element = driver(self.path + "/element", "POST", {"using": "css selector", "value": selector})
        driver(self.path + "/element/" + next(iter(element.values())) + "/click", "POST", {})

    def fill(self, selector, value):
        self.ready(selector)
        self.js("""const e=document.querySelector(arguments[0]); e.value=arguments[1];
          e.dispatchEvent(new Event('input',{bubbles:true})); e.dispatchEvent(new Event('change',{bubbles:true}));""", selector, value)

    def value(self, selector):
        self.ready(selector)
        return self.js("return document.querySelector(arguments[0]).value", selector)

    def text(self, selector, text):
        wait(lambda: self.js("""const e=document.querySelector(arguments[0]);
          return !!(e && e.getClientRects().length && e.textContent.includes(arguments[1]));""", selector, text), selector + " update")

    def screenshot(self, name):
        folder = os.environ.get("ADMIN_SCREENSHOTS")
        if folder:
            Path(folder).mkdir(exist_ok=True)
            (Path(folder) / name).write_bytes(base64.b64decode(driver(self.path + "/screenshot")))

    def issued(self):
        key = self.value("#issuedValue")
        self.click("#dismiss")
        return key


def start(stack, args, **kwargs):
    proc = subprocess.Popen(args, **kwargs)
    def stop():
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=15)
    stack.callback(stop)
    return proc


def check_drain(proc, base, bearer):
    address = ("127.0.0.1", urlsplit(base).port)
    body = b'{"title":"Drained","content":""}'
    with socket.create_connection(address, timeout=5) as conn, conn.makefile("rb") as reader:
        headers = (f"POST /notes HTTP/1.1\r\nHost: {address[0]}:{address[1]}\r\n"
                   f"Authorization: Bearer {bearer}\r\nContent-Length: {len(body)}\r\n"
                   "Expect: 100-continue\r\nConnection: close\r\n\r\n")
        conn.sendall(headers.encode())
        assert b"100 Continue" in reader.readline()
        assert reader.readline() == b"\r\n"
        proc.terminate()
        def closed():
            try:
                with socket.create_connection(address, timeout=1):
                    return False
            except ConnectionRefusedError:
                return True
        wait(closed, "shutdown to stop accepting requests")
        conn.sendall(body)
        assert b"201 Created" in reader.readline()
    assert proc.wait(timeout=15) == 0
    print("SIGTERM drained an accepted note creation.", flush=True)


def exercise(executable):
    with TemporaryDirectory() as directory, ExitStack() as stack:
        root = Path(directory)
        start(stack, ["chromedriver", "--port=9515"], stdout=subprocess.DEVNULL)
        wait(lambda: driver("/status")["ready"], "ChromeDriver")
        assert shutil.which("xdg-open"), "Install xdg-utils to verify desktop launch"
        profile = root / "admin-chrome"
        browser = root / "default-browser"
        browser.write_text('#!/bin/sh\necho $$ > "$BROWSER_PID"\nexec google-chrome --headless=new --disable-dev-shm-usage --remote-debugging-port=0 --user-data-dir="$PROFILE" "$@"\n')
        browser.chmod(0o700)
        pid_file = root / "browser.pid"
        env = dict(os.environ, BROWSER=str(browser), PROFILE=str(profile), XDG_CONFIG_HOME=directory,
                   BROWSER_PID=str(pid_file), XDG_CURRENT_DESKTOP="generic", DISPLAY="", WAYLAND_DISPLAY="", DESKTOP_SESSION="")
        proc = start(stack, [executable], cwd=root, env=env)
        pid = int(wait(pid_file.read_text, "xdg-open to invoke the configured browser"))
        def stop_browser():
            try:
                fd = os.pidfd_open(pid)
            except ProcessLookupError:
                return
            try:
                signal.pidfd_send_signal(fd, signal.SIGTERM)
                assert select.select([fd], [], [], 10)[0], "Chrome did not finish writing its profile"
            finally:
                os.close(fd)
        stack.callback(stop_browser)
        port_file = profile / "DevToolsActivePort"
        port = wait(port_file.read_text, "Chrome to start").splitlines()[0]
        admin = Browser(stack, debug_port=port)
        driver(admin.path + "/window/rect", "POST", {"width": 1280, "height": 960})
        admin.ready("#firstEmail")
        base = admin.js("return location.origin") + "/"
        assert base.startswith("http://127.0.0.1:") and admin.js("return document.querySelector('#codeLabel').hidden")
        admin.fill("#domain", "example.org")
        admin.fill("#firstEmail", "admin@example.org")
        admin.click("#setupForm button")
        admin_key = admin.issued()
        admin.click("#toAdmin")
        keys = {}
        for name in ["alice","bob"]:
            admin.click("#newObject")
            admin.fill("#userEmail", name+"@example.org")
            admin.click("#userForm button")
            keys[name] = admin.issued()
            admin.click("#backDirectory")
        admin.screenshot("users.png")
        admin.click("#showTeams")
        admin.click("#newObject")
        admin.fill("#teamName", "Writing")
        admin.click("#teamForm button")
        admin.text("#relationEmpty", "No members yet")
        admin.fill("#memberEmail","bob@example.org")
        admin.click("#addMembership")
        admin.text("#relationships","bob@example.org")
        assert admin.js("return document.querySelector('#relationships').children.length") == 1
        admin.screenshot("team.png")
        admin.click("#showUsers")
        admin.click(".directory-entry[data-key=bob]")
        admin.text("#profileEmail","bob@example.org")
        admin.text("#relationships","Writing")
        admin.screenshot("user.png")
        driver(admin.path + "/window/rect", "POST", {"width": 400, "height": 840})
        assert admin.js("return document.documentElement.scrollWidth <= window.innerWidth")
        admin.screenshot("user-mobile.png")
        driver(admin.path + "/window/rect", "POST", {"width": 1280, "height": 960})
        admin.click("#rotate")
        assert "bob@example.org" in driver(admin.path + "/alert/text")
        driver(admin.path + "/alert/accept", "POST", {})
        keys["bob"] = admin.issued()
        print("Administrator provisioned two users and assigned Bob to Writing.", flush=True)

        alice, bob = (Browser(stack, base) for _ in range(2))
        for name, browser in [("alice", alice), ("bob", bob)]:
            browser.fill("#loginEmail",name+"@example.org")
            browser.fill("#credential",keys[name])
            browser.click("#loginForm button")
            browser.text("#who",name+"@example.org")
        alice.click("#newNote")
        alice.fill("#title","Handoff")
        alice.fill("#content","First draft")
        alice.click("#save")
        alice.click("#sharing")
        alice.fill("#grant","edit")
        alice.click("#shareForm button")
        alice.text("#shares","Can edit")
        bob.click("#refresh")
        bob.click(".note-item")
        bob.click("#edit")
        assert bob.value("#content") == "First draft"
        alice.click("#edit")
        alice.text("#status","Another editing session")
        bob.fill("#content","Revised draft")
        admin.click("#relationships button")
        admin.text("#relationEmpty","No team memberships")
        bob.click("#save")
        bob.text("#status","draft is still in the editor")
        assert bob.value("#content") == "Revised draft"
        assert admin.js("return document.querySelector('#addMembership').disabled")
        team_id = admin.js("return Array.from(document.querySelector('#memberTeam').options).find(o => o.text === 'Writing').value")
        admin.fill("#memberTeam", team_id)
        admin.click("#addMembership")
        admin.text("#relationships","Writing")
        bob.click("#renew")
        bob.text("#status","Lease renewed")
        bob.click("#save")
        bob.text("#status","Note saved")
        bob.click("#finish")
        alice.click("#edit")
        assert alice.value("#content") == "Revised draft"
        alice.click("#finish")
        print("Competing lease rejected; failed save preserved the draft; restored membership allowed renewal and save; next acquisition returned the revision.", flush=True)
        admin.click("#signout")
        admin.fill("#loginEmail", "Bob@EXAMPLE.org")
        admin.fill("#credential", admin_key)
        admin.click("#loginForm button")
        admin.text("#status", "email address and access credential do not match")
        assert admin.js("return me === null && bearer === null && document.querySelector('#account').hidden")
        admin.fill("#credential", keys["bob"])
        admin.click("#loginForm button")
        admin.text("#who", "bob@example.org")
        assert admin.js("return [me.email, me.admin]") == ["bob@example.org", False]
        assert not admin.js("return document.querySelector('#toAdmin').getClientRects().length")
        admin.click("#newNote")
        admin.fill("#title", "After switching accounts")
        admin.click("#save")
        admin.text("#metadata", "bob · Updated")
        database = (root / "bstaq-note-app" / "notes.db").as_uri() + "?mode=ro"
        with sqlite3.connect(database, uri=True) as db:
            assert db.execute("SELECT owner_id FROM notes WHERE title=?", ("After switching accounts",)).fetchall() == [("bob",)]
        print("Same-tab administrator sign-out and ordinary-user sign-in returned Bob from /me, hid Administration and stored Bob as note owner.", flush=True)
        check_drain(proc, base, keys["alice"])


if __name__ == "__main__":
    exercise(str(Path(sys.argv[1]).resolve()))
