#!/bin/sh
# Points the Homebrew formula at a release: bump.sh v0.5.0
#
# Fetches the release's checksums.txt and writes lazycompose.rb. Then copy
# it to Formula/lazycompose.rb in the tap clone
# (git@github.com:mcbulazs/homebrew-tap.git), commit and push.
# Users install with: brew install mcbulazs/tap/lazycompose
set -eu

case ${1:-} in
v[0-9]*.[0-9]*.[0-9]*) tag=$1 ;;
*)
	echo "usage: bump.sh vX.Y.Z" >&2
	exit 1
	;;
esac
cd "$(dirname "$0")"
url=https://github.com/mcbulazs/lazycompose
sums=$(curl -fsSL "$url/releases/download/$tag/checksums.txt")

sum() {
	s=$(printf '%s\n' "$sums" | awk -v f="lazycompose_$1.tar.gz" '$2 == f { print $1 }')
	case $s in
	[0-9a-f]*) [ ${#s} -eq 64 ] && echo "$s" && return ;;
	esac
	echo "no checksum for lazycompose_$1.tar.gz in $tag" >&2
	exit 1
}

darwin_arm64=$(sum darwin_arm64)
darwin_amd64=$(sum darwin_amd64)
linux_arm64=$(sum linux_arm64)
linux_amd64=$(sum linux_amd64)

cat >lazycompose.rb <<EOF
class Lazycompose < Formula
  desc "Terminal UI for managing Docker Compose stacks"
  homepage "$url"
  version "${tag#v}"
  license "MIT"

  on_macos do
    on_arm do
      url "$url/releases/download/$tag/lazycompose_darwin_arm64.tar.gz"
      sha256 "$darwin_arm64"
    end
    on_intel do
      url "$url/releases/download/$tag/lazycompose_darwin_amd64.tar.gz"
      sha256 "$darwin_amd64"
    end
  end

  on_linux do
    on_arm do
      url "$url/releases/download/$tag/lazycompose_linux_arm64.tar.gz"
      sha256 "$linux_arm64"
    end
    on_intel do
      url "$url/releases/download/$tag/lazycompose_linux_amd64.tar.gz"
      sha256 "$linux_amd64"
    end
  end

  def install
    bin.install "lazycompose"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/lazycompose -version")
  end
end
EOF
git --no-pager diff --stat -- . 2>/dev/null || true
echo "wrote $(pwd)/lazycompose.rb for $tag"
