import unittest
from unittest.mock import patch

from heartbeat_observation import observe_overdue


def miss(second):
    return {"startCheck": f"2026-12-13T12:00:{second:02d}Z", "isUp": False,
            "reason": None, "responseTime": None}


initial = "2026-12-13T12:00:00Z"
first, second = miss(8), miss(16)
healthy = {"checks": [first], "isUp": True, "lastChange": initial}
pending = {**healthy, "checks": [second, first]}
down = {**pending, "isUp": False, "lastChange": second["startCheck"]}


class HeartbeatObservation(unittest.TestCase):
    def observe(self, *documents, reference=True):
        readings = iter(documents)
        with patch("heartbeat_observation.time") as clock:
            clock.monotonic.side_effect = range(100)
            return observe_overdue(lambda: next(readings, documents[-1]), initial, initial, 8, reference=reference)

    def test_separate_history_and_state_reads(self):
        self.assertEqual(self.observe(healthy, pending, down), down)

    def test_atomic_update(self):
        self.assertEqual(self.observe(healthy, down, reference=False), down)

    def test_reject_inconsistent_or_incomplete_transitions(self):
        for documents in [
            (down,), (healthy, pending), (healthy, {**down, "checks": [second, miss(9)]}, down),
            (healthy, {**down, "lastChange": first["startCheck"]}, down),
            (healthy, {**pending, "lastChange": second["startCheck"]}, down),
            (healthy, pending, healthy, down), (healthy, pending, pending, down),
        ]:
            with self.subTest(documents=documents), self.assertRaises(AssertionError):
                self.observe(*documents)

    def test_candidate_cannot_publish_a_partial_update(self):
        with self.assertRaises(AssertionError):
            self.observe(healthy, pending, down, reference=False)


if __name__ == "__main__":
    unittest.main()
