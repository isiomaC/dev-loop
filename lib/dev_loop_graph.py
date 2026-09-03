#!/usr/bin/env python3
"""Graph execution and persistent knowledge core for dev-loop (stdlib only)."""
from __future__ import annotations

import concurrent.futures
import dataclasses
import datetime as dt
import hashlib
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import threading
from pathlib import Path
from typing import Iterable


class GraphError(ValueError):
    pass


@dataclasses.dataclass
class Node:
    id: str
    description: str
    checked: bool = False
    agent: str = "implementer"
    scope: str = ""
    depends: list[str] = dataclasses.field(default_factory=list)
    reads: list[str] = dataclasses.field(default_factory=list)
    writes: list[str] = dataclasses.field(default_factory=list)
    locks: list[str] = dataclasses.field(default_factory=list)
    verify: list[str] = dataclasses.field(default_factory=list)
    synthetic: bool = False


def _list(value: str) -> list[str]:
    value = value.strip()
    if value.startswith("[") and value.endswith("]"):
        value = value[1:-1]
    return [part.strip().strip("'\"") for part in value.split(",") if part.strip()]


def parse_graph(text: str) -> dict[str, Node]:
    nodes: dict[str, Node] = {}
    current: Node | None = None
    in_verify = False
    for line in text.splitlines():
        match = re.match(r"^- \[([ xX])\] (\S+)(?:\s+(.*))?$", line)
        if match:
            node_id = match.group(2)
            if node_id in nodes:
                raise GraphError(f"duplicate node: {node_id}")
            current = Node(node_id, match.group(3) or node_id, match.group(1).lower() == "x")
            nodes[node_id] = current
            in_verify = False
            continue
        if current is None:
            continue
        field = re.match(r"^\s+\*\*(Agent|Scope|Depends|Reads|Writes|Locks|Verify):\*\*\s*(.*)$", line)
        if field:
            name, value = field.groups()
            in_verify = name == "Verify"
            if name == "Agent": current.agent = value or "implementer"
            elif name == "Scope": current.scope = value
            elif name == "Depends": current.depends = _list(value)
            elif name == "Reads": current.reads = _list(value)
            elif name == "Writes": current.writes = _list(value)
            elif name == "Locks": current.locks = _list(value)
            elif name == "Verify" and value: current.verify.append(value)
            continue
        if in_verify and re.match(r"^\s*- ", line):
            current.verify.append(re.sub(r"^\s*-\s*", "", line))
        elif line.strip():
            in_verify = False
    if not nodes:
        raise GraphError("GRAPH.md contains no nodes")
    _validate_keys(nodes)
    for node in nodes.values():
        missing = [dep for dep in node.depends if dep not in nodes]
        if missing:
            raise GraphError(f"node {node.id} has unknown dependency: {missing[0]}")
        allowed = {key for dep in node.depends for key in nodes[dep].writes}
        invalid = [key for key in node.reads if key not in allowed]
        if invalid:
            raise GraphError(f"node {node.id} reads key not written by a dependency: {invalid[0]}")
    _validate_acyclic(nodes)
    return nodes


def _validate_keys(nodes: dict[str, Node]) -> None:
    pattern = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*$")
    for node in nodes.values():
        for key in node.writes + node.reads:
            if not pattern.match(key):
                raise GraphError(f"node {node.id} has unsafe kb key: {key}")


def _validate_acyclic(nodes: dict[str, Node]) -> None:
    indegree: dict[str, int] = {}
    dependents: dict[str, list[str]] = {node_id: [] for node_id in nodes}
    for node_id, node in nodes.items():
        indegree[node_id] = len(node.depends)
        for dep in node.depends:
            if dep in dependents: dependents[dep].append(node_id)
    queue = [node_id for node_id, degree in indegree.items() if degree == 0]
    cursor = 0
    processed = 0
    while cursor < len(queue):
        node_id = queue[cursor]; cursor += 1
        processed += 1
        for dependent in dependents[node_id]:
            indegree[dependent] -= 1
            if indegree[dependent] == 0: queue.append(dependent)
    if processed != len(nodes):
        start = next(node_id for node_id in nodes if indegree[node_id] > 0)
        path, seen = [], set()
        current = start
        while current not in seen:
            seen.add(current)
            path.append(current)
            current = next(dep for dep in nodes[current].depends if indegree[dep] > 0)
        raise GraphError("dependency cycle: " + " -> ".join(path))


