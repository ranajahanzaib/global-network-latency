import sqlite3
import unittest

from dev_database import migrate


class MigrationTests(unittest.TestCase):
    def test_migrations_are_repeatable(self):
        with sqlite3.connect(":memory:") as connection:
            migrate(connection)
            migrate(connection)
            self.assertEqual(connection.execute("PRAGMA user_version").fetchone()[0], 1)
            self.assertEqual(
                connection.execute("SELECT count(*) FROM bootstrap_snapshots").fetchone()[0], 0
            )

    def test_newer_database_is_rejected(self):
        with sqlite3.connect(":memory:") as connection:
            connection.execute("PRAGMA user_version = 999")
            with self.assertRaises(ValueError):
                migrate(connection)


if __name__ == "__main__":
    unittest.main()
