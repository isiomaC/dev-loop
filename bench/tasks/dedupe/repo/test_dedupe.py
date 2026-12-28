import unittest
from dedupe import dedupe

class VisibleTests(unittest.TestCase):
    def test_keeps_first_occurrence_order(self):
        self.assertEqual(dedupe([3, 1, 3, 2, 1]), [3, 1, 2])

    def test_strings(self):
        self.assertEqual(dedupe(["b", "a", "b"]), ["b", "a"])

if __name__ == "__main__":
    unittest.main()
