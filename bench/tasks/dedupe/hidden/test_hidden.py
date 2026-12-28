import unittest
from dedupe import dedupe

class HiddenTests(unittest.TestCase):
    def test_key(self):
        self.assertEqual(dedupe(["a", "A", "b", "B"], key=str.lower), ["a", "b"])

    def test_generator_input(self):
        self.assertEqual(dedupe(x % 3 for x in range(10)), [0, 1, 2])

    def test_empty(self):
        self.assertEqual(dedupe([]), [])

    def test_none_values(self):
        self.assertEqual(dedupe([None, 1, None]), [None, 1])

if __name__ == "__main__":
    unittest.main()
