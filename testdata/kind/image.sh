#!/usr/bin/env bash
source testdata/kind/common.sh
file=examples/workflow-template-agent-executor.yaml
argo lint --offline "$file"
image=$(go run testdata/kind/image.go)
template=$(k create -f "$file" --dry-run=client -o json |
    jq 'del(.metadata.name) | .metadata.generateName="image-check-"' |
    k create -f - -o jsonpath='{.metadata.name}')
trap 'k delete workflowtemplate "$template" --ignore-not-found' EXIT
submit() {
    argo submit --context "$ctx" -n "$ns" --from "workflowtemplate/$template" \
        --serviceaccount argo-workflow -p "model=$MODEL" -p task-timeout=2m -o name "$@"
}
visual=$(submit -p "image=$image" -p 'systemPrompt=Return JSON with key colors and an array of lowercase English color names. If no image is available, return an empty array.' \
    -p 'task=Identify the three vertical stripes from left to right.')
echo "Image Workflow $ns/$visual"
plain=$(submit -p 'task=Return exactly this JSON object {"answer":42}')
echo "Text Workflow $ns/$plain"
argo wait --context "$ctx" -n "$ns" "$visual" "$plain"
k get wf "$visual" -o json | jq -e '
  .status.phase=="Succeeded" and any(.status.nodes[].outputs.parameters[]?;
    .name=="result" and (.value|fromjson|.colors)==["blue","yellow","red"])'
k get wf "$plain" -o json | jq -e '
  .status.phase=="Succeeded" and any(.status.nodes[].outputs.parameters[]?;
    .name=="result" and (.value|fromjson|.answer)==42)'
