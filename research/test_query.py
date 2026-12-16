import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from query import MAX_QUERY_BYTES, run_query


class QueryTests(unittest.TestCase):
    def test_select_and_truncation(self):
        result = run_query("SELECT i FROM range(3) AS t(i) ORDER BY i", 2)
        self.assertEqual(result, {"columns": ["i"], "rows": [(0,), (1,)], "truncated": True})
        self.assertFalse(run_query("SELECT 1", 1)["truncated"])

    def test_rejects_writes_multiple_statements_and_invalid_bounds(self):
        for sql in ("CREATE TABLE t(i INTEGER)", "SELECT 1; SELECT 2", "", " " * (MAX_QUERY_BYTES + 1)):
            with self.subTest(sql=sql[:30]), self.assertRaises(ValueError):
                run_query(sql)
        with self.assertRaises(ValueError):
            run_query("SELECT 1", 0)

    def test_reads_local_csv(self):
        with TemporaryDirectory() as directory:
            source = Path(directory) / "observations.csv"
            source.write_text("value\n1\n2\n", encoding="utf-8")
            result = run_query(f"SELECT sum(value) AS total FROM read_csv_auto('{source}')")
            self.assertEqual(result["rows"], [(3,)])


if __name__ == "__main__":
    unittest.main()
