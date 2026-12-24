#!/bin/sh
# Refuse a push that would publish a term from the maintainer's private
# denylist. git passes the destination's name and URL as arguments, and the refs
# being pushed on stdin (githooks(5), pre-push).
set -eu
cd "$(git rev-parse --show-toplevel)"
exec go tool sweep --pre-push "$1" --url "${2:-}"
