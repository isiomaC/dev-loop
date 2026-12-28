#!/usr/bin/env bash
# CHECKER_CMD for the arms that have no reviewer: always approves.
cat >/dev/null
echo "VERDICT: APPROVE"
echo "approve-all (benchmark arm without a reviewer)"
