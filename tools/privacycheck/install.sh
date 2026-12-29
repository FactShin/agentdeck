#!/bin/sh
# Turns on the privacy check for this clone. Run it again after changing the
# check:
#
#	sh tools/privacycheck/install.sh
#
# The hooks and the program are copied into .git, which no branch can change. Run
# this only on a branch you trust, because it builds the check of that branch.
# Never point core.hooksPath at a folder in the repo: checking out somebody
# else's branch would then run their hooks.
set -eu
PATH="$PATH:/c/Program Files/Go/bin:/usr/local/go/bin"
cd "$(dirname "$0")/../.."

if [ -n "$(git config core.hooksPath || true)" ]; then
	echo "core.hooksPath is set, so Git would not use these hooks. Unset it first." >&2
	exit 1
fi
hooks="$(git rev-parse --git-common-dir)/hooks"
for name in pre-commit pre-merge-commit commit-msg; do
	if [ -e "$hooks/$name" ] && ! grep -q privacycheck "$hooks/$name"; then
		echo "There already is another $name hook in $hooks. Nothing was changed." >&2
		exit 1
	fi
done

mkdir -p "$hooks"
go build -trimpath -o "$hooks/privacycheck$(go env GOEXE)" ./tools/privacycheck
cp tools/privacycheck/hooks/pre-commit "$hooks/pre-commit"
cp tools/privacycheck/hooks/pre-commit "$hooks/pre-merge-commit"
cp tools/privacycheck/hooks/commit-msg "$hooks/commit-msg"
chmod +x "$hooks/pre-commit" "$hooks/pre-merge-commit" "$hooks/commit-msg"
echo "The privacy check now runs before each commit and merge. Git runs no check for"
echo "a cherry-pick or a rebase. Before a push, look at everything:"
echo "  go run ./tools/privacycheck history"
