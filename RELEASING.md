# Releasing Greenkeeper

Releases are automated with [GoReleaser](https://goreleaser.com/) when you push a version tag.

## Prerequisites (one-time)

### 1. Homebrew tap repository

The formula is published to [RussellBloxwich/homebrew-tap](https://github.com/RussellBloxwich/homebrew-tap). That repo must exist (it is created empty; GoReleaser adds `Formula/greenkeeper.rb` on first release).

### 2. `HOMEBREW_TAP_TOKEN` secret

GitHub’s default `GITHUB_TOKEN` in Actions can create the release on **this** repo but **cannot** push commits to `homebrew-tap`. Add a personal access token:

1. GitHub → **Settings** → **Developer settings** → **Personal access tokens**
2. Create a **fine-grained** token (recommended) or classic token with:
   - **Repository access:** only `RussellBloxwich/homebrew-tap`
   - **Permissions:** Contents: Read and write
3. In **RussellBloxwich/greenkeeper** → **Settings** → **Secrets and variables** → **Actions** → **New repository secret**
   - Name: `HOMEBREW_TAP_TOKEN`
   - Value: the token

Without this secret, the release job will still build binaries and attach them to the GitHub Release, but the Homebrew formula update step will fail.

## Cut a release

```bash
# Ensure main is green
git checkout main && git pull

# Tag (semver)
git tag v0.1.0
git push origin v0.1.0
```

The [Release workflow](.github/workflows/release.yml) runs GoReleaser, which:

- Runs tests and `go mod tidy`
- Builds `greenkeeper` for darwin/linux × amd64/arm64
- Uploads archives and checksums to the GitHub release for this tag
- Opens a commit on `homebrew-tap` updating `Formula/greenkeeper.rb`

Users install with:

```bash
brew install RussellBloxwich/tap/greenkeeper
```

From source, the module path is `github.com/russellbloxwich/greenkeeper`.

## Dry run locally

With [GoReleaser installed](https://goreleaser.com/install/):

```bash
goreleaser release --snapshot --clean --skip=publish
```

## Core Homebrew (optional)

To get into `brew install greenkeeper` without a tap, you would submit a formula PR to [homebrew-core](https://github.com/Homebrew/homebrew-core) separately; that process is stricter (audit, notability). The tap above is the supported path for this project.