def expand_batches(nodes: dict[str, Node], size: int = 30) -> dict[str, Node]:
    if size < 1: raise GraphError("GRAPH_BATCH_SIZE must be positive")
    result = dict(nodes)
    for node in list(nodes.values()):
        if len(node.depends) <= size: continue
        batches: list[Node] = []
        for offset in range(0, len(node.depends), size):
            number = offset // size + 1
            deps = node.depends[offset:offset + size]
            key = f"{node.id}.batch_{number}.summary"
            reads = [key for dep in deps for key in nodes[dep].writes]
            batch = Node(f"{node.id}__batch_{number}", f"Summarize inputs for {node.id} batch {number}",
                         agent="documenter", scope=f"Collapse batch {number} inputs for {node.id} into a concise summary.",
                         depends=deps, reads=reads, writes=[key], synthetic=True)
            result[batch.id] = batch; batches.append(batch)
        node.depends = [batch.id for batch in batches]
        node.reads = [batch.writes[0] for batch in batches]
    _validate_keys(result)
    _validate_acyclic(result)
    return result


def ready_nodes(nodes: dict[str, Node], statuses: dict[str, str]) -> list[Node]:
    return [n for n in nodes.values() if statuses.get(n.id, "pending") == "pending"
            and all(statuses.get(dep) == "done" for dep in n.depends)]


def filter_lock_conflicts(nodes: Iterable[Node], running_locks: set[str], limit: int | None) -> list[Node]:
    chosen, occupied = [], set(running_locks)
    for node in nodes:
        locks = set(node.locks)
        if not locks.intersection(occupied):
            chosen.append(node); occupied.update(locks)
            if limit and len(chosen) >= limit: break
    return chosen


