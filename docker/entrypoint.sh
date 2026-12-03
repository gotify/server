#!/bin/sh
set -e

if [ -n "${GOTIFY_USER:-}" ] && [ "$(id -u)" = "0" ]; then
    mkdir -p data
    chown -R "$GOTIFY_USER:${GOTIFY_GROUP:-$GOTIFY_USER}" data
    exec gosu "$GOTIFY_USER:${GOTIFY_GROUP:-$GOTIFY_USER}" ./gotify-app "$@"
fi

exec ./gotify-app "$@"
