#!/bin/sh
# Use only a newly created container. Never run a global prune against a host.
set -eu
bin=${1:?usage: tests/docker_test.sh /path/to/devsentry}
name="devsentry-test-$$-$(date +%s)"
id=$(docker create --network none --name "$name" --label "devsentry.test=$name" \
    alpine:3.22 sh -c 'echo devsentry-ready; trap "exit 0" TERM; while :; do sleep 1; done')
trap 'docker rm -f "$id" >/dev/null' EXIT
"$bin" docker start "$id" >/dev/null
"$bin" docker --list --name "$name" --json | grep -F "\"name\": \"$name\"" >/dev/null
"$bin" docker logs "$id" | grep -F devsentry-ready >/dev/null
"$bin" docker restart "$id" >/dev/null
"$bin" docker stop "$id" >/dev/null
"$bin" docker --list --status exited --name "$name" --json | grep -F "\"name\": \"$name\"" >/dev/null
"$bin" clean --containers --json | grep -F "\"name\": \"$name\"" >/dev/null
for filter in "--older-than=168h" "--exclude-label=devsentry.test=$name"; do
    output=$("$bin" clean --containers "$filter" --json)
    if printf '%s\n' "$output" | grep -F "\"name\": \"$name\"" >/dev/null; then
        echo "Unexpected candidate for $filter" >&2
        exit 1
    fi
done
docker inspect "$id" >/dev/null
printf 'Docker integration tests passed\n'
