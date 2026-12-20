#!/usr/bin/env bash
# Cut a release in two steps, both on main.
#
#   scripts/release.sh prepare 0.1.0   # date CHANGELOG.md's [Unreleased]
#   scripts/release.sh tag             # after that commit is pushed: tag it
#   scripts/release.sh notes 0.1.0     # print one release's changelog section
#
# The version lives in one place, the dated heading in CHANGELOG.md. Nothing
# in the code changes at a release: `tess version` reads the tag through Go's
# build information (internal/cli/version.go).
#
# prepare turns [Unreleased] into the dated section and leaves a new, empty
# [Unreleased] above it. It doesn't write the notes and doesn't commit;
# [Unreleased] should already say what changed, and this is the moment to
# read it through.
#
# tag reads the version back from the newest dated heading, checks the
# checkout is clean and exactly origin/main, shows the notes, and asks before
# creating an annotated tag that carries them. It does not push. Pushing the
# tag is what publishes: release.yml makes the GitHub release, and from then
# on `go install ...@latest` resolves to that tag instead of main.
#
# notes is what release.yml calls, so the tag message and the GitHub release
# are cut from the changelog by the same code.
#
# Written for bash 3.2, which is what a Mac has.

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

CHANGELOG=CHANGELOG.md

die() {
    echo "release: $*" >&2
    exit 1
}

require_main() {
    local branch
    branch=$(git rev-parse --abbrev-ref HEAD)
    [ "$branch" = main ] || die "releases are cut on main (you are on $branch)"
}

require_clean() {
    [ -z "$(git status --porcelain --untracked-files=no)" ] || die "the working tree has uncommitted changes"
}

latest_tag() {
    git tag --list 'v*' --sort=-v:refname | head -n 1
}

# true when $1 is strictly after $2; both are MAJOR.MINOR.PATCH. Compared
# number by number, since sort -V is not everywhere.
version_gt() {
    local a b i
    IFS=. read -r -a a <<<"$1"
    IFS=. read -r -a b <<<"$2"
    for i in 0 1 2; do
        [ "${a[$i]}" -gt "${b[$i]}" ] && return 0
        [ "${a[$i]}" -lt "${b[$i]}" ] && return 1
    done
    return 1
}

is_version() {
    [[ "$1" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]
}

# the version of the newest dated section, which is the first one in the file
prepared_version() {
    awk 'match($0, /^## \[[0-9]+\.[0-9]+\.[0-9]+\]/) { print substr($0, 5, RLENGTH - 5); exit }' "$CHANGELOG"
}

# the body of one changelog section: everything after its heading, up to the
# next section heading, without the blank lines at either end
changelog_section() {
    awk -v head="## [$1]" '
    $0 == head || index($0, head " ") == 1 { on = 1; next }
    on && /^## \[/ { exit }
    on && /./ { printf "%s", pending; pending = ""; print; started = 1; next }
    on && started { pending = pending "\n" }
  ' "$CHANGELOG"
}

prepare() {
    local version=${1:-}
    version=${version#v}
    is_version "$version" || die "'${1:-}' is not a version; expected MAJOR.MINOR.PATCH, e.g. 0.1.0"

    require_main
    require_clean

    git fetch --quiet --tags origin
    ! git rev-parse --quiet --verify "refs/tags/v$version" >/dev/null || die "v$version is already tagged"
    local prev
    prev=$(latest_tag)
    [ -z "$prev" ] || version_gt "$version" "${prev#v}" || die "v$version is not after the latest tag, $prev"

    grep -q '^## \[Unreleased\]$' "$CHANGELOG" || die "$CHANGELOG has no [Unreleased] section to release"
    [ -n "$(changelog_section Unreleased)" ] || die "$CHANGELOG's [Unreleased] section is empty; there is nothing to release"

    local today tmp
    today=$(date +%Y-%m-%d)
    tmp=$(mktemp)
    awk -v heading="## [$version] — $today" '
    $0 == "## [Unreleased]" { print; print ""; print heading; next }
    { print }
  ' "$CHANGELOG" >"$tmp"
    cat "$tmp" >"$CHANGELOG"
    rm -f "$tmp"

    cat <<EOF
$CHANGELOG: [Unreleased] is now [$version] — $today.

Read the section through, then commit and push it, and let CI pass:

  git commit -am "Release v$version"
  git push

Then tag it, and push the tag (pushing publishes):

  scripts/release.sh tag
  git push origin v$version
EOF
}

tag() {
    require_main
    require_clean

    local version tag prev
    version=$(prepared_version)
    [ -n "$version" ] || die "$CHANGELOG has no dated section; run: scripts/release.sh prepare X.Y.Z"
    tag="v$version"

    git fetch --quiet --tags origin
    if git rev-parse --quiet --verify "refs/tags/$tag" >/dev/null; then
        die "$tag is already tagged and $CHANGELOG has nothing newer; run: scripts/release.sh prepare X.Y.Z"
    fi

    # Behind, the tag would miss what origin has; ahead, it would point at
    # commits main does not have, and the release workflow refuses those.
    local head upstream ahead behind
    head=$(git rev-parse HEAD)
    upstream=$(git rev-parse origin/main)
    if [ "$head" != "$upstream" ]; then
        ahead=$(git rev-list --count origin/main..HEAD)
        behind=$(git rev-list --count HEAD..origin/main)
        die "this checkout is not origin/main ($ahead ahead, $behind behind); push or pull first"
    fi

    prev=$(latest_tag)
    [ -z "$prev" ] || version_gt "$version" "${prev#v}" || die "$tag is not after the latest tag, $prev"

    local notes
    notes=$(changelog_section "$version")
    [ -n "$notes" ] || die "$CHANGELOG's [$version] section is empty"
    grep -q "^## \[$version\] — [0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}$" "$CHANGELOG" || die "$CHANGELOG's [$version] heading has no date"

    cat <<EOF
Version:  $tag   (previous: ${prev:-none})
Commit:   $(git log -1 --format='%h %s')

$notes

EOF
    local answer
    read -r -p "Create annotated tag $tag on $(git rev-parse --short HEAD)? [y/N] " answer
    [[ "$answer" =~ ^[Yy]$ ]] || die "not tagged"

    printf '%s\n\n%s\n' "$tag" "$notes" | git tag --annotate --cleanup=verbatim --file=- "$tag"
    cat <<EOF

Tagged $tag. Pushing it publishes the release:

  git push origin $tag
EOF
}

notes() {
    local version=${1:-}
    version=${version#v}
    is_version "$version" || die "'${1:-}' is not a version; expected MAJOR.MINOR.PATCH, e.g. 0.1.0"
    local body
    body=$(changelog_section "$version")
    [ -n "$body" ] || die "$CHANGELOG has no [$version] section, or it is empty"
    printf '%s\n' "$body"
}

case "${1:-}" in
    prepare) prepare "${2:-}" ;;
    tag) tag ;;
    notes) notes "${2:-}" ;;
    *) die "usage: scripts/release.sh prepare MAJOR.MINOR.PATCH | tag | notes MAJOR.MINOR.PATCH" ;;
esac
