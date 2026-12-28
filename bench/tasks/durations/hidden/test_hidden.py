import unittest
from durations import parse_duration

class HiddenTests(unittest.TestCase):
    def test_days(self):
        self.assertEqual(parse_duration("2d"), 172800)

    def test_case_and_spaces(self):
        self.assertEqual(parse_duration("1H 15m 10S"), 4510)

    def test_empty_raises(self):
        with self.assertRaises(ValueError):
            parse_duration("")

    def test_bare_number_raises(self):
        with self.assertRaises(ValueError):
            parse_duration("10")

    def test_unknown_unit_raises(self):
        with self.assertRaises(ValueError):
            parse_duration("5x")

if __name__ == "__main__":
    unittest.main()
