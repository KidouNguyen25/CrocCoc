#!/bin/sh
set -eu

repo_root=$(pwd)
worker_dir="$repo_root/backend/engine-spike/worker"
patch_file="$repo_root/backend/engine-spike/croc-v11.6.4-manifest-only.patch"
upstream_commit="f4cfdc17e06ac8a5834e146666798170138c3391"
source_root="$repo_root/.tmp/croccoc-engine-spike-source-verified"
croc_root="$source_root/croc"
mod_file="$worker_dir/candidate-linux.mod"
sum_file="$worker_dir/candidate-linux.sum"
linux_output="$repo_root/.tmp/croccoc-engine-spike-linux-candidate"
windows_output="$repo_root/.tmp/croccoc-engine-spike-windows-candidate.exe"
windows_test_output="$repo_root/.tmp/croccoc-engine-spike-windows-candidate.test.exe"

if ! command -v git >/dev/null 2>&1; then
  apt-get update
  apt-get install -y --no-install-recommends git
  rm -rf /var/lib/apt/lists/*
fi
if [ -e "$source_root" ] || [ -e "$mod_file" ] || [ -e "$sum_file" ]; then
  echo "Refusing to overwrite an existing candidate build workspace." >&2
  exit 1
fi
mkdir -p "$repo_root/.tmp"
mkdir -p "$source_root"
cleanup() {
  rm -rf "$source_root" "$mod_file" "$sum_file"
}
trap cleanup EXIT INT TERM

git clone --filter=blob:none --no-checkout https://github.com/schollz/croc.git "$croc_root"
git -C "$croc_root" checkout --quiet --detach "$upstream_commit"
actual_commit=$(git -C "$croc_root" rev-parse HEAD)
[ "$actual_commit" = "$upstream_commit" ] || { echo "Pinned Croc commit mismatch." >&2; exit 1; }
git -C "$croc_root" apply --check "$patch_file"
git -C "$croc_root" -c core.whitespace=cr-at-eol apply "$patch_file"

cp "$worker_dir/go.mod" "$mod_file"
cp "$worker_dir/go.sum" "$sum_file"
go mod edit -modfile="$mod_file" "-replace=github.com/schollz/croc/v11=$croc_root"

export CGO_ENABLED=0
export GOARCH=amd64
export GOAMD64=v1
export GOENV=off
export GOFLAGS=
export GOTOOLCHAIN=go1.27.4
export GOWORK=off

cd "$worker_dir"
go version
go test -modfile="$mod_file" -trimpath -buildvcs=false -tags croc_no_tailcat ./...
go vet -modfile="$mod_file" -tags croc_no_tailcat ./...
loopback_log=$(go test -modfile="$mod_file" -trimpath -buildvcs=false -tags croc_no_tailcat -run '^TestCrocCocManifestOnlyLoopback$' -count=1 -timeout=60s -v github.com/schollz/croc/v11/src/croc) || { printf '%s\n' "$loopback_log"; exit 1; }
printf '%s\n' "$loopback_log"
printf '%s\n' "$loopback_log" | grep -q '^--- PASS: TestCrocCocManifestOnlyLoopback ' || { echo "Required manifest loopback test did not pass." >&2; exit 1; }
go test -modfile="$mod_file" -trimpath -buildvcs=false -tags croc_no_tailcat -run '^TestCrocCoc(ResumeHooksAndBundleSafety|ReceiveChunkHookDisablesBundleAndIsRetained)$' -count=1 -timeout=60s github.com/schollz/croc/v11/src/croc
go vet -modfile="$mod_file" -tags croc_no_tailcat github.com/schollz/croc/v11/src/croc

mkdir -p "$repo_root/.tmp"
go build -modfile="$mod_file" -trimpath -buildvcs=false -tags croc_no_tailcat -o "$linux_output" .
GOOS=windows go build -modfile="$mod_file" -trimpath -buildvcs=false -tags croc_no_tailcat -o "$windows_output" .
GOOS=windows go test -c -modfile="$mod_file" -trimpath -buildvcs=false -tags croc_no_tailcat -o "$windows_test_output" .
env -u GOOS go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -mode=binary "$windows_output"

echo "Linux candidate SHA-256:"
sha256sum "$linux_output"
echo "Windows candidate SHA-256 (not pinned):"
sha256sum "$windows_output"
echo "Candidate build and Linux tests passed. Windows-only IPC test still requires native Windows execution."
rm -f "$linux_output" "$windows_output" "$windows_test_output"