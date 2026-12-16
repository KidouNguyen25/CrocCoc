#!/usr/bin/env bash
# Build the pinned, patched Croc worker for the three Android ABIs.
# Spike only: nothing here is shipped, signed or pinned.
#
# Needs: git, Go 1.27.5 and ANDROID_NDK_HOME (NDK r28 or later).
set -euo pipefail

: "${ANDROID_NDK_HOME:?set ANDROID_NDK_HOME to the NDK directory}"
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
# On Git Bash, Go and Git need Windows-style paths.
command -v cygpath >/dev/null && root="$(cygpath -m "$root")"

commit=f4cfdc17e06ac8a5834e146666798170138c3391
out="$root/.tmp/android-build"
src="$out/croc"
[ -e "$src" ] && { echo "$src already exists; inspect or remove it first." >&2; exit 1; }
mkdir -p "$out"

git clone --quiet https://github.com/schollz/croc.git "$src"
git -C "$src" checkout --quiet "$commit"
for patch in croc-v11.6.4-manifest-only.patch croc-v11.6.4-android.patch; do
  git -C "$src" -c core.whitespace=cr-at-eol apply "$root/backend/engine-spike/$patch"
done

worker="$root/backend/engine-spike/worker"
cp "$worker/go.mod" "$out/worker.mod"
cp "$worker/go.sum" "$out/worker.sum"
sed -i 's#\.\./\.\./\.\./\.tmp/croc-engine-spike#../../../.tmp/android-build/croc#' "$out/worker.mod"

case "$(uname -s)" in
  MINGW* | MSYS*) host=windows-x86_64; suffix=.cmd ;;
  Darwin) host=darwin-x86_64; suffix= ;;
  *) host=linux-x86_64; suffix= ;;
esac
bin="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$host/bin"

export GOTOOLCHAIN=go1.27.5 GOOS=android CGO_ENABLED=1 GOWORK=off GOFLAGS=
cd "$worker"
# ABI, GOARCH, NDK compiler prefix (API 29 is the minimum supported level).
while read -r abi arch compiler; do
  GOARCH="$arch" GOARM=7 CC="$bin/$compiler-clang$suffix" go build \
    -modfile="$out/worker.mod" -trimpath -buildvcs=false -tags croc_no_tailcat \
    -o "$out/worker-$abi" .
  echo "built $out/worker-$abi"
done <<'ABIS'
arm64-v8a arm64 aarch64-linux-android29
armeabi-v7a arm armv7a-linux-androideabi29
x86_64 amd64 x86_64-linux-android29
ABIS
