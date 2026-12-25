# Readiness

**Beta.** State of 25 December 2026. Built by one Claude session and attacked by a second one, whose fixes nobody else has
reviewed. There has been no independent security review by people, and nobody outside has tried it.

| Gate | State | Evidence, or what is missing |
|---|---|---|
| 1. Function | Passed | Three real programs, 19 releases, and a demo server with 11 doors that can be opened one by one. See [COMPARISON](COMPARISON.md) |
| 2. Security | Open | [SECURITY](../SECURITY.md) names the risks, each with a test. A second session found and fixed a way to lead requests elsewhere. No review by people |
| 3. Safe defaults | Passed | Only `127.0.0.1`, no redirects, a small environment for the program. The settings name commands, so they must be trusted |
| 4. Tests | Open | Unit, end-to-end and three fuzz tests. Statements: 80 % in all. Four pairs of real releases have a fixed expected result ([test.sh](../examples/vikunja/test.sh)) |
| 5. Failure | Passed | Program that does not start, refused login, sample that fails, missing description, Ctrl+C: each ends with code 2 and leaves nothing behind. The same for logins that end, data that does not come back and too many requests |
| 6. Build | Passed | One dependency, locked. `build.sh` gives the same bytes twice |
| 7. CI | Passed | Green on its first run, 25 December 2026, on x86 and ARM: tests with the race detector, fuzzing, the build twice, and the four Vikunja pairs |
| 8. Supply chain | Open | Actions pinned, SBOM, checksums. `govulncheck` finds nothing. CodeQL has one finding: the login cookie of `stayshut demo` has no `Secure`. That server speaks plain http on this computer only, where such a cookie would not be sent. The release workflow has not published anything yet |
| 9. Operation | Open | Tested only as a command by hand, not in the pull requests of a real team. The example for GitHub in the README has not run yet |
| 10. Performance | Open | Vikunja (110 operations) takes 1 to 2 minutes, Gitea (282 of its operations) 17 to 35 minutes, Memos (44) 20 seconds. Each accepted change means a restart, and Gitea needs half a second for it. `--only` limits a run to a part. For a pull request on a large program that is still slow |
| 11. Release | Open | 0.1.0 is the first beta. There is no stable release |
| 12. Documentation | Open | Written, but nobody except its author has followed it |

## Not tested

Programs with a database server (`save` and `restore` are only tried with a copied file), programs in a container, form uploads other than the two examples, macOS.
