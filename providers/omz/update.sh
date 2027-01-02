#!/bin/sh
set -eu
cd "$1"
current=$2
target=$3

# Fetch from the official repository without changing the user's origin.
git fetch --progress --no-tags https://github.com/ohmyzsh/ohmyzsh.git refs/heads/master
if [ "$(git rev-parse FETCH_HEAD)" != "$target" ] ||
   [ "$(git rev-parse HEAD)" != "$current" ] ||
   [ "$(git symbolic-ref -q HEAD)" != refs/heads/master ]; then
    echo "Checkout or release changed. Run 'rig update' again." >&2
    exit 1
fi
if ! git diff --quiet HEAD -- || ! git diff --cached --quiet HEAD --; then
    echo "Local changes • $1" >&2
    exit 1
fi
git merge --quiet --ff-only --no-autostash --no-overwrite-ignore "$target"
test "$(git rev-parse HEAD)" = "$target"
