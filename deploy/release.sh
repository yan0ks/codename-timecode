#!/usr/bin/env bash
set -euo pipefail
umask 077

app_dir=/opt/timecode-demo
lock_file=/run/lock/timecode-demo-deploy.lock
app=timecode-demo-app
candidate=timecode-demo-candidate
previous=timecode-demo-previous
database=timecode-demo-db

IFS= read -r version
IFS= read -r schema
if [[ ! $version =~ ^[0-9a-f]{40}$ || ! $schema =~ ^[0-9a-f]{64}$ ]]; then
    echo "Invalid release metadata" >&2
    exit 1
fi

exec 9>"$lock_file"
flock -x 9

stage=$(mktemp -d)
candidate_started=false
cleanup() {
    if "$candidate_started"; then
        docker rm --force "$candidate" >/dev/null || true
    fi
    rm -rf -- "$stage"
}
trap cleanup EXIT

cat > "$stage/timecode"
test -s "$stage/timecode"
chmod 555 "$stage/timecode"
docker network inspect timecode-demo >/dev/null
docker exec "$database" pg_isready -q -U timecode -d timecode
test -r "$app_dir/app.env"
test -r "$app_dir/atlanty.mp4"
install -d -m 0750 -o 10001 -g 10001 "$app_dir/videos"

image="timecode-demo:$version"
install -m 0644 "$app_dir/Dockerfile" "$stage/Dockerfile"
docker build --tag "$image" "$stage"

ready() {
    local address=$1
    for ((attempt=0; attempt<20; attempt++)); do
        if curl --fail --silent --max-time 2 "http://$address/health" >/dev/null &&
            curl --fail --silent --max-time 2 "http://$address/videos" >/dev/null; then
            return 0
        fi
        sleep 1
    done
    return 1
}

run_app() {
    local name=$1 binding=$2
    shift 2
    docker run --detach --name "$name" --network timecode-demo --publish "$binding" \
        --env-file "$app_dir/app.env" --env TIMECODE_ADDR=0.0.0.0:8080 --env TIMECODE_VIDEO_DIR=/media/videos \
        --label "timecode.schema=$schema" --read-only --security-opt no-new-privileges --cap-drop ALL \
        --mount "type=bind,source=$app_dir/atlanty.mp4,target=/media/atlanty.mp4,readonly" \
        --mount "type=bind,source=$app_dir/videos,target=/media/videos" \
        "$@" "$image"
}

old=
if docker container inspect "$app" >/dev/null 2>&1; then
    old=$app
elif docker container inspect "$previous" >/dev/null 2>&1; then
    old=$previous
fi
old_schema=
if [[ -n $old ]]; then
    old_schema=$(docker container inspect --format '{{ index .Config.Labels "timecode.schema" }}' "$old")
fi
if [[ $old_schema != "$schema" ]]; then
    install -d -m 0700 "$app_dir/backups"
    backup=$(mktemp "$app_dir/backups/$version.XXXXXX.dump")
    if ! docker exec "$database" sh -ec 'pg_dump -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"' > "$backup"; then
        rm -f -- "$backup"
        echo "PostgreSQL backup failed" >&2
        exit 1
    fi
fi

run_app "$candidate" 127.0.0.1::8080 >/dev/null
candidate_started=true
candidate_address=$(docker port "$candidate" 8080/tcp)
if ! ready "$candidate_address"; then
    echo "Candidate failed its health checks" >&2
    exit 1
fi
docker rm --force "$candidate" >/dev/null
candidate_started=false

if [[ $old == "$app" ]]; then
    if docker container inspect "$previous" >/dev/null 2>&1; then
        docker rm "$previous" >/dev/null
    fi
    docker rename "$app" "$previous"
    if ! docker stop "$previous" >/dev/null; then
        docker rename "$previous" "$app"
        exit 1
    fi
fi

if run_app "$app" 127.0.0.1:18080:8080 --network-alias app --restart unless-stopped >/dev/null &&
    ready 127.0.0.1:18080; then
    if [[ -n $old ]]; then
        docker rm "$previous" >/dev/null
    fi
    echo "Timecode is running at $version"
    exit 0
fi

if [[ $(docker container inspect --format '{{.Config.Image}}' "$app" 2>/dev/null || true) == "$image" ]]; then
    docker rm --force "$app" >/dev/null
fi
if [[ -n $old && $old_schema == "$schema" ]]; then
    docker rename "$previous" "$app"
    docker start "$app" >/dev/null
    if curl --fail --silent --retry 4 --retry-all-errors --max-time 2 http://127.0.0.1:18080/health >/dev/null; then
        echo "Deployment failed. Restored the previous revision." >&2
    else
        echo "Deployment failed. The previous revision also failed its health check." >&2
    fi
else
    echo "Deployment failed. Check the server and PostgreSQL backup before restoring a revision." >&2
fi
exit 1
