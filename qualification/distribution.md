# Evidence: distribution matrix

The measured table is [docs/en/distribution-matrix.md](../docs/en/distribution-matrix.md) (Arabic:
[docs/ar/distribution-matrix.md](../docs/ar/distribution-matrix.md)); the raw records are in
`tests/distribution/results/2026-12-04/`.

- Date: 2026-12-04 (run L69), snapshot `0.0.0-SNAPSHOT-bf2e4b2`, built with `goreleaser release --snapshot` and signed
  with the development key (not the release key).
- Command: `sh tests/distribution/matrix.sh` (macOS arm64 host, Docker for Linux, the Windows ARM64 VM).
- Result: 16 of 16 cells pass. Windows `winget` is "validate only" (`winget validate` passes; the local-manifest
  install setting is off on the VM).
- Not produced: the SBOM (`syft` is absent on this host; the snapshot ran with `--skip=sbom`).
