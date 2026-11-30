"""Render a disposable loopback page with the available Chromium binary."""
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit


def dump_dom(url: str) -> str:
    assert urlsplit(url).hostname == "127.0.0.1"
    configured = os.environ.get("GOODSENTRY_TEST_CHROMIUM")
    cached = sorted((Path.home() / ".cache/ms-playwright").glob(
        "chromium_headless_shell-*/chrome-headless-shell-linux64/chrome-headless-shell"
    ))
    browser = configured or shutil.which("google-chrome") or shutil.which("chromium") or (cached[-1] if cached else None)
    assert browser, "Set GOODSENTRY_TEST_CHROMIUM to a Chromium executable"
    with TemporaryDirectory() as profile:
        return subprocess.run([
            browser, "--headless", "--no-sandbox", "--disable-gpu", "--disable-background-networking",
            "--no-first-run", f"--user-data-dir={profile}", "--dump-dom", "--virtual-time-budget=8000", url,
        ], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, check=True, timeout=30).stdout
