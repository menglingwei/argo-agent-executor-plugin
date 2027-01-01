#!/usr/bin/env bash
source testdata/kind/common.sh
wf=$(k create --dry-run=client -f examples/demo-limits.yaml -o json |
 jq '.metadata.generateName="truncation-" | .spec.entrypoint="deadline" | .spec.templates |= map(select(.name=="deadline")) | .spec.templates[0].plugin.agent |= (.maxTokens=1 | .stream=false)' |
 argo submit --context "$ctx" -n "$ns" - -p "model=$MODEL" -p task-timeout=2m -o name)
echo "$wf"
argo wait --context "$ctx" -n "$ns" "$wf" || true
k get wf "$wf" -o json|jq -e '.status.nodes[.metadata.name]|.message, (.phase=="Failed" and .message=="task failed: output_limit")'
