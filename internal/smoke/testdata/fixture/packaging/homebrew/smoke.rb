class Smoke < Formula
  desc "The fixture press's smoke test releases"
  homepage "https://example.com/smoke"
  version "{{version}}"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://example.com/smoke/v#{version}/smoke_#{version}_darwin_arm64.tar.gz"
    sha256 "{{sha256_darwin_arm64}}"
  end
  on_intel do
    url "https://example.com/smoke/v#{version}/smoke_#{version}_darwin_amd64.tar.gz"
    sha256 "{{sha256_darwin_amd64}}"
  end

  def install
    bin.install "smoke"
    prefix.install "Smoke.app"
  end

  test do
    assert_match "smoke version #{version}", shell_output("#{bin}/smoke --version")
  end
end
