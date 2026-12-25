# Readiness

**Beta.** State of 25 December 2026. Built and tested by one Claude session. There has been no separate review yet, no
independent security review by people, and nobody outside has tried it.

| Gate | State | Evidence, or what is missing |
|---|---|---|
| 1. Function | Passed | Two real programs with 9 and more releases, and a demo server with 11 doors that can be opened one by one. See [COMPARISON](COMPARISON.md) |
| 2. Security | Open | [SECURITY](../SECURITY.md) names the risks with a test for most. No separate review |
| 3. Safe defaults | Passed | Only `127.0.0.1`, no redirects, a small environment for the program. The settings name commands, so they must be trusted |
| 4. Tests | Open | Unit, end-to-end and three fuzz tests. No goal for coverage is proven |
| 5. Failure | Passed | Program that does not start, refused login, sample that fails, missing description, Ctrl+C: each ends with code 2 and leaves nothing behind |
| 6. Build | Passed | One dependency, locked. `build.sh` gives the same bytes twice |
| 7. CI | Open | The workflow is written, but it has never run, because there is no repository on GitHub yet |
| 8. Supply chain | Open | Actions pinned, SBOM, checksums. `govulncheck` and CodeQL can only run in CI |
| 9. Operation | Open | Tested only as a command by hand, not in the pull requests of a real team |
| 10. Performance | Open | PERF |
| 11. Release | Open | Nothing is released |
| 12. Documentation | Open | Written, but nobody except its author has followed it |

## Not tested

Programs with a database server (`save` and `restore` are only tried with a copied file), programs in a container, logins with
cookies in a real program, form uploads other than the two examples, macOS.
