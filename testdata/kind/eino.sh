#!/usr/bin/env bash
source testdata/kind/common.sh
file=examples/eino-review.yaml
argo lint --offline "$file"
nonce=$(openssl rand -hex 8)
# Reuse the LLM demo input without writing a local file or reading private inputs.
k create --dry-run=client -f examples/demo-agent-pipeline.yaml -o json |
    jq -e --arg id "$nonce" '
      .spec.arguments.parameters[] | select(.name=="source") |
      .value | select(type=="string" and length>0) |
      {apiVersion:"v1", kind:"ConfigMap",
       metadata:{name:"agent-input", labels:{"live-check":$id}},
       data:{"users.go":., note:$id}}' | k create -f -
trap 'k delete configmap -l "live-check=$nonce" --ignore-not-found' EXIT
wf=$(argo submit --context "$ctx" -n "$ns" "$file" -p "model=$MODEL" -p pause-duration=5s -p task-timeout=10m -p max-turns=6 -o name)
echo "Checking Eino pipeline in $ns/$wf"
argo wait --context "$ctx" -n "$ns" "$wf"
k get wf "$wf" -o json | jq -e --arg nonce "$nonce" '
  def node($name): .status.nodes[] | select(.displayName==$name);
  def result($name): node($name).outputs.parameters[] | select(.name=="result") | .value | fromjson;
  .status.phase=="Succeeded" and
  ([.status.nodes[] | select(.type=="Suspend" and .phase=="Succeeded")] | length)==2 and
  ([.status.nodes[] | select(.type=="Plugin" and .phase=="Succeeded" and
    (.message | test("turns=[2-6] .*timeout=10m0s maxTurns=6$")))] | length)==4 and
  (node("code-review").message | test("turns=[3-6] ")) and
  (result("code-review").issues | type=="array" and length>0) and
  (result("fix-code").code | contains("func GetUser(") and contains("func CreateUser(")) and
  (result("gen-tests").tests | contains("func TestGetUser") and contains("func TestCreateUser")) and
  (result("summary") | .releaseId==$nonce and (.title|length)>0 and (.summary|length)>0)'
echo "Eino pipeline checks passed"
