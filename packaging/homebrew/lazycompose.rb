class Lazycompose < Formula
  desc "Terminal UI for managing Docker Compose stacks"
  homepage "https://github.com/mcbulazs/lazycompose"
  version "0.6.2"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/mcbulazs/lazycompose/releases/download/v0.6.2/lazycompose_darwin_arm64.tar.gz"
      sha256 "d65e16daebfc8fe1deb75d54074d653bd058c4db1a2a3f9dd380652be431ef83"
    end
    on_intel do
      url "https://github.com/mcbulazs/lazycompose/releases/download/v0.6.2/lazycompose_darwin_amd64.tar.gz"
      sha256 "20f4c26bdea47cc15ccb2add04bc747e18d24d2478076be125a48afe7f498b39"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/mcbulazs/lazycompose/releases/download/v0.6.2/lazycompose_linux_arm64.tar.gz"
      sha256 "2fafb0019744c79f98619605e196b2f48d7c16dd424d33b16c32c6a1e5c6c38c"
    end
    on_intel do
      url "https://github.com/mcbulazs/lazycompose/releases/download/v0.6.2/lazycompose_linux_amd64.tar.gz"
      sha256 "b8548903da2c3187d95b73937eb57964069e2883c7e322d33ac27669b9eea493"
    end
  end

  def install
    bin.install "lazycompose"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/lazycompose -version")
  end
end
