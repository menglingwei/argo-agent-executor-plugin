#!/usr/bin/env bash
# Use a dedicated Kind namespace. New executor Pods inherit the temporary policy.
source testdata/kind/common.sh
[[ -z $(k get cm agent-input agent-policy --ignore-not-found -o name) ]] ||
    { echo "Existing input or policy, refusing to replace it" >&2; exit 1; }
id=$(openssl rand -hex 8)
k create cm agent-policy --from-literal=AI_TASK_TIMEOUT=2m --from-literal=AI_MAX_TASK_TIMEOUT=10m \
    --from-literal=AGENT_DEFAULT_MAX_TURNS=4 --from-literal=AGENT_MAX_TURNS=6 --dry-run=client -o json |
    jq --arg id "$id" '.metadata.labels["policy-check"]=$id' | k create -f -
trap 'k delete cm -l "policy-check=$id" --ignore-not-found' EXIT

# The live handoff inherits the policy. The Eino pipeline requests both exact ceilings.
EXPECT_POLICY=1 bash testdata/kind/test.sh & positive=$!
check_rejected() {
    local entry=$1 param=$2 message=$3 wf
    wf=$(argo submit --context "$ctx" -n "$ns" examples/demo-limits.yaml --entrypoint "$entry" \
        -p "model=$MODEL" -p "$param" -o name)
    echo "Checking $param in $ns/$wf"
    argo wait --context "$ctx" -n "$ns" "$wf" || true
    k get wf "$wf" -o json | jq -e --arg message "$message" '
      .status.phase=="Error" and .status.nodes[.metadata.name].message==$message'
}
check_rejected deadline task-timeout=601s 'plugin.agent.timeout exceeds AI_MAX_TASK_TIMEOUT (10m0s)' & duration=$!
check_rejected turns max-turns=7 'plugin.agent.maxTurns exceeds AGENT_MAX_TURNS (6)' & turns=$!
check_rejected turns max-turns=0 'parse plugin spec: maxTurns must be a positive integer' & zero=$!
status=0
for pid in "$duration" "$turns" "$zero" "$positive"; do
    wait "$pid" || status=1
done
[[ $status == 0 ]] || exit 1
bash testdata/kind/eino.sh
