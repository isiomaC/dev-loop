import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path


REPO = Path(__file__).resolve().parents[1]
CLI = REPO / "bin/dev-loop"


class GraphCliTests(unittest.TestCase):
    def project(self):
        td = tempfile.TemporaryDirectory(); root = Path(td.name)
        subprocess.run(["git", "init", "-q", str(root)], check=True)
        subprocess.run(["git", "-C", str(root), "config", "user.email", "test@example.com"], check=True)
        subprocess.run(["git", "-C", str(root), "config", "user.name", "Test"], check=True)
        subprocess.run([str(CLI), "init", str(root)], check=True, capture_output=True, text=True)
        subprocess.run(["git", "-C", str(root), "add", "."], check=True)
        subprocess.run(["git", "-C", str(root), "commit", "-qm", "init"], check=True)
        return td, root

    def test_status_is_graph_aware(self):
        td, root = self.project()
        with td:
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n- [ ] b B\n  **Depends:** [a]\n")
            result = subprocess.run([str(CLI), "status", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
            self.assertIn("ready: 1", result.stdout)
            self.assertIn("blocked: 1", result.stdout)

    def test_kg_query_show_and_compact(self):
        td, root = self.project()
        with td:
            knowledge = root / ".devloop/knowledge"; knowledge.mkdir()
            (knowledge / "entities.jsonl").write_text(json.dumps({"id":"a", "facts":{"x":1}, "at":"1"}) + "\n")
            (knowledge / "relations.jsonl").write_text(json.dumps({"from":"a", "predicate":"depends-on", "to":"b", "at":"1"}) + "\n")
            query = subprocess.run([str(CLI), "kg", "query", "a", "--depth", "2", str(root)], text=True, capture_output=True)
            self.assertEqual(query.returncode, 0, query.stderr); self.assertIn('"depends-on"', query.stdout)
            compact = subprocess.run([str(CLI), "kg", "compact", str(root)], text=True, capture_output=True)
            self.assertEqual(compact.returncode, 0, compact.stderr)
            show = subprocess.run([str(CLI), "kg", "show", str(root)], text=True, capture_output=True)
            self.assertEqual(show.returncode, 0, show.stderr); self.assertIn('"entities"', show.stdout)

    def test_graph_plan_makes_one_architect_call(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("#!/usr/bin/env python3\nimport pathlib,sys\np=pathlib.Path('.devloop/count'); p.write_text(str(int(p.read_text())+1) if p.exists() else '1')\npathlib.Path('.devloop/GRAPH.md').write_text('- [ ] a A\\n  **Depends:** []\\n')\n")
            fake.chmod(0o755)
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD_ARCHITECT="{fake}"\n')
            result = subprocess.run([str(CLI), "graph", "plan", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual((root / ".devloop/count").read_text(), "1")

    def test_continue_rejects_non_devloop_branch(self):
        td, root = self.project()
        with td:
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n")
            result = subprocess.run([str(CLI), "graph", str(root), "--continue"], text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("--continue requires", result.stderr)

    def test_graph_plan_includes_task_description(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("#!/usr/bin/env python3\nimport pathlib,sys\npathlib.Path('.devloop/prompt').write_text(sys.argv[1])\npathlib.Path('.devloop/GRAPH.md').write_text('- [ ] a A\\n  **Depends:** []\\n')\n")
            fake.chmod(0o755); (root / ".devloop/config.sh").write_text(f'AGENT_CMD_ARCHITECT="{fake}"\n')
            result = subprocess.run([str(CLI), "graph", "plan", str(root), "Audit auth routes"], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("Audit auth routes", (root / ".devloop/prompt").read_text())

    def test_graph_run_fanout_fanin_and_extraction(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("""#!/usr/bin/env python3
import json,os,pathlib,sys,time
root=pathlib.Path('.')
project=pathlib.Path(os.environ['DEV_LOOP_PROJECT_ROOT'])
if len(sys.argv)>1:
 p=sys.argv[1]; node=p.split('ID: ',1)[1].splitlines()[0]
 with (project/'.devloop/order').open('a') as f: f.write('start '+node+'\\n')
 time.sleep(.08)
 (root/(node+'.txt')).write_text(node)
 with (project/'.devloop/order').open('a') as f: f.write('end '+node+'\\n')
 print('completed '+node)
else:
 p=sys.stdin.read()
 if p.startswith('Extract durable'):
  assert 'Exact diff:' in p and '.txt' in p
  print(json.dumps({'entities':[{'id':'project','type':'concept','facts':{'ok':True}}], 'relations':[]}))
 else: print('Status: PASS')
""")
            fake.chmod(0o755)
            graph = """- [ ] a A
  **Agent:** tester
  **Depends:** []
  **Writes:** a.out
- [ ] b B
  **Agent:** tester
  **Depends:** []
  **Writes:** b.out
- [ ] final Final
  **Agent:** documenter
  **Depends:** [a, b]
  **Reads:** [a.out, b.out]
  **Writes:** final.out
"""
            (root / ".devloop/GRAPH.md").write_text(graph)
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{fake}"\nCHECKER_CMD="{fake}"\nAGENT_CMD_EXTRACTOR="{fake}"\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
            order = (root / ".devloop/order").read_text().splitlines()
            self.assertLess(order.index("start a"), min(order.index("end a"), order.index("end b")))
            self.assertLess(order.index("start b"), min(order.index("end a"), order.index("end b")))
            self.assertLess(order.index("end a"), order.index("start final"))
            self.assertLess(order.index("end b"), order.index("start final"))
            entities = (root / ".devloop/knowledge/entities.jsonl").read_text().splitlines()
            self.assertEqual(len(entities), 3)
            index = json.loads((root / ".devloop/kb/index.json").read_text())
            self.assertTrue(all(n["status"] == "done" for n in index["nodes"].values()))
            self.assertEqual(json.loads((root / ".devloop/kb/a.out.json").read_text())["files_changed"], ["a.txt"])
            commits = subprocess.run(["git", "-C", str(root), "rev-list", "--count", "HEAD"], text=True, capture_output=True, check=True)
            self.assertGreaterEqual(int(commits.stdout), 5)

    def test_overlapping_locks_serialize_end_to_end(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("""#!/usr/bin/env python3
import json,os,pathlib,sys,time
p=sys.argv[1] if len(sys.argv)>1 else sys.stdin.read(); project=pathlib.Path(os.environ['DEV_LOOP_PROJECT_ROOT'])
if len(sys.argv)>1:
 node=p.split('ID: ',1)[1].splitlines()[0]
 with (project/'.devloop/order').open('a') as f:f.write('start '+node+'\\n')
 time.sleep(.05)
 with (project/'.devloop/order').open('a') as f:f.write('end '+node+'\\n')
 print('ok')
elif p.startswith('Extract durable'): print(json.dumps({'entities':[],'relations':[]}))
else: print('Status: PASS')
"""); fake.chmod(0o755)
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n  **Locks:** [shared]\n- [ ] b B\n  **Depends:** []\n  **Locks:** [shared]\n")
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{fake}"\nCHECKER_CMD="{fake}"\nAGENT_CMD_EXTRACTOR="{fake}"\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True); subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout + (root / ".devloop/STATE.md").read_text())
            order = (root / ".devloop/order").read_text().splitlines()
            self.assertEqual(order, ["start a", "end a", "start b", "end b"])

    def test_nonzero_agent_and_invalid_extractor_never_complete(self):
        for body in ["print('looks good');raise SystemExit(3)", "print('changed')"]:
            td, root = self.project()
            with td:
                agent = root / "agent.py"; agent.write_text("#!/usr/bin/env python3\n" + body + "\n"); agent.chmod(0o755)
                checker = root / "checker.py"; checker.write_text("#!/usr/bin/env python3\nimport sys\np=sys.stdin.read();print('not-json' if p.startswith('Extract durable') else 'Status: PASS')\n"); checker.chmod(0o755)
                (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n")
                (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{agent}"\nCHECKER_CMD="{checker}"\nPER_TASK_MAX_RETRIES=1\n')
                result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
                self.assertNotEqual(result.returncode, 0)
                index = json.loads((root / ".devloop/kb/index.json").read_text())
                self.assertEqual(index["nodes"]["a"]["status"], "escalated")

    def test_graph_run_enforces_iteration_budget(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("#!/usr/bin/env python3\nimport json,sys\np=sys.argv[1] if len(sys.argv)>1 else sys.stdin.read()\nprint(json.dumps({'entities':[],'relations':[]}) if p.startswith('Extract durable') else ('ok' if len(sys.argv)>1 else 'Status: PASS'))\n")
            fake.chmod(0o755)
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n  **Locks:** [one]\n- [ ] b B\n  **Depends:** []\n  **Locks:** [one]\n")
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{fake}"\nCHECKER_CMD="{fake}"\nMAX_ITERS=1\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True); subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0); self.assertIn("MAX_ITERS=1", result.stderr)
            statuses = {k:v["status"] for k,v in json.loads((root / ".devloop/kb/index.json").read_text())["nodes"].items()}
            self.assertEqual(statuses, {"a":"done", "b":"pending"})

    def test_escalated_dependency_blocks_fanin(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("#!/usr/bin/env python3\nimport sys\np=sys.argv[1] if len(sys.argv)>1 else sys.stdin.read()\nprint('ESCALATE forced' if 'ID: bad' in p else 'Status: PASS')\n")
            fake.chmod(0o755)
            (root / ".devloop/GRAPH.md").write_text("- [ ] bad Bad\n  **Depends:** []\n  **Writes:** bad.out\n- [ ] good Good\n  **Depends:** []\n  **Writes:** good.out\n- [ ] final Final\n  **Depends:** [bad, good]\n  **Reads:** [bad.out, good.out]\n")
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{fake}"\nCHECKER_CMD="{fake}"\n')
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("WARNING: final blocked", result.stderr)
            self.assertFalse((root / "final.txt").exists())

    def test_partial_escalation_blocks_fanin(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("""#!/usr/bin/env python3
import json, pathlib, sys
p = sys.argv[1] if len(sys.argv) > 1 else sys.stdin.read()
if len(sys.argv) > 1:
    node = p.split('ID: ', 1)[1].splitlines()[0]
    if node == 'bad':
        print('ESCALATE forced')
    else:
        pathlib.Path(node + '.txt').write_text(node)
        print('completed ' + node)
else:
    print(json.dumps({'entities': [], 'relations': []}) if p.startswith('Extract durable') else 'Status: PASS')
""")
            fake.chmod(0o755)
            (root / ".devloop/GRAPH.md").write_text("- [ ] bad Bad\n  **Depends:** []\n  **Writes:** bad.out\n- [ ] good Good\n  **Depends:** []\n  **Writes:** good.out\n- [ ] final Final\n  **Depends:** [bad, good]\n  **Reads:** [bad.out, good.out]\n")
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{fake}"\nCHECKER_CMD="{fake}"\nAGENT_CMD_EXTRACTOR="{fake}"\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("WARNING: final blocked", result.stderr)
            self.assertFalse((root / "final.txt").exists())
            index = json.loads((root / ".devloop/kb/index.json").read_text())
            self.assertEqual(index["nodes"]["good"]["status"], "done")
            self.assertEqual(index["nodes"]["bad"]["status"], "escalated")
            self.assertIn("bad:", (root / ".devloop/.escalated").read_text())

    def test_continue_flag_before_root(self):
        td, root = self.project()
        with td:
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n")
            result = subprocess.run([str(CLI), "graph", "--continue", str(root)], text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("--continue requires", result.stderr)

    def test_no_changes_node_skips_reviewer_and_completes(self):
        td, root = self.project()
        with td:
            agent = root / "agent.py"
            agent.write_text("#!/usr/bin/env python3\nprint('nothing to do')\n")
            agent.chmod(0o755)
            checker = root / "checker.py"
            checker.write_text("#!/usr/bin/env python3\nimport sys\nsys.stdin.read()\nprint('Status: FAIL')\n")
            checker.chmod(0o755)
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n")
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{agent}"\nCHECKER_CMD="{checker}"\nPER_TASK_MAX_RETRIES=1\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
            index = json.loads((root / ".devloop/kb/index.json").read_text())
            self.assertEqual(index["nodes"]["a"]["status"], "done")

    def test_invalid_extractor_output_still_yields_done(self):
        td, root = self.project()
        with td:
            agent = root / "agent.py"
            agent.write_text("#!/usr/bin/env python3\nimport pathlib, sys\nif len(sys.argv) > 1:\n    pathlib.Path('out.txt').write_text('work')\n    print('changed')\n")
            agent.chmod(0o755)
            checker = root / "checker.py"
            checker.write_text("#!/usr/bin/env python3\nimport sys\np = sys.stdin.read()\nprint('not-json' if p.startswith('Extract durable') else 'Status: PASS')\n")
            checker.chmod(0o755)
            (root / ".devloop/GRAPH.md").write_text("- [ ] a A\n  **Depends:** []\n")
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{agent}"\nCHECKER_CMD="{checker}"\nPER_TASK_MAX_RETRIES=1\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
            index = json.loads((root / ".devloop/kb/index.json").read_text())
            self.assertEqual(index["nodes"]["a"]["status"], "done")

    def test_status_after_batched_run_preserves_index(self):
        td, root = self.project()
        with td:
            fake = root / "fake.py"
            fake.write_text("""#!/usr/bin/env python3
import json, pathlib, sys
p = sys.argv[1] if len(sys.argv) > 1 else sys.stdin.read()
if len(sys.argv) > 1:
    node = p.split('ID: ', 1)[1].splitlines()[0]
    pathlib.Path(node + '.txt').write_text(node)
    print('completed ' + node)
else:
    print(json.dumps({'entities': [], 'relations': []}) if p.startswith('Extract durable') else 'Status: PASS')
""")
            fake.chmod(0o755)
            workers = "\n".join(f"- [ ] n{i} W{i}\n  **Depends:** []\n  **Writes:** raw.{i}" for i in range(4))
            graph = workers + "\n- [ ] final Final\n  **Depends:** [" + ", ".join(f"n{i}" for i in range(4)) + "]\n  **Reads:** [" + ", ".join(f"raw.{i}" for i in range(4)) + "]\n"
            (root / ".devloop/GRAPH.md").write_text(graph)
            (root / ".devloop/config.sh").write_text(f'AGENT_CMD="{fake}"\nCHECKER_CMD="{fake}"\nAGENT_CMD_EXTRACTOR="{fake}"\nGRAPH_BATCH_SIZE=3\n')
            (root / ".devloop/gate.sh").write_text("#!/usr/bin/env bash\nexit 0\n")
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-qm", "graph"], check=True)
            result = subprocess.run([str(CLI), "graph", str(root)], text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
            index = json.loads((root / ".devloop/kb/index.json").read_text())
            self.assertEqual(index["nodes"]["final"]["depends_on"], ["final__batch_1", "final__batch_2"])
            count = len(index["nodes"])
            status = subprocess.run([str(CLI), "status", str(root)], text=True, capture_output=True)
            self.assertEqual(status.returncode, 0, status.stderr + status.stdout)
            after = json.loads((root / ".devloop/kb/index.json").read_text())
            self.assertEqual(len(after["nodes"]), count)
            self.assertEqual(after["nodes"]["final"]["depends_on"], ["final__batch_1", "final__batch_2"])


if __name__ == "__main__": unittest.main()
