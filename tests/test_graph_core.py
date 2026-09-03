import hashlib
import json
import tempfile
import unittest
from pathlib import Path

from lib.dev_loop_graph import (
    GraphError, KnowledgeGraph, RunKB, assemble_prompt, expand_batches,
    filter_lock_conflicts, parse_graph, ready_nodes,
)


GRAPH = """# Graph
- [ ] a Audit routes
  **Agent:** tester
  **Scope:** inspect routes
  **Depends:** []
  **Writes:** routes.audit
  **Locks:** [routes]
- [ ] b Audit auth
  **Agent:** tester
  **Scope:** inspect auth
  **Depends:** []
  **Writes:** [auth.audit]
  **Locks:** routes
- [ ] sum Summarize
  **Agent:** documenter
  **Scope:** report
  **Depends:** [a, b]
  **Reads:** [routes.audit, auth.audit]
  **Writes:** summary.report
  **Verify:**
  - report exists
"""


class ParserSchedulerTests(unittest.TestCase):
    def test_parser_reads_fields_and_rejects_cycle(self):
        nodes = parse_graph(GRAPH)
        self.assertEqual(nodes["sum"].depends, ["a", "b"])
        self.assertEqual(nodes["a"].writes, ["routes.audit"])
        cyclic = "- [ ] a A\n  **Depends:** [b]\n- [ ] b B\n  **Depends:** [a]\n"
        with self.assertRaisesRegex(GraphError, "cycle"):
            parse_graph(cyclic)

    def test_parser_rejects_missing_dependency_and_invalid_reads(self):
        with self.assertRaisesRegex(GraphError, "unknown dependency"):
            parse_graph("- [ ] a A\n  **Depends:** [missing]\n")
        with self.assertRaisesRegex(GraphError, "not written"):
            parse_graph("- [ ] a A\n  **Depends:** []\n- [ ] b B\n  **Depends:** [a]\n  **Reads:** [x]\n")

    def test_parser_rejects_unsafe_kb_keys(self):
        for field, key in [("Writes", "../../escape"), ("Writes", "/abs/path"),
                           ("Writes", "-flag"), ("Writes", "x y"), ("Reads", "..")]:
            with self.assertRaisesRegex(GraphError, "unsafe kb key"):
                parse_graph(f"- [ ] a A\n  **Depends:** []\n  **{field}:** [{key}]\n")

    def test_ready_set_handles_done_pending_and_escalated(self):
        nodes = parse_graph(GRAPH)
        statuses = {"a": "done", "b": "escalated", "sum": "pending"}
        self.assertEqual([n.id for n in ready_nodes(nodes, statuses)], [])
        statuses["b"] = "done"
        self.assertEqual([n.id for n in ready_nodes(nodes, statuses)], ["sum"])

    def test_overlapping_locks_are_not_codispatched(self):
        nodes = parse_graph(GRAPH)
        chosen = filter_lock_conflicts([nodes["a"], nodes["b"]], set(), None)
        self.assertEqual([n.id for n in chosen], ["a"])

    def test_eighty_way_fanin_uses_only_batch_summaries(self):
        workers = "\n".join(
            f"- [ ] n{i} Work {i}\n  **Depends:** []\n  **Writes:** raw.{i}" for i in range(80)
        )
        graph = workers + "\n- [ ] final Final\n  **Depends:** [" + ", ".join(f"n{i}" for i in range(80)) + "]\n  **Reads:** [" + ", ".join(f"raw.{i}" for i in range(80)) + "]\n"
        expanded = expand_batches(parse_graph(graph), 30)
        final = expanded["final"]
        self.assertEqual(len(final.depends), 3)
        self.assertTrue(all(key.startswith("final.batch_") for key in final.reads))
        self.assertFalse(any(key.startswith("raw.") for key in final.reads))


