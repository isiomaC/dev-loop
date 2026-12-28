import unittest
from slugify import slugify

class HiddenTests(unittest.TestCase):
    def test_accents(self):
        self.assertEqual(slugify("Caf\u00e9 Ol\u00e9"), "cafe-ole")

    def test_trim_hyphens(self):
        self.assertEqual(slugify("--x--"), "x")

    def test_empty(self):
        self.assertEqual(slugify(""), "")
        self.assertEqual(slugify("   "), "")

    def test_punctuation_runs(self):
        self.assertEqual(slugify("a...b"), "a-b")
        self.assertEqual(slugify("A&B"), "a-b")

    def test_digits(self):
        self.assertEqual(slugify("Top 10 Tips!"), "top-10-tips")

if __name__ == "__main__":
    unittest.main()
