#!/usr/bin/env bash
source testdata/kind/common.sh

# Rebuild in a temporary directory so linting cannot modify tracked files.
tmp=$(mktemp -d)
template=""
cleanup() {
    rm -rf "$tmp"
    if [[ -n "$template" ]]; then k delete workflowtemplate "$template" --ignore-not-found; fi
}
trap cleanup EXIT
cp examples/plugin.yaml "$tmp/"
(cd "$tmp" && argo executor-plugin build .)
manifest=examples/agent-executor-plugin-configmap.yaml
cmp "$tmp/agent-executor-plugin-configmap.yaml" "$manifest"
k create -f "$manifest" --dry-run=client -o json | jq -S .data >"$tmp/expected"
k get cm agent-executor-plugin -o json | jq -S .data >"$tmp/installed"
cmp "$tmp/expected" "$tmp/installed" || { echo "Install the example plugin first" >&2; exit 1; }
argo lint --offline examples/demo*.yaml examples/eino-review.yaml examples/workflow-template*.yaml
[[ -z $(k get cm agent-input --ignore-not-found -o name) ]] || { echo "Existing agent-input, refusing to overwrite" >&2; exit 1; }

pipeline() {
    local file=$1 pauses=$2 wf
    shift 2
    wf=$(argo submit --context "$ctx" -n "$ns" "examples/$file.yaml" \
        -p "review-model=$MODEL" -p "fix-model=$MODEL" \
        -p "test-model=$MODEL" -p "summary-model=$MODEL" "$@" -o name)
    echo "Checking $file in $ns/$wf"
    argo wait --context "$ctx" -n "$ns" "$wf"
    k get wf "$wf" -o json | jq -e --argjson pauses "$pauses" '
      def result($name):
        .status.nodes[] | select(.displayName|test($name)) |
        .outputs.parameters[] | select(.name=="result") | .value | fromjson;
      .status.phase=="Succeeded" and
      ([.status.nodes[] | select(.type=="Suspend" and .phase=="Succeeded")] | length)==$pauses and
      ([.status.nodes[] | select(.type=="Plugin" and .phase=="Succeeded")] | length)==4 and
      (result("^code-review$").issues | type=="array" and length>0) and
      (result("^(fix-code|generate-fix)$").code | contains("func GetUser(") and contains("func CreateUser(")) and
      (result("^(gen-tests|generate-tests)$").tests | contains("func TestGetUser") and contains("func TestCreateUser")) and
      (result("^summary$") | (.title|length)>0 and (.summary|length)>0)'
}

# Never replace a user-installed template.
template=$(k create -f examples/workflow-template-agent-executor.yaml --dry-run=client -o json |
    jq 'del(.metadata.name) | .metadata.generateName="agent-executor-check-"' |
    k create -f - -o jsonpath='{.metadata.name}')
template_check() {
    local wf
    wf=$(argo submit --context "$ctx" -n "$ns" --from "workflowtemplate/$template" \
        --serviceaccount argo-workflow -p "model=$MODEL" -p 'task=Return exactly this JSON object {"answer":42}' -o name)
    echo "Checking WorkflowTemplate in $ns/$wf"
    argo wait --context "$ctx" -n "$ns" "$wf"
    k get wf "$wf" -o json | jq -e '
      .status.phase=="Succeeded" and
      any(.status.nodes[].outputs.parameters[]?; .name=="result" and (.value|fromjson|.answer)==42)'
}

# Keep the positive and negative results separate, and collect all failures.
pipeline demo-agent-pipeline 2 -p pause-duration=5s & gated=$!
pipeline demo-long-task 0 & long=$!
template_check & reusable=$!
bash testdata/kind/limits.sh & limits=$!
# Both checks create their own agent-input ConfigMap, so run them in order.
(bash testdata/kind/test.sh && bash testdata/kind/eino.sh) & positive=$!
status=0
for pid in "$gated" "$long" "$reusable" "$limits" "$positive"; do
    wait "$pid" || status=1
done
exit "$status"
