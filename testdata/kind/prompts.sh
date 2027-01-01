#!/usr/bin/env bash
source testdata/kind/common.sh
file=examples/workflow-template-agent-executor.yaml
argo lint --offline "$file"
template=$(k create -f "$file" --dry-run=client -o json |
    jq 'del(.metadata.name) | .metadata.generateName="prompt-check-"' |
    k create -f - -o jsonpath='{.metadata.name}')
trap 'k delete workflowtemplate "$template" --ignore-not-found' EXIT
submit() {
    argo submit --context "$ctx" -n "$ns" --from "workflowtemplate/$template" \
        --serviceaccount argo-workflow -p "model=$MODEL" -p task-timeout=2m -o name "$@"
}
# Different unpredictable values can only reach the model in their respective messages.
tag=$(openssl rand -hex 6)
value=$(openssl rand -hex 6)
prompt="你是验收助手。只返回一个 JSON 对象，不要使用 Markdown。
字段 tag 必须为字符串 ${tag}，字段 value 必须逐字复制用户提供的编号。"
llm=$(submit -p "systemPrompt=$prompt" -p "task=编号为 $value")
agent=$(submit --entrypoint eino-exec -p taskId=check -p max-turns=4 \
    -p "systemPrompt=$prompt" -p "task=先调用 list_files 列出根目录 .，再按约定作答。编号为 $value")
invalid=$(submit -p "systemPrompt=$prompt" -p 'task= ')
echo "LLM=$llm Eino=$agent empty-task=$invalid"
argo wait --context "$ctx" -n "$ns" "$llm" "$agent"
for wf in "$llm" "$agent"; do
    k get wf "$wf" -o json | jq -e --arg tag "$tag" --arg value "$value" '
        .status.phase=="Succeeded" and
        any(.status.nodes[].outputs.parameters[]?; .name=="result" and
          (.value|fromjson|.tag==$tag and .value==$value))'
done
k get wf "$agent" -o json | jq -e '.status.nodes[.metadata.name].message|test("turns=[2-4] ")'
argo wait --context "$ctx" -n "$ns" "$invalid" || true
k get wf "$invalid" -o json | jq -e '
  .status.phase=="Error" and .status.nodes[.metadata.name].message=="parse plugin spec: task is required"'
