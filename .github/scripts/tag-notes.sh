#!/bin/sh
# Writes the message of an annotated tag, without its signature. A tag with no
# message of its own writes nothing: git would give that of the commit.
set -eu
tag=${1:?usage: tag-notes.sh <tag>}
kind=$(git cat-file -t "refs/tags/$tag")
[ "$kind" = tag ] || exit 0
# The message follows the first empty line of the tag object.
git cat-file tag "refs/tags/$tag" | sed -e '1,/^$/d' -e '/^-----BEGIN [A-Z ]*SIGNATURE-----$/,$d'
