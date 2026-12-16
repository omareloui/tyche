#!/usr/bin/env bash
# Creates (or completes) tyche's part of the pantheon host: SSM secrets, ECR
# repository, log group, task definition and service. The host itself
# (instance, data volume, Caddy, snapshots) is in the pantheon repo: run its
# host/up.sh first. Safe to re-run.
#
#   [ADMIN_TENANT_IDS=GL_123] [FROM_REGION=us-east-1] [DESIRED=0] aws/infra/up.sh [image]
#
# With an image the task definition is registered with it and the service runs
# DESIRED tasks (default 1); without one the existing task definition is kept
# (the first run needs an image, CI then pushes the next ones).
set -euo pipefail

cd "$(dirname "$0")"

IMAGE="${1:-}"
REGION="${AWS_REGION:-eu-central-1}"
# Region to copy the /tyche/* SSM params from when missing here (moving region).
FROM_REGION="${FROM_REGION:-}"
DOMAIN="${DOMAIN:-tychefortune.com}"
DESIRED="${DESIRED:-1}"
CLUSTER=pantheon
SERVICE=tyche-service
FAMILY=tyche-task

export AWS_REGION="$REGION" AWS_PAGER=""
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)

log() { printf '\033[1m==> %s\033[0m\n' "$*"; }

aws ecs describe-clusters --clusters "$CLUSTER" --query 'clusters[?status==`ACTIVE`].clusterName' --output text | grep -q . || {
  echo "no ECS cluster $CLUSTER: run host/up.sh of the pantheon repo first" >&2
  exit 1
}

# --- Secrets (copied once from FROM_REGION when moving region) -----------
for name in JWT_SECRET GOOGLE_CLIENT_ID GOOGLE_CLIENT_SECRET ADMIN_TENANT_IDS GEMINI_API_KEY; do
  aws ssm get-parameter --name "/tyche/$name" >/dev/null 2>&1 && continue
  type=SecureString
  [ "$name" = ADMIN_TENANT_IDS ] && type=String
  if [ -n "$FROM_REGION" ]; then
    log "Copying $name from $FROM_REGION"
    value=$(aws ssm get-parameter --region "$FROM_REGION" --name "/tyche/$name" --with-decryption \
      --query Parameter.Value --output text)
  elif [ "$name" = ADMIN_TENANT_IDS ] && [ -n "${ADMIN_TENANT_IDS:-}" ]; then
    value="$ADMIN_TENANT_IDS"
  elif [ "$name" = GEMINI_API_KEY ] && [ -n "${GEMINI_API_KEY:-}" ]; then
    value="$GEMINI_API_KEY"
  else
    echo "no /tyche/$name, put it with: aws ssm put-parameter --type $type --name /tyche/$name --value ..." >&2
    echo "(or set FROM_REGION to copy it, ADMIN_TENANT_IDS for the admins, GEMINI_API_KEY for reading receipts)" >&2
    exit 1
  fi
  aws ssm put-parameter --name "/tyche/$name" --type "$type" --value "$value" >/dev/null
  unset value
done

# --- Web Push keys (the app badge), generated once -----------------------
if ! aws ssm get-parameter --name /tyche/VAPID_PRIVATE_KEY >/dev/null 2>&1; then
  if [ -n "$FROM_REGION" ]; then
    log "Copying the VAPID keys from $FROM_REGION"
    VAPID_PUBLIC_KEY=$(aws ssm get-parameter --region "$FROM_REGION" --name /tyche/VAPID_PUBLIC_KEY \
      --query Parameter.Value --output text)
    VAPID_PRIVATE_KEY=$(aws ssm get-parameter --region "$FROM_REGION" --name /tyche/VAPID_PRIVATE_KEY --with-decryption \
      --query Parameter.Value --output text)
  else
    log "Generating the VAPID keys"
    eval "$(cd ../.. && go run ./cmd/vapid)"
  fi
  aws ssm put-parameter --name /tyche/VAPID_PUBLIC_KEY --type String --value "$VAPID_PUBLIC_KEY" --overwrite >/dev/null
  aws ssm put-parameter --name /tyche/VAPID_PRIVATE_KEY --type SecureString --value "$VAPID_PRIVATE_KEY" --overwrite >/dev/null
  unset VAPID_PUBLIC_KEY VAPID_PRIVATE_KEY
fi

# --- IAM -------------------------------------------------------------------
aws iam put-role-policy --role-name ecsTaskExecutionRole --policy-name tyche-ssm-secrets \
  --policy-document "{
    \"Version\": \"2012-10-17\",
    \"Statement\": [{
      \"Effect\": \"Allow\",
      \"Action\": \"ssm:GetParameters\",
      \"Resource\": \"arn:aws:ssm:$REGION:$ACCOUNT:parameter/tyche/*\"
    }]
  }"

# --- ECR, logs -------------------------------------------------------------
if ! aws ecr describe-repositories --repository-names tyche >/dev/null 2>&1; then
  log "Creating the ECR repository"
  aws ecr create-repository --repository-name tyche --image-scanning-configuration scanOnPush=true >/dev/null
fi
aws ecr put-lifecycle-policy --repository-name tyche --lifecycle-policy-text file://ecr-lifecycle.json >/dev/null
aws logs create-log-group --log-group-name /ecs/tyche 2>/dev/null || true
aws logs put-retention-policy --log-group-name /ecs/tyche --retention-in-days 14

# --- ECS -------------------------------------------------------------------
if [ -z "$IMAGE" ] && ! aws ecs describe-task-definition --task-definition "$FAMILY" >/dev/null 2>&1; then
  echo "no $FAMILY yet, pass an image: aws/infra/up.sh $ACCOUNT.dkr.ecr.$REGION.amazonaws.com/tyche:<tag>" >&2
  exit 1
fi
if [ -n "$IMAGE" ]; then
  log "Registering $FAMILY with $IMAGE"
  TASK_DEF_FILE=$(mktemp)
  sed -e "s|__IMAGE__|$IMAGE|" -e "s|__ACCOUNT__|$ACCOUNT|g" -e "s|__REGION__|$REGION|g" \
    -e "s|__DOMAIN__|$DOMAIN|g" \
    task-definition.json >"$TASK_DEF_FILE"
  aws ecs register-task-definition --cli-input-json "file://$TASK_DEF_FILE" >/dev/null
  rm -f "$TASK_DEF_FILE"
fi
TASK_DEF=$(aws ecs describe-task-definition --task-definition "$FAMILY" --query taskDefinition.taskDefinitionArn --output text)

SERVICE_STATUS=$(aws ecs describe-services --cluster "$CLUSTER" --services "$SERVICE" --query 'services[0].status' --output text 2>/dev/null || true)
if [ "$SERVICE_STATUS" != "ACTIVE" ]; then
  log "Creating $SERVICE (desired $DESIRED)"
  aws ecs create-service --cluster "$CLUSTER" --service-name "$SERVICE" --task-definition "$TASK_DEF" \
    --desired-count "$DESIRED" --launch-type EC2 \
    --deployment-configuration 'minimumHealthyPercent=0,maximumPercent=100,deploymentCircuitBreaker={enable=true,rollback=true}' \
    >/dev/null
elif [ -n "$IMAGE" ]; then
  aws ecs update-service --cluster "$CLUSTER" --service "$SERVICE" --task-definition "$TASK_DEF" --desired-count "$DESIRED" >/dev/null
fi

log "Done"
echo "service: $SERVICE on $CLUSTER, https://$DOMAIN"
