cask "sitrep" do
  version "0.11.0"
  sha256 "5555555555555555555555555555555555555555555555555555555555555555"

  # The zip press upload uploads, named by [package] name in sitrep's
  # .press.toml.
  url "https://github.com/example/sitrep/releases/download/v#{version}/SitRep-#{version}.zip"
  name "SitRep"
  desc "Board for Claude Code sessions in the menu bar"
  homepage "https://github.com/example/sitrep"

  livecheck do
    url :url
    strategy :github_latest
  end

  depends_on arch: :arm64

  app "SitRep.app"

  uninstall quit: [
    "com.example.sitrep",
    "com.example.sitrep.notices",
  ]
end
