"""Observe a two-miss heartbeat through successive monitor detail responses."""

from datetime import datetime
import time


def failures_after(document, check_time):
    return [check for check in document["checks"]
            if datetime.fromisoformat(check["startCheck"]) > datetime.fromisoformat(check_time)]


def observe_overdue(monitor_detail, check_time, initial_change, interval, *, reference):
    first = None
    pending = None
    deadline = time.monotonic() + 4 * interval + 10
    while time.monotonic() < deadline:
        document = monitor_detail()
        failures = failures_after(document, check_time)
        for check in failures:
            assert check["isUp"] is False and check["reason"] is None and check["responseTime"] is None
        if pending is not None:
            assert failures == pending, "The two missed checks changed before the monitor state settled."
        if len(failures) == 1:
            assert document["isUp"] is True and document["lastChange"] == initial_change
            first = failures[0]
        elif len(failures) >= 2:
            assert first is not None, "The first failed check was not observed before the threshold."
            assert failures[-1] == first, "The first failed check changed or disappeared."
            # The reference reads the monitor before fetching its checks.
            # Allow one observation across that boundary, within the original deadline.
            if reference and pending is None and len(failures) == 2 and document["isUp"] is True:
                assert document["lastChange"] == initial_change
                pending = failures
                time.sleep(0.22)
                continue
            assert document["isUp"] is False, "The second missed check did not mark the monitor down."
            assert document["lastChange"] != initial_change
            actual = datetime.fromisoformat(document["lastChange"])
            down = datetime.fromisoformat(failures[-2]["startCheck"])
            assert 0 <= (actual - down).total_seconds() < 0.0011
            return document
        time.sleep(0.22)
    raise AssertionError("The two scheduled overdue checks were not observed.")
