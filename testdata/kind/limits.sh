#!/usr/bin/env bash
source testdata/kind/common.sh
file=examples/demo-limits.yaml
argo lint --offline "$file"
wf=$(argo submit --context "$ctx" -n "$ns" "$file" -p "model=$MODEL" -o name)
echo "Checking expected failures in $ns/$wf"
# Collect logs while the Agent Pod exists. A failed Workflow alone proves nothing.
logs=$(mktemp)
trap 'rm -f "$logs"' EXIT
for ((i=0; i<90; i++)); do
    if k logs -l "workflows.argoproj.io/workflow=$wf" -c agent-executor --tail=-1 >"$logs" 2>/dev/null &&
        grep -q 'template=deadline .*reason=deadline_exceeded' "$logs" &&
        grep -q 'template=turns .*reason=max_turns' "$logs"; then
        break
    fi
    if [[ $(k get wf "$wf" -o jsonpath='{.status.phase}') != Running && -s "$logs" ]]; then break; fi
    sleep 1
done
argo wait --context "$ctx" -n "$ns" "$wf" || true
k get wf "$wf" -o json | jq -e '
  .status.phase=="Failed" and
  any(.status.nodes[]; .displayName=="deadline" and .phase=="Failed" and (.message|contains("timed out after 1s"))) and
  any(.status.nodes[]; .displayName=="turns" and .phase=="Failed" and
      .message=="Agent reached maxTurns (1) before completing the task")'
[[ $(grep -c 'template=deadline .*reason=deadline_exceeded' "$logs") == 1 ]]
[[ $(grep -c 'template=turns .*reason=max_turns' "$logs") == 1 ]]
echo "Live deadline, turn budget and error log checks passed"
