#!/bin/sh
# Run `just ci` on what is being pushed. The checks read the working tree, so
# the push is refused unless that commit is checked out with nothing uncommitted
# or untracked.
set -eu
cd "$(git rev-parse --show-toplevel)"

head=$(git rev-parse HEAD)
pushing=no
while read -r local_ref local_id _remote_ref _remote_id; do
	case $local_id in
	*[!0]*) ;;
	*) continue ;; # all zeros: this ref is being deleted, so nothing is published
	esac
	pushing=yes
	if [ "$(git rev-parse "$local_id^{commit}")" != "$head" ]; then
		echo "prove-commit: $local_ref is not the commit checked out here, so its checks cannot run; check it out and push again" >&2
		exit 1
	fi
done
[ "$pushing" = yes ] || exit 0

if [ -n "$(git status --porcelain --untracked-files=normal)" ]; then
	echo "prove-commit: the working tree differs from the commit being pushed, so the checks would test something else; commit, remove or ignore these, then push again:" >&2
	git status --short --untracked-files=normal >&2
	exit 1
fi

# git gives a hook variables naming this repository, and any git command a check
# runs elsewhere would follow them back here.
# shellcheck disable=SC2046 # one variable name per word is what unset takes
unset $(git rev-parse --local-env-vars)

just ci

# A warning only; the justfile says why.
just vuln || echo "prove-commit: WARNING: the vulnerability scan failed or found something; the push continues" >&2
