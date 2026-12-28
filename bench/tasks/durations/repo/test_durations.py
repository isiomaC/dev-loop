import unittest
from durations import parse_duration

class VisibleTests(unittest.TestCase):
    def test_seconds(self):
        self.assertEqual(parse_duration("90s"), 90)

    def test_combined(self):
        self.assertEqual(parse_duration("1h30m"), 5400)

if __name__ == "__main__":
    unittest.main()
