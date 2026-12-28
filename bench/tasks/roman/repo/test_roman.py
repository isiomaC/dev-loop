import unittest
from roman import to_roman

class VisibleTests(unittest.TestCase):
    def test_small(self):
        self.assertEqual(to_roman(1), "I")
        self.assertEqual(to_roman(3), "III")
        self.assertEqual(to_roman(5), "V")

    def test_composite(self):
        self.assertEqual(to_roman(58), "LVIII")

if __name__ == "__main__":
    unittest.main()
