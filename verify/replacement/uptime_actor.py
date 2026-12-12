import os
from http.cookiejar import MozillaCookieJar
from pathlib import Path
from urllib.parse import urlsplit

from session_check import Browser, reference_signup


def local_actor_directory(base):
    directory = os.environ.get("REPLACEMENT_UPTIME_ACTOR_DIR")
    if directory:
        origin = urlsplit(base)
        assert (origin.scheme, origin.hostname) == ("http", "127.0.0.1") and origin.port
        return Path(directory)
    return None


def save_uptime_actors(base, owner, outsider):
    directory = local_actor_directory(base)
    if directory is None:
        return
    (directory / "origin").write_text(base)
    for role, actor in (("owner", owner), ("outsider", outsider)):
        jar = MozillaCookieJar(directory / (role + ".cookies"))
        for cookie in actor.cookies:
            jar.set_cookie(cookie)
        jar.save(ignore_discard=True)


def reference_uptime_actor(base, email, role):
    directory = local_actor_directory(base)
    if directory is None:
        return reference_signup(base, email)[0]
    assert (directory / "origin").read_text() == base and role in ("owner", "outsider")
    actor = Browser(base)
    jar = MozillaCookieJar(directory / (role + ".cookies"))
    jar.load(ignore_discard=True)
    for cookie in jar:
        actor.cookies.set_cookie(cookie)
    return actor
