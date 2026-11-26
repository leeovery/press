class Kit < Formula
  desc "Set up a Mac from a config repository, and keep it that way"
  homepage "https://github.com/example/kit"
  version "0.5.5"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_arm64.tar.gz"
    sha256 "1111111111111111111111111111111111111111111111111111111111111111"
  end
  on_intel do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_amd64.tar.gz"
    sha256 "2222222222222222222222222222222222222222222222222222222222222222"
  end

  def install
    bin.install "kit"
    libexec.install "kit.app"
  end

  test do
    assert_match "kit version", shell_output("#{bin}/kit --version")
  end
end
