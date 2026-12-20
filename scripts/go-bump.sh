#!/usr/bin/env bash
# go-bump.sh: move the Go release CI pins to a new one, rewriting
# toolchain.json and every copy of it at once.
#
# usage: scripts/go-bump.sh <go release>
#
# <go release> is a release (1.27.5) or a release candidate (1.28rc1),
# without the "go". It rewrites:
# - toolchain.json's go.pinned;
# - .go-version, which actions/setup-go reads (a release candidate as
#   1.28.0-rc.1, as setup-go spells it);
# - the fma-sites.txt records, from gc of that release (it is downloaded
#   through GOTOOLCHAIN when it is not the one installed). A change in where
#   gc fuses shows up here, and in the gates the bump runs;
# - goescape.Pinned, the size-class table (internal/emit/sizeclasses.rs),
#   the gc-escapes.txt records and the golden crates that carry the table,
#   all from gc of that release.
# Then it runs TestToolchainDrift, which fails if any copy was missed.
# It changes nothing when the pin is already <go release>, and commits
# nothing.
set -euo pipefail

if [ "$#" -ne 1 ]; then
  echo "usage: $0 <go release>" >&2
  exit 2
fi
new="$1"
if ! printf '%s' "$new" | grep -Eq '^[0-9]+\.[0-9]+(\.[0-9]+|rc[0-9]+)$'; then
  echo "go-bump: not a Go release or release candidate: $new" >&2
  exit 2
fi
cd "$(dirname "$0")/.."

old="$(jq -r .go.pinned toolchain.json)"
if [ "$new" = "$old" ]; then
  echo "go-bump: already pinned to $old"
  exit 0
fi

tmp="$(mktemp)"
jq --arg v "$new" '.go.pinned = $v' toolchain.json >"$tmp"
mv "$tmp" toolchain.json
case "$new" in
  *rc*) printf '%s.0-rc.%s\n' "${new%rc*}" "${new#*rc}" >.go-version ;;
  *) printf '%s\n' "$new" >.go-version ;;
esac

GOTOOLCHAIN="go$new" go test ./internal/patina -run TestFMASites -update-fma-sites >/dev/null

# The rest follows the release in toolchain.json too (RFC 0021): goescape.Pinned
# (TestPinned), the size-class table append's growth rounds up to
# (TestSizeClasses), the records of gc's escape analysis
# (TestGoSliceRecords), and the golden crates that carry the table
# (TestGolden). Missing them turned every go-stable gate red on go1.27.5
# (2026-12-09).
# gc's own spelling (go1.28rc1), which is what `go env GOVERSION` prints;
# .go-version spells a release candidate as setup-go does (1.28.0-rc.1),
# which no go command reports and GOTOOLCHAIN does not accept.
pinned="go$new"
sed -i.bak "s/^const Pinned = \"go[^\"]*\"\$/const Pinned = \"$pinned\"/" internal/goescape/goescape.go
rm -f internal/goescape/goescape.go.bak
grep -q "^const Pinned = \"$pinned\"\$" internal/goescape/goescape.go
GOTOOLCHAIN="go$new" go test ./internal/emit -run 'TestSizeClasses$' -update >/dev/null
GOTOOLCHAIN="go$new" go test ./internal/subset -run 'TestGoSliceRecords$' -update-gc-escapes >/dev/null
GOTOOLCHAIN="go$new" go test ./internal/emit -run 'TestGolden$' -update >/dev/null
GOTOOLCHAIN="go$new" go test ./internal/goescape ./internal/subset ./internal/emit -run 'TestPinned$|TestGoSliceRecords$|TestSizeClasses$|TestGolden$' >/dev/null

go test ./internal/emit -run TestToolchainDrift
echo "go-bump: $old -> $new"
