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
	# The sweep reads the message of the tag being pushed, but not of a tag
	# inside it, which the push would publish too.
	if git cat-file -p "$local_id" | sed '/^$/q' | grep -q '^type tag$'; then
		echo "prove-commit: $local_ref is a tag of another tag, whose message the disclosure sweep does not read; tag the commit itself and push again" >&2
		exit 1
	fi
	if [ "$(git rev-parse "$local_id^{commit}")" != "$head" ]; then
		echo "prove-commit: $local_ref is not the commit checked out here, so its checks cannot run; check it out and push again" >&2
		exit 1
	fi
done
[ "$pushing" = yes ] || exit 0

# Assigned on its own line so that a failing git status stops the script. Inside
# the test below, its empty output would pass for a clean tree.
changes=$(git status --short --untracked-files=normal)
if [ -n "$changes" ]; then
	echo "prove-commit: the working tree differs from the commit being pushed, so the checks would test something else; commit, remove or ignore these, then push again:" >&2
	printf '%s\n' "$changes" >&2
	exit 1
fi

# git gives a hook variables naming this repository, and any git command a check
# runs elsewhere would follow them back here.
# shellcheck disable=SC2046 # one variable name per word is what unset takes
unset $(git rev-parse --local-env-vars)

just ci

# A warning only; the justfile says why.
just vuln || echo "prove-commit: WARNING: the vulnerability scan failed or found something; the push continues" >&2
