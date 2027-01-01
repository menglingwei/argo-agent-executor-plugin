#!/usr/bin/env bash
set -euo pipefail
ctx="kind-${KIND_CLUSTER:-argo-plugin-test}"
ns=${NAMESPACE:-argo}
: "${MODEL:?Set MODEL to a live DashScope model supporting streaming and tools}"
[[ $(kubectl config current-context) == "$ctx" ]] || { echo "Select $ctx first" >&2; exit 1; }
k() { kubectl --context "$ctx" -n "$ns" "$@"; }
# Only the endpoint host is checked. Never copy credentials into a Workflow.
k get secret ai-dashscope-creds -o json | jq -e '
  (.data["api-key"] | length > 0) and
  (.data["base-url"] | @base64d | test("^https://(dashscope(-[a-z0-9-]+)?[.]aliyuncs[.]com|token-plan[.][a-z0-9-]+[.]maas[.]aliyuncs[.]com)/"))' >/dev/null ||
  { echo "Expected live DashScope credentials" >&2; exit 1; }
k get cm agent-executor-plugin -o json | jq -e '
  .data["sidecar.container"] | contains("name: AI_DASHSCOPE_BASE_URL") and contains("name: ai-dashscope-creds")' >/dev/null ||
  { echo "Install the DashScope executor in $ns first" >&2; exit 1; }
