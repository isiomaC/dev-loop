import unittest
from paginate import paginate

class HiddenTests(unittest.TestCase):
    def test_partial_last_page(self):
        r = paginate(list(range(10)), 4, 3)
        self.assertEqual(r["items"], [9])
        self.assertEqual(r["pages"], 4)
        self.assertFalse(r["has_next"])
        self.assertTrue(r["has_prev"])

    def test_page_past_end(self):
        r = paginate(list(range(10)), 5, 3)
        self.assertEqual(r["items"], [])
        self.assertFalse(r["has_next"])

    def test_empty_input(self):
        r = paginate([], 1, 5)
        self.assertEqual(r["pages"], 0)
        self.assertEqual(r["items"], [])
        self.assertFalse(r["has_next"])

    def test_invalid_args(self):
        with self.assertRaises(ValueError):
            paginate([1], 0, 5)
        with self.assertRaises(ValueError):
            paginate([1], 1, 0)

if __name__ == "__main__":
    unittest.main()
