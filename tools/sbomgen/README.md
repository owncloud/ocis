# sbomgen

Generates the Software Bill of Materials (SPDX 3.0.1, JSON-LD) that is attached to every oCIS release.

It scans the Go modules (`go mod download`, `go mod graph`) and the pnpm lockfile of `web`
(production dependencies only, unless `-npm-dev` is set), reads the license and copyright statements of
every package, and converts the result with the official
[SPDX tools-golang](https://github.com/spdx/tools-golang) library. The document is validated before it is
written; an invalid document makes the tool exit with an error.

```
go -C tools/sbomgen build -o /tmp/sbomgen .
/tmp/sbomgen \
  -go-module . \
  -pnpm-lock web/pnpm-lock.yaml \
  -reuse-toml REUSE.toml \
  -version 9.0.0 \
  -out ocis-9.0.0.spdx3.json
```

Run it from the repository root. Needs network access (Go module proxy, npm registry, spdx.org license list).
Use `-npm-cache <file>` to keep the npm license facts between runs; `-help` lists all flags.

The file name must end in `.spdx3.json`, otherwise SPDX tools such as the online validator read it as SPDX 2.x.

How dependencies are identified and which ones are listed:

- **Go:** every module of the build list, including modules that only tests of dependencies need (`go mod download`
  does not tell them apart). The npm side leaves `devDependencies` out, so the Go side lists more than what is
  shipped. A module with a `replace` directive keeps the path and version of `go.mod` (the `purl`, and the edges
  of `go mod graph`); hash, download location and license are those of the replacement, which the package
  comment names. `go.mod` and `go.sum` are only read (`-mod=readonly`), and `GOFLAGS` of the caller are kept.
- **Licenses:** the license a package declares, else the one its license files name. If the files name several
  different licenses (a dual-licensed package with `LICENSE-MIT` and `LICENSE-APACHE`), the result is
  `NOASSERTION`: an `AND` would claim that all of them apply.
- **Registry outages:** if the facts of an npm package cannot be fetched (registry error, unpublished version),
  the package gets `NOASSERTION` and a warning is printed; the SBOM is still written and the failed package is not
  written to the `-npm-cache` file, so the next run tries again. A tarball that does not match the integrity hash
  of the lockfile still fails the run. The SPDX license list (spdx.org) is required.

The tool does not pin a Go toolchain. Run it with the Go version of the root `go.mod` (`release.yml` does);
`tools/sbomgen/go.mod` may ask for a newer one, which Go fetches for the build.

`tools-golang` is pinned to a pseudo-version, because the SPDX 3 API is not in a tagged release yet; move to a tag
once there is one.

Trivy produces the CycloneDX file that is released next to it (see `release.yml`).

Not covered: binaries and container images (the SBOM lists source dependencies), and a signature of the SBOM.
