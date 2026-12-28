import unittest
from paginate import paginate

class VisibleTests(unittest.TestCase):
    def test_middle_page(self):
        r = paginate(list(range(9)), 2, 3)
        self.assertEqual(r["items"], [3, 4, 5])
        self.assertEqual(r["total"], 9)
        self.assertEqual(r["pages"], 3)
        self.assertTrue(r["has_next"])
        self.assertTrue(r["has_prev"])

    def test_first_page(self):
        r = paginate(list(range(9)), 1, 3)
        self.assertEqual(r["items"], [0, 1, 2])
        self.assertFalse(r["has_prev"])

if __name__ == "__main__":
    unittest.main()
