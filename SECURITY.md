# Security

Please report security problems privately, not in a public issue:
use **Report a vulnerability** on this repository's
[Security tab](https://github.com/localplace-dev/localplace/security/advisories/new).

You'll get a reply within a few days. Fixes ship as a new release, and the
advisory is published once people have had a chance to update.

## Verifying a download

Every release file is built by GitHub Actions from this repository and comes
with signed build provenance. To check that a file you downloaded was built
here and not changed since:

```sh
gh attestation verify localplace-macos-arm64 --repo localplace-dev/localplace
```

`SHA256SUMS.txt` in each release lists the checksums as well.
