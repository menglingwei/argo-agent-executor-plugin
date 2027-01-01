#!/usr/bin/env bash
source testdata/kind/common.sh
file=examples/demo-result-handoff.yaml
argo lint --offline "$file"
# Create only a disposable input. Refuse to read or overwrite existing user data.
nonce=$(openssl rand -hex 8)
k create configmap agent-input --from-literal=note="$nonce" --dry-run=client -o json |
    jq --arg id "$nonce" '.metadata.labels["live-check"]=$id' | k create -f -
trap 'k delete configmap -l "live-check=$nonce" --ignore-not-found' EXIT
wf=$(argo submit --context "$ctx" -n "$ns" "$file" -p "model=$MODEL" -o name)
echo "Live Workflow $ns/$wf model=$MODEL"
argo wait --context "$ctx" -n "$ns" "$wf"
k get wf "$wf" -o json | jq -e --arg nonce "$nonce" '
  def node($name): .status.nodes[] | select(.displayName==$name);
  def output($name): node($name).outputs.parameters[] | select(.name=="result") | .value | gsub("^\\s+|\\s+$";"");
  .status.phase=="Succeeded" and
  output("generate")=="NOTE" and output("stream")=="note" and
  output("read")==$nonce and (node("read").message | test("turns=[23] "))' ||
  { echo "Live Workflow failed or returned unexpected results" >&2; exit 1; }
echo "Live LLM, streaming, handoff and Eino tool checks passed"
if [[ ${EXPECT_POLICY:-} == 1 ]]; then
    k get wf "$wf" -o json | jq -e '
      [.status.nodes[] | select(.type=="Plugin")] |
      length==3 and all(.[]; .message|contains("timeout=2m0s")) and
      any(.[]; .displayName=="read" and (.message|contains("maxTurns=4")))'
fi
