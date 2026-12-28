import unittest
from intervals import merge_intervals

class HiddenTests(unittest.TestCase):
    def test_unsorted(self):
        self.assertEqual(merge_intervals([(8, 10), (1, 3), (2, 6)]), [(1, 6), (8, 10)])

    def test_touching(self):
        self.assertEqual(merge_intervals([(1, 2), (2, 3)]), [(1, 3)])

    def test_contained(self):
        self.assertEqual(merge_intervals([(1, 10), (2, 3)]), [(1, 10)])

    def test_invalid_interval(self):
        with self.assertRaises(ValueError):
            merge_intervals([(5, 1)])

    def test_input_not_mutated(self):
        data = [(3, 4), (1, 2)]
        merge_intervals(data)
        self.assertEqual(data, [(3, 4), (1, 2)])

    def test_empty(self):
        self.assertEqual(merge_intervals([]), [])

if __name__ == "__main__":
    unittest.main()
