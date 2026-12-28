import unittest
from roman import to_roman

class HiddenTests(unittest.TestCase):
    def test_subtractive(self):
        self.assertEqual(to_roman(4), "IV")
        self.assertEqual(to_roman(9), "IX")
        self.assertEqual(to_roman(40), "XL")
        self.assertEqual(to_roman(90), "XC")
        self.assertEqual(to_roman(400), "CD")

    def test_five_family(self):
        self.assertEqual(to_roman(5), "V")
        self.assertEqual(to_roman(8), "VIII")
        self.assertEqual(to_roman(14), "XIV")

    def test_year(self):
        self.assertEqual(to_roman(1994), "MCMXCIV")

    def test_max(self):
        self.assertEqual(to_roman(3999), "MMMCMXCIX")

    def test_range(self):
        with self.assertRaises(ValueError):
            to_roman(0)
        with self.assertRaises(ValueError):
            to_roman(4000)

if __name__ == "__main__":
    unittest.main()