def utcnow() -> str:
    return dt.datetime.now(dt.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def atomic_json(path: Path, value: object) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, name = tempfile.mkstemp(dir=path.parent, prefix=path.name + ".")
    try:
        with os.fdopen(fd, "w") as stream: json.dump(value, stream, indent=2, sort_keys=True); stream.write("\n")
        os.replace(name, path)
    finally:
        if os.path.exists(name): os.unlink(name)


class RunKB:
    def __init__(self, path: Path, nodes: dict[str, Node], read_only: bool = False):
        self.path = path; self.index_path = path / "index.json"; path.mkdir(parents=True, exist_ok=True)
        self._lock = threading.RLock()
        existing = json.loads(self.index_path.read_text()) if self.index_path.exists() else {"nodes": {}}
        reconciled = {"nodes": dict(existing.get("nodes", {}))}
        for n in nodes.values():
            old = existing["nodes"].get(n.id, {}) if isinstance(existing.get("nodes"), dict) else {}
            artifacts_exist = all((path / f"{key}.json").exists() for key in n.writes)
            requested_done = n.checked or old.get("status") == "done"
            status = "done" if requested_done and (not n.writes or artifacts_exist) else old.get("status", "pending")
            if status == "done" and n.writes and not artifacts_exist: status = "pending"
            if status == "running": status = "pending"
            reconciled["nodes"][n.id] = {"status": status,
                "depends_on": n.depends, "reads": n.reads, "writes": n.writes, "locks": n.locks,
                "synthetic": n.synthetic}
        self.index = reconciled
        if not read_only: self.save()
    def save(self):
        with self._lock: atomic_json(self.index_path, self.index)
    def statuses(self):
        with self._lock: return {key: value["status"] for key, value in self.index["nodes"].items()}
    def read(self, key: str) -> dict:
        path = self.path / f"{key}.json"
        if not path.exists(): raise GraphError(f"missing declared kb key: {key}")
        return json.loads(path.read_text())
    def complete(self, node: Node, summary: str, files: list[str], verify: str):
        payload = {"node_id": node.id, "status": "pass", "completed_at": utcnow(),
                   "output_summary": summary, "files_changed": files, "verify_result": verify}
        with self._lock:
            for key in node.writes: atomic_json(self.path / f"{key}.json", payload)
            self.index["nodes"][node.id]["status"] = "done"; self.save()
    def mark(self, node_id: str, status: str):
        with self._lock: self.index["nodes"][node_id]["status"] = status; self.save()


class KnowledgeGraph:
    def __init__(self, root: Path):
        self.root = root; self.path = root / ".devloop/knowledge"
        self.entities_path = self.path / "entities.jsonl"; self.relations_path = self.path / "relations.jsonl"
        self._lock = threading.RLock()
        self.path.mkdir(parents=True, exist_ok=True); self.entities_path.touch(); self.relations_path.touch()
    @staticmethod
    def _read(path: Path) -> list[dict]:
        values = []
        for number, line in enumerate(path.read_text().splitlines(), 1):
            if line.strip():
                try: values.append(json.loads(line))
                except json.JSONDecodeError as exc: raise GraphError(f"invalid JSONL {path}:{number}: {exc}") from exc
        return values
    @staticmethod
    def _append(path: Path, values: Iterable[dict]):
        with path.open("a") as stream:
            for value in values: stream.write(json.dumps(value, sort_keys=True) + "\n")
    def append_entities(self, values):
        with self._lock: self._append(self.entities_path, values)
    def append_relations(self, values):
        with self._lock: self._append(self.relations_path, values)
    def current_entities(self, provenance: bool = False) -> dict[str, dict]:
        current, fact_times = {}, {}
        for value in self._read(self.entities_path):
            entity_id, at = value["id"], value.get("at", "")
            old = current.get(entity_id)
            if old is None or at >= old.get("at", ""):
                merged_facts = dict(old.get("facts", {})) if old else {}
                current[entity_id] = dict(value); current[entity_id]["facts"] = merged_facts
            for key, fact in value.get("facts", {}).items():
                fact_key = (entity_id, key)
                if at >= fact_times.get(fact_key, ""):
                    current.setdefault(entity_id, dict(value)).setdefault("facts", {})[key] = fact
                    current[entity_id].setdefault("_fact_sha", {})[key] = value.get("file_sha")
                    fact_times[fact_key] = at
        if not provenance:
            for value in current.values(): value.pop("_fact_sha", None)
        return current
    def current_relations(self) -> dict[tuple, dict]:
        current = {}
        for value in self._read(self.relations_path):
            key = (value.get("from"), value.get("predicate"), value.get("to")); old = current.get(key)
            if old is None or value.get("at", "") >= old.get("at", ""): current[key] = value
        return current
    def _fresh(self, entity: dict) -> bool:
        if entity.get("type") != "file" or not entity.get("file_sha"): return True
        path = self.root / entity["id"]
        return path.is_file() and hashlib.sha256(path.read_bytes()).hexdigest() == entity["file_sha"]
    def relevant_entities(self, scope: str) -> list[dict]:
        result = []
        for key, entity in self.current_entities(provenance=True).items():
            if key not in scope: continue
            item = dict(entity); facts = dict(item.get("facts", {})); provenance = item.pop("_fact_sha", {})
            if item.get("type") == "file":
                path = self.root / key
                current_sha = hashlib.sha256(path.read_bytes()).hexdigest() if path.is_file() else None
                facts = {name: fact for name, fact in facts.items() if provenance.get(name) == current_sha}
            if facts: item["facts"] = facts; result.append(item)
        return result
    def compact(self) -> Path:
        entities = []
        for value in self.current_entities().values():
            if value.get("type") == "file" and not (self.root / value["id"]).exists(): continue
            clean = dict(value); clean.pop("_fact_sha", None); entities.append(clean)
        relations = list(self.current_relations().values())
        path = self.path / "compacted" / (dt.datetime.now(dt.timezone.utc).strftime("%Y%m%d-%H%M%S") + ".json")
        atomic_json(path, {"entities": entities, "relations": relations, "compacted_at": utcnow()}); return path


def assemble_prompt(root: Path, node: Node, kb: RunKB, kg: KnowledgeGraph | None, include_knowledge: bool = True) -> str:
    parts = []
    for relative in (f".devloop/agents/{node.agent}.md", f".devloop/dispatch/{node.agent}.md"):
        path = root / relative
        if path.exists(): parts.append(path.read_text())
    parts.append(f"## Graph node\nID: {node.id}\nDescription: {node.description}\nScope: {node.scope}\nVerify:\n" + "\n".join(f"- {v}" for v in node.verify))
    if node.reads:
        context = []
        for key in node.reads:
            value = kb.read(key); context.append(f"### {key}\nSummary: {value.get('output_summary', '')}\nFiles changed: {json.dumps(value.get('files_changed', []))}")
        parts.append("## Declared upstream context\n" + "\n".join(context))
    if kg and include_knowledge:
        relevant = kg.relevant_entities(node.scope + " " + node.description)
        if relevant: parts.append("## Current project knowledge\n" + json.dumps(relevant, indent=2))
    return "\n\n---\n\n".join(parts)


def config_values(root: Path, plan: Path | None = None) -> dict[str, str]:
    values = {"AGENT_CMD": "claude -p --permission-mode acceptEdits", "CHECKER_CMD": "claude -p",
              "GRAPH_BATCH_SIZE": "30", "GRAPH_KB_INCLUDE_KNOWLEDGE": "true", "PER_TASK_MAX_RETRIES": "4",
              "MAX_ITERS": "50", "MAX_MINUTES": "180"}
    paths = [root / ".devloop/config.sh"] + ([plan] if plan else [])
    for path in paths:
        if not path or not path.exists(): continue
        for line in path.read_text().splitlines():
            match = re.match(r"(?:-\s*)?([A-Z_][A-Z0-9_]*)(?:=|:\s*)(.*)$", line.strip())
            if match:
                key, raw = match.groups()
                try: parsed = shlex.split(raw, comments=True)
                except ValueError: continue
                if parsed: values[key] = " ".join(parsed)
    return values


def _atomic_write_text(path: Path, text: str) -> None:
    fd, name = tempfile.mkstemp(dir=path.parent, prefix=path.name + ".")
    try:
        with os.fdopen(fd, "w") as stream: stream.write(text)
        os.replace(name, path)
    finally:
        if os.path.exists(name): os.unlink(name)


def mark_graph_done(plan: Path, node_id: str) -> None:
    text = plan.read_text()
    text, count = re.subn(rf"(?m)^- \[ \] {re.escape(node_id)}(?=\s|$)", f"- [x] {node_id}", text, count=1)
    if count: _atomic_write_text(plan, text)


def mark_graph_pending(plan: Path, node_id: str) -> None:
    text = plan.read_text()
    text, count = re.subn(rf"(?mi)^- \[x\] {re.escape(node_id)}(?=\s|$)", f"- [ ] {node_id}", text, count=1)
    if count: _atomic_write_text(plan, text)


def _run_command(command: str, prompt: str, root: Path, stdin: bool = False, project_root: Path | None = None) -> subprocess.CompletedProcess:
    args = shlex.split(command)
    env = dict(os.environ); env["DEV_LOOP_PROJECT_ROOT"] = str(project_root or root)
    return subprocess.run(args if stdin else args + [prompt], cwd=root, input=prompt if stdin else None,
                          text=True, capture_output=True, env=env)


def _extract_json(text: str) -> dict:
    fenced = re.search(r"```(?:json)?\s*(\{.*\})\s*```", text, re.S)
    candidate = fenced.group(1) if fenced else text.strip()
    try: value = json.loads(candidate)
    except json.JSONDecodeError as exc: raise GraphError(f"extractor returned invalid JSON: {exc}") from exc
    if not isinstance(value, dict) or not isinstance(value.get("entities"), list) or not isinstance(value.get("relations"), list):
        raise GraphError("extractor JSON requires entities and relations arrays")
    if any(not isinstance(x, dict) or "id" not in x or "facts" not in x for x in value["entities"]):
        raise GraphError("invalid extractor entity schema")
    if any(not isinstance(x, dict) or not {"from", "predicate", "to"} <= x.keys() for x in value["relations"]):
        raise GraphError("invalid extractor relation schema")
    return value


def _build_reviewer_prompt(root: Path, node: Node, report: str, diff: str, inline: bool) -> str:
    template_path = root / ".devloop/dispatch/reviewer.md"
    persona_path = root / ".devloop/agents/reviewer.md"
    if template_path.exists():
        verify = "\n".join(f"- {v}" for v in node.verify) or "(none)"
        prompt = template_path.read_text()
        prompt = prompt.replace("[ITEM_ID]", node.id)
        prompt = prompt.replace("[ITEM_DESCRIPTION]", node.description)
        prompt = prompt.replace("[ITEM_SCOPE]", node.scope)
        prompt = prompt.replace("[VERIFICATION_CONDITIONS]", verify)
        prompt = prompt.replace("[FULL SPEC from architect for this item]", f"See scope above. Verify conditions: {verify}")
        prompt = prompt.replace("[LIST of files changed by the agent]", diff)
        prompt = prompt.replace("[AGENT'S REPORT]", report)
        prompt = prompt.replace("[PROJECT_ROOT]", str(root))
        if inline:
            prompt += " On PASS also append KNOWLEDGE: followed by a JSON object with entities and relations arrays."
        if persona_path.exists():
            return persona_path.read_text() + "\n\n---\n\n" + prompt
        return prompt
    fallback = (f"Review graph node {node.id}: {node.description}\nScope: {node.scope}\nVerify: {node.verify}"
                f"\nGate passed.\nReport: {report}\nDiff:\n{diff}\nReply Status: PASS or Status: FAIL.")
    if inline:
        fallback += " On PASS also append KNOWLEDGE: followed by a JSON object with entities and relations arrays."
    return fallback


@dataclasses.dataclass
class NodeResult:
    node: Node
    status: str
    report: str
    commit: str = ""
    files: list[str] = dataclasses.field(default_factory=list)
    extraction: dict = dataclasses.field(default_factory=lambda: {"entities": [], "relations": []})


class GraphRunner:
    def __init__(self, root: Path, plan: Path, continue_mode: bool = False):
        self.root, self.plan, self.continue_mode = root, plan, continue_mode
        self.cfg = config_values(root, plan)
        self.nodes = expand_batches(parse_graph(plan.read_text()), int(self.cfg["GRAPH_BATCH_SIZE"]))
        self.kb = RunKB(root / ".devloop/kb", self.nodes); self.kg = KnowledgeGraph(root)
        for node in self.nodes.values():
            if node.checked and self.kb.statuses()[node.id] != "done" and not node.synthetic: mark_graph_pending(plan, node.id)
            elif not node.checked and self.kb.statuses()[node.id] == "done" and not node.synthetic: mark_graph_done(plan, node.id)
        self.state = root / ".devloop/STATE.md"; self.run_id = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%d-%H%M%S")
        self._state_lock = threading.Lock()
    def log(self, title: str, body: str):
        with self._state_lock:
            with self.state.open("a") as stream: stream.write(f"\n## [{utcnow()}] {title}\n\n{body}\n")
    def _extract(self, work_root: Path, node: Node, summary: str, files: list[str], diff: str, inline_output: str = "") -> dict:
        mode = self.cfg.get("EXTRACTOR_MODE", "separate")
        if mode == "inline":
            if "KNOWLEDGE:" not in inline_output: raise GraphError("inline reviewer omitted KNOWLEDGE JSON")
            data = _extract_json(inline_output.split("KNOWLEDGE:", 1)[1])
        else:
            command = self.cfg.get("AGENT_CMD_EXTRACTOR", self.cfg.get("CHECKER_CMD", ""))
            if not command: raise GraphError("no extractor command configured")
            prompt = f"Extract durable knowledge as one JSON object with entities and relations arrays. Node: {node.id}\nFiles: {files}\nExact diff:\n{diff}\nReport:\n{summary}"
            extracted = _run_command(command, prompt, work_root, stdin=True, project_root=self.root)
            if extracted.returncode: raise GraphError(f"extractor exited {extracted.returncode}")
            data = _extract_json(extracted.stdout)
        now = utcnow()
        entities = data.get("entities", []) if isinstance(data.get("entities", []), list) else []
        relations = data.get("relations", []) if isinstance(data.get("relations", []), list) else []
        for entity in entities:
            entity.update({"source_node": node.id, "run_id": self.run_id, "at": entity.get("at", now)})
        for relation in relations: relation.update({"source_node": node.id, "run_id": self.run_id, "at": relation.get("at", now)})
        return data
    def run_node(self, node: Node) -> NodeResult:
        command = self.cfg.get(f"AGENT_CMD_{node.agent.upper()}", self.cfg["AGENT_CMD"])
        temp = Path(tempfile.mkdtemp(prefix=f"dev-loop-{node.id}-"))
        try:
            subprocess.run(["git", "worktree", "add", "--detach", str(temp), "HEAD"], cwd=self.root, check=True, capture_output=True)
            shutil.copytree(self.root / ".devloop", temp / ".devloop", dirs_exist_ok=True)
            local_kb = RunKB(temp / ".devloop/kb", self.nodes); local_kg = KnowledgeGraph(temp)
            for attempt in range(int(self.cfg["PER_TASK_MAX_RETRIES"])):
                prompt = assemble_prompt(temp, node, local_kb, local_kg,
                                     self.cfg.get("GRAPH_KB_INCLUDE_KNOWLEDGE", "true").lower() == "true")
                agent = _run_command(command, prompt, temp, project_root=self.root)
                report = agent.stdout + agent.stderr; self.log(f"GRAPH AGENT {node.id} attempt {attempt + 1}", report)
                if agent.returncode:
                    self.log(f"GRAPH AGENT {node.id} failed", f"exit {agent.returncode}"); continue
                if report.lstrip().upper().startswith("ESCALATE"): return NodeResult(node, "escalated", report)
                gate = subprocess.run(["bash", ".devloop/gate.sh"], cwd=temp, text=True, capture_output=True)
                self.log(f"GRAPH GATE {node.id} exit {gate.returncode}", gate.stdout + gate.stderr)
                if gate.returncode: continue
                subprocess.run(["git", "add", "-A"], cwd=temp, check=True)
                subprocess.run(["git", "reset", "-q", "--", ".devloop"], cwd=temp, check=True)
                diff = subprocess.run(["git", "diff", "--cached", "--binary"], cwd=temp, text=True, capture_output=True, check=True).stdout
                files = subprocess.run(["git", "diff", "--cached", "--name-only"], cwd=temp, text=True, capture_output=True, check=True).stdout.splitlines()
                if not files:
                    self.log(f"GRAPH REVIEWER {node.id}", "no changes — work already done")
                    return NodeResult(node, "done", report, "", [], {"entities": [], "relations": []})
                inline = self.cfg.get("EXTRACTOR_MODE", "separate") == "inline"
                reviewer = _run_command(self.cfg["CHECKER_CMD"],
                    _build_reviewer_prompt(temp, node, report, diff, inline), temp, stdin=True, project_root=self.root)
                verdict = reviewer.stdout + reviewer.stderr; self.log(f"GRAPH REVIEWER {node.id}", verdict)
                if reviewer.returncode or not re.search(r"(?:Status:\s*PASS|Review.*PASS|VERDICT:\s*APPROVE)", verdict, re.I): continue
                try: extraction = self._extract(temp, node, report.strip(), files, diff, verdict)
                except GraphError as exc:
                    self.log(f"GRAPH EXTRACTOR {node.id} failed (non-fatal)", str(exc))
                    extraction = {"entities": [], "relations": []}
                commit = ""
                if diff:
                    subprocess.run(["git", "commit", "-qm", f"feat: graph node {node.id}"], cwd=temp, check=True)
                    commit = subprocess.run(["git", "rev-parse", "HEAD"], cwd=temp, text=True, capture_output=True, check=True).stdout.strip()
                return NodeResult(node, "done", report, commit, files, extraction)
            return NodeResult(node, "escalated", "retry budget exhausted")
        finally:
            subprocess.run(["git", "worktree", "remove", "--force", str(temp)], cwd=self.root, capture_output=True)
            shutil.rmtree(temp, ignore_errors=True)
    def run(self) -> int:
        if self.continue_mode:
            branch = subprocess.run(["git", "branch", "--show-current"], cwd=self.root, text=True, capture_output=True, check=True).stdout.strip()
            if not branch.startswith("devloop/"): raise GraphError("--continue requires a current devloop/* branch")
        if not self.continue_mode:
            branch = f"devloop/graph-{self.run_id}"
            subprocess.run(["git", "checkout", "-b", branch], cwd=self.root, check=True)
        started, iteration = time.monotonic(), 0
        while True:
            iteration += 1
            if iteration > int(self.cfg["MAX_ITERS"]):
                self.log("GRAPH STOP", f"Hard stop: exceeded MAX_ITERS={self.cfg['MAX_ITERS']}")
                print(f"Stopped: MAX_ITERS={self.cfg['MAX_ITERS']}", file=sys.stderr); return 1
            if (time.monotonic() - started) / 60 >= int(self.cfg["MAX_MINUTES"]):
                self.log("GRAPH STOP", f"Hard stop: exceeded MAX_MINUTES={self.cfg['MAX_MINUTES']}")
                print(f"Stopped: MAX_MINUTES={self.cfg['MAX_MINUTES']}", file=sys.stderr); return 1
            statuses = self.kb.statuses(); pending = [n for n in self.nodes.values() if statuses[n.id] == "pending"]
            if not pending:
                incomplete = [node_id for node_id in self.nodes if statuses.get(node_id) != "done"]
                if incomplete:
                    print("Graph incomplete: " + ", ".join(f"{node_id}={statuses.get(node_id)}" for node_id in incomplete), file=sys.stderr)
                    return 1
                break
            ready = ready_nodes(self.nodes, statuses)
            if not ready:
                for node in pending:
                    bad = [dep for dep in node.depends if statuses.get(dep) in {"failed", "escalated"}]
                    if bad:
                        print(f"WARNING: {node.id} blocked — {bad[0]} did not complete", file=sys.stderr)
                return 1
            limit_text = self.cfg.get("GRAPH_MAX_CONCURRENT", "")
            chosen = filter_lock_conflicts(ready, set(), int(limit_text) if limit_text else None)
            for node in chosen: self.kb.mark(node.id, "running")
            with concurrent.futures.ThreadPoolExecutor(max_workers=len(chosen)) as pool:
                results = list(pool.map(self.run_node, chosen))
            for result in results:
                if result.status == "done":
                    if result.commit:
                        subprocess.run(["git", "cherry-pick", result.commit], cwd=self.root, check=True, capture_output=True)
                    for entity in result.extraction["entities"]:
                        path = self.root / str(entity.get("id", ""))
                        if entity.get("type") == "file" and path.is_file(): entity["file_sha"] = hashlib.sha256(path.read_bytes()).hexdigest()
                    self.kg.append_entities(result.extraction["entities"]); self.kg.append_relations(result.extraction["relations"])
                    self.kb.complete(result.node, result.report.strip(), result.files, "pass")
                    mark_graph_done(self.plan, result.node.id)
                else:
                    self.kb.mark(result.node.id, "escalated")
                    with (self.root / ".devloop/.escalated").open("a") as stream:
                        stream.write(f"{result.node.id}: {result.node.description}\n")
            if any(result.status == "escalated" for result in results):
                for node in pending:
                    bad = [dep for dep in node.depends if self.kb.statuses().get(dep) == "escalated"]
                    if bad: print(f"WARNING: {node.id} blocked — {bad[0]} did not complete", file=sys.stderr)
                return 1
        final_statuses = self.kb.statuses()
        if any(final_statuses.get(node_id) != "done" for node_id in self.nodes): return 1
        print(f"Graph complete: {sum(final_statuses.get(node_id) == 'done' for node_id in self.nodes)}/{len(self.nodes)} nodes done")
        return 0


def status_command(root: Path) -> int:
    nodes = expand_batches(parse_graph((root / ".devloop/GRAPH.md").read_text()),
                           int(config_values(root)["GRAPH_BATCH_SIZE"]))
    statuses = RunKB(root / ".devloop/kb", nodes, read_only=True).statuses()
    ready = len(ready_nodes(nodes, statuses)); done = sum(v == "done" for v in statuses.values()); running = sum(v == "running" for v in statuses.values())
    blocked = len(nodes) - ready - done - running
    print(f"Graph: ready: {ready}, running: {running}, blocked: {blocked}, done: {done}"); return 0


def kg_command(root: Path, args: list[str]) -> int:
    kg = KnowledgeGraph(root); action = args[0] if args else "show"
    if action == "compact": print(kg.compact()); return 0
    if action == "show":
        snapshots = sorted((kg.path / "compacted").glob("*.json")) if (kg.path / "compacted").exists() else []
        value = json.loads(snapshots[-1].read_text()) if snapshots else {"entities": list(kg.current_entities().values()), "relations": list(kg.current_relations().values())}
        print(json.dumps(value, indent=2)); return 0
    if action != "query" or len(args) < 2: raise GraphError("usage: dev-loop kg query <id> [--depth N] [target]")
    target, depth = args[1], 1
    if "--depth" in args: depth = int(args[args.index("--depth") + 1])
    entities, relations = kg.current_entities(), list(kg.current_relations().values()); seen, frontier = {target}, {target}
    selected = []
    for _ in range(depth):
        next_frontier = set()
        for relation in relations:
            if relation.get("from") in frontier or relation.get("to") in frontier:
                if relation not in selected: selected.append(relation)
                next_frontier.update([relation.get("from"), relation.get("to")])
        next_frontier -= seen; seen |= next_frontier; frontier = next_frontier
    print(json.dumps({"entities": [entities[x] for x in seen if x in entities], "relations": selected}, indent=2)); return 0


def graph_plan(root: Path, task: str = "") -> int:
    cfg = config_values(root); command = cfg.get("AGENT_CMD_ARCHITECT", cfg["AGENT_CMD"])
    resources = "\n\n".join(f"## {p.relative_to(root)}\n{p.read_text()}" for p in root.rglob("*.md") if ".git" not in p.parts)
    prompt = "Create .devloop/GRAPH.md using the documented graph format. Make exactly real dependency edges, Reads/Writes, Locks, agents, scope and verification.\nTask description:\n" + (task or "Infer the task from project resources.") + "\nProject resources:\n" + resources
    result = _run_command(command, prompt, root); sys.stdout.write(result.stdout); sys.stderr.write(result.stderr)
    if result.returncode or not (root / ".devloop/GRAPH.md").exists(): return 1
    parse_graph((root / ".devloop/GRAPH.md").read_text()); return 0


def main(argv=None) -> int:
    argv = list(sys.argv[1:] if argv is None else argv)
    try:
        if not argv: raise GraphError("missing command")
        command = argv.pop(0)
        if command == "status": return status_command(Path(argv[0] if argv else ".").resolve())
        if command == "kg":
            root = Path(argv[-1]).resolve() if argv and not argv[-1].startswith("-") and (Path(argv[-1]) / ".devloop").exists() else Path(".").resolve()
            if root != Path(".").resolve(): argv.pop()
            return kg_command(root, argv)
        if command == "plan": return graph_plan(Path(argv[0] if argv else ".").resolve(), " ".join(argv[1:]))
        if command == "run":
            continue_mode = "--continue" in argv
            argv = [x for x in argv if x != "--continue"]
            root = Path(argv.pop(0)).resolve() if argv else Path(".").resolve()
            plan = Path(argv[0]).resolve() if argv else root / ".devloop/GRAPH.md"
            return GraphRunner(root, plan, continue_mode).run()
        raise GraphError(f"unknown graph command: {command}")
    except (GraphError, OSError, subprocess.SubprocessError, ValueError) as exc:
        print(f"dev-loop: {exc}", file=sys.stderr); return 2


if __name__ == "__main__": raise SystemExit(main())
