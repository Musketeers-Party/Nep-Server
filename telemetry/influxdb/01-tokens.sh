#!/bin/bash
set -euo pipefail

# Each consumer mounts only its own credential volume, read-only.
umask 077
for access in write read; do
    path="/run/influx-$access/token"
    influx auth create --org-id "$DOCKER_INFLUXDB_INIT_ORG_ID" \
        "--$access-bucket" "$DOCKER_INFLUXDB_INIT_BUCKET_ID" \
        --description "nep-$access" --hide-headers | cut -f3 > "$path"
    test -s "$path"
    chmod 0444 "$path"
done
