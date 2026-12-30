# Contributing

## Branch flow

- `main` is the stable release line. Merge reviewed pull requests here for stable GitHub releases.
- `dev` is the continuous prerelease line. Merge pull requests here for `-dev.N` prereleases.
- Feature branches should start from `dev` by default. Open pull requests against `dev`; promote tested changes from `dev` to `main` with a pull request when ready for stable release.
- Protect `main` and `dev` in GitHub branch settings and require the **CI and Release / Verify Go, frontend, and Docker** check before merging. The workflow itself does not change repository branch-protection settings.

## Commit messages and versions

Release automation follows Conventional Commits:

- `fix: ...` creates a patch release.
- `feat: ...` creates a minor release.
- `feat!: ...`, `fix!: ...`, or a `BREAKING CHANGE:` footer creates a major release.
- `docs:`, `test:`, `ci:`, `build:`, `chore:`, `refactor:`, and other non-release commits do not create a release by themselves.

`main` produces stable tags such as `v1.2.3` and GitHub releases. `dev` produces prerelease tags such as `v1.3.0-dev.1`; repeated release-worthy commits increment the prerelease number. GitHub marks those releases as prereleases. Alpha, beta, and release-candidate channels are not configured: they need separate prerelease branches or an explicit promotion workflow. `dev` deliberately uses one stable `dev` identifier.

Releases and notes are created by semantic-release in GitHub Actions after all verification jobs pass. No npm package is published, no Docker image is pushed, and no release is made for a commit that does not meet the release rules. The release job uses the repository-provided `GITHUB_TOKEN`; it requires Actions to be allowed to create and approve pull requests/releases under repository settings.

## Local checks

```sh
go test -race ./...
go vet ./...
go build -o /tmp/droptracker ./backend/
npm ci --prefix admin
npm --prefix admin test
npm --prefix admin run build
docker compose config -q
docker compose build
```

Docker Compose builds and runs the Go API and compiled admin SPA in one service. The admin SQLite database is persisted in the `admin-data` volume. SMTP is optional.
