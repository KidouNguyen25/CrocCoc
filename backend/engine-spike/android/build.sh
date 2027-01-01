#!/usr/bin/env bash
# Build the pinned, patched Croc worker for the three Android ABIs and place it
# in the app as a native library, which Android allows the app to execute.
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
mkdir -p "$out"

if [ ! -e "$src" ]; then
  git clone --quiet https://github.com/schollz/croc.git "$src"
  git -C "$src" checkout --quiet "$commit"
  for patch in croc-v11.6.4-manifest-only.patch croc-v11.6.4-android.patch; do
    git -C "$src" -c core.whitespace=cr-at-eol apply "$root/backend/engine-spike/$patch"
  done
fi
# A reused checkout must still be the pinned, patched source.
[ "$(git -C "$src" rev-parse HEAD)" = "$commit" ] || { echo "$src is not at the pinned commit." >&2; exit 1; }
git -C "$src" apply --check -R "$root/backend/engine-spike/croc-v11.6.4-android.patch" ||
  { echo "$src does not carry the Android patch; remove it and retry." >&2; exit 1; }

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
libs="$root/android/app/src/main/jniLibs"
# ABI, GOARCH, NDK compiler prefix (API 29 is the minimum supported level).
while read -r abi arch compiler; do
  GOARCH="$arch" GOARM=7 CC="$bin/$compiler-clang$suffix" go build \
    -modfile="$out/worker.mod" -trimpath -buildvcs=false -tags croc_no_tailcat \
    -o "$out/worker-$abi" .
  mkdir -p "$libs/$abi"
  cp "$out/worker-$abi" "$libs/$abi/libcroccoc.so"
  echo "built $libs/$abi/libcroccoc.so"
done <<'ABIS'
arm64-v8a arm64 aarch64-linux-android29
armeabi-v7a arm armv7a-linux-androideabi29
x86_64 amd64 x86_64-linux-android29
ABIS
