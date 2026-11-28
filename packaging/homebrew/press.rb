class Press < Formula
  desc "Builds, signs, notarises and ships a project's release on a Mac"
  homepage "https://github.com/leeovery/press"
  version "{{version}}"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/leeovery/press/releases/download/v#{version}/press_#{version}_darwin_arm64.tar.gz"
    sha256 "{{sha256_darwin_arm64}}"
  end
  on_intel do
    url "https://github.com/leeovery/press/releases/download/v#{version}/press_#{version}_darwin_amd64.tar.gz"
    sha256 "{{sha256_darwin_amd64}}"
  end

  def install
    bin.install "press"
  end

  test do
    assert_match "press version #{version}", shell_output("#{bin}/press --version")
  end
end
