# Security policy

## Reporting a vulnerability

Please do not open a public issue. On GitHub, open the **Security** tab of this repository and choose
**Report a vulnerability**. Only the maintainers can see the report.

Include the version (`GET /version`), what an attacker can do, and the steps to reproduce it. Test only against your own
installation, never against someone else's.

## Supported versions

Fixes go into the latest release and the `main` branch.

## More

The [threat model](docs/threat-model.md) lists the controls and the known gaps. `make security` runs govulncheck, gosec
and gitleaks.
