# Downloads a release asset of a private repository through GitHub's API.
class GitHubPrivateReleaseDownloadStrategy < CurlDownloadStrategy
  RELEASE_URL = %r{\Ahttps://github\.com/([^/]+/[^/]+)/releases/download/([^/]+)/([^/]+)\z}

  def _fetch(url:, resolved_url:, timeout:)
    repo, tag, name = url.match(RELEASE_URL)&.captures
    raise CurlDownloadStrategyError.new(url, "it isn't a GitHub release download") unless repo
  end
end

class Stitch < Formula
  desc "Shipping tool for you and your agents"
  homepage "https://github.com/example/stitch"
  version "0.1.2"
  version_scheme 1
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/example/stitch/releases/download/v#{version}/stitch_#{version}_darwin_arm64.tar.gz",
        using: GitHubPrivateReleaseDownloadStrategy
    sha256 "3333333333333333333333333333333333333333333333333333333333333333"
  end
  on_intel do
    url "https://github.com/example/stitch/releases/download/v#{version}/stitch_#{version}_darwin_amd64.tar.gz",
        using: GitHubPrivateReleaseDownloadStrategy
    sha256 "4444444444444444444444444444444444444444444444444444444444444444"
  end

  def install
    bin.install "stitch"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/stitch --version")
  end
end
