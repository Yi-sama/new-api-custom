import concurrent.futures
import unittest
from test_receipt_policy import REQUEST, ROW
from verify import ReceiptLedger


class VerifyTests(unittest.TestCase):
    def test_late_and_once(self):
        events = iter([[], [], [ROW], [ROW]])
        ledger = ReceiptLedger(lambda *_: next(events), wait=lambda _: None)
        self.assertTrue(ledger.verify(REQUEST))
        self.assertFalse(ledger.verify(REQUEST))

    def test_duplicate_or_wrong_is_not_retried(self):
        for rows in [[ROW, ROW], [dict(ROW, service_tier="default")]]:
            ledger = ReceiptLedger(lambda *_: rows, wait=lambda _: self.fail("unexpected retry"))
            self.assertFalse(ledger.verify(REQUEST))

    def test_expires_and_timeout(self):
        now = [0]
        def advance(delta):
            now[0] += delta
        ledger = ReceiptLedger(lambda *_: [], clock=lambda: now[0], wait=advance)
        self.assertFalse(ledger.verify(REQUEST))
        def too_late(*_):
            advance(.8)
            return [ROW]
        ledger.lookup = too_late
        self.assertFalse(ledger.verify(REQUEST))

    def test_single_use_under_concurrent_delivery(self):
        ledger = ReceiptLedger(lambda *_: [ROW])
        with concurrent.futures.ThreadPoolExecutor(max_workers=12) as pool:
            self.assertEqual(sum(pool.map(ledger.verify, [REQUEST]*40)), 1)

    def test_eligible_model_but_wrong_charge_or_route(self):
        for field in ["free_fast", "ws", "model_mismatch", "cost_positive", "active"]:
            ledger = ReceiptLedger(lambda *_: [dict(ROW, **{field: not ROW[field]})])
            self.assertFalse(ledger.verify(REQUEST))