class StorageKnowledgeTests(unittest.TestCase):
    def test_run_kb_round_trip_and_prompt_reads_only_declared_keys(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            nodes = parse_graph(GRAPH)
            kb = RunKB(root / ".devloop/kb", nodes)
            kb.complete(nodes["a"], "route result", ["routes/a.py"], "pass")
            kb.complete(nodes["b"], "auth result", ["routes/auth.py"], "pass")
            prompt = assemble_prompt(root, nodes["sum"], kb, None, False)
            self.assertIn("route result", prompt)
            self.assertNotIn("unrelated secret", prompt)
            self.assertEqual(kb.index["nodes"]["a"]["status"], "done")

    def test_fold_latest_and_stale_file_fact_exclusion(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            target = root / "a.py"
            target.write_text("one")
            kg = KnowledgeGraph(root)
            sha = hashlib.sha256(b"one").hexdigest()
            for at, value in [("1", 1), ("2", 2), ("3", 3)]:
                kg.append_entities([{"id": "a.py", "type": "file", "facts": {"v": value}, "file_sha": sha, "at": at}])
            self.assertEqual(kg.current_entities()["a.py"]["facts"]["v"], 3)
            target.write_text("two")
            self.assertEqual(kg.relevant_entities("touch a.py"), [])

    def test_staleness_is_resolved_per_fact_version(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td); target = root / "a.py"; target.write_text("new")
            old_sha = hashlib.sha256(b"old").hexdigest(); new_sha = hashlib.sha256(b"new").hexdigest()
            kg = KnowledgeGraph(root)
            kg.append_entities([
                {"id":"a.py", "type":"file", "facts":{"old_fact":True}, "file_sha":old_sha, "at":"1"},
                {"id":"a.py", "type":"file", "facts":{"new_fact":True}, "file_sha":new_sha, "at":"2"},
            ])
            relevant = kg.relevant_entities("edit a.py")
            self.assertEqual(relevant[0]["facts"], {"new_fact": True})

    def test_checked_node_without_artifact_is_reopened(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td); nodes = parse_graph("- [x] a A\n  **Depends:** []\n  **Writes:** a.out\n")
            kb = RunKB(root / "kb", nodes)
            self.assertEqual(kb.statuses()["a"], "pending")

    def test_stale_running_status_is_pending_after_restart(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td); kb_dir = root / "kb"; kb_dir.mkdir()
            (kb_dir / "index.json").write_text(json.dumps({"nodes": {"a": {
                "status": "running", "depends_on": [], "reads": [], "writes": []
            }}}))
            nodes = parse_graph("- [ ] a A\n  **Depends:** []\n")
            kb = RunKB(kb_dir, nodes)
            self.assertEqual(kb.statuses()["a"], "pending")

    def test_run_kb_merge_never_drops_entries_and_read_only_skips_save(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td); kb_dir = root / "kb"; kb_dir.mkdir()
            before = json.dumps({"nodes": {
                "a": {"status": "done", "depends_on": [], "reads": [], "writes": []},
                "ghost": {"status": "done", "depends_on": [], "reads": [], "writes": []},
            }})
            (kb_dir / "index.json").write_text(before)
            nodes = parse_graph("- [ ] a A\n  **Depends:** []\n")
            kb = RunKB(kb_dir, nodes, read_only=True)
            self.assertIn("ghost", kb.statuses())
            self.assertEqual((kb_dir / "index.json").read_text(), before)  # untouched on disk
            kb = RunKB(kb_dir, nodes)
            saved = json.loads((kb_dir / "index.json").read_text())
            self.assertIn("ghost", saved["nodes"])  # merge preserves parse-absent nodes

    def test_compaction_matches_fold_and_never_removes_raw_log(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            (root / "a.py").write_text("x")
            kg = KnowledgeGraph(root)
            kg.append_entities([{"id": "a.py", "facts": {"v": 1}, "at": "1"}, {"id": "a.py", "facts": {"v": 2}, "at": "2"}])
            snapshot = kg.compact()
            data = json.loads(snapshot.read_text())
            self.assertEqual(data["entities"], list(kg.current_entities().values()))
            self.assertEqual(len(kg.entities_path.read_text().splitlines()), 2)


if __name__ == "__main__":
    unittest.main()
