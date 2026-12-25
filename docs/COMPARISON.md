# Comparison with other tools

State of 25 December 2026. Measured on one machine, by the people who built StayShut. Repeat it before you rely on it.

## The test

Vikunja, a to-do server, has published many access flaws. The release with the fix plays "old", the one before it "new", so each
fixed flaw becomes a protection that got lost among all other changes of a release. We took every report in the OSV database that
a person with an ordinary account, or none, can use through the normal REST API: 21. Two of them (f95f, jfmm) could not be
reproduced by hand on these releases and do not count, so 19 are left.

| Tool | Found of 19 | Notes |
|---|---|---|
| StayShut, prototype, settings frozen before the test | 6 of 6 for tuning, **8 of 13 held back** | The honest number for a program it has not seen |
| StayShut 0.1.0 with improved settings | 17 opened, 1 unclear, 1 missed | Settings and tool were improved after looking at the misses, so this is no blind test |
| Semgrep 1.190.0 | 0 | Rule packs for Go, secrets and security. Only findings that are new in the flawed release count |
| EvoMaster (black box, 6 minutes per release, 4 people) | 0 | It reports other access problems, such as answers that betray that something exists |

### Vikunja in detail

Eight comparisons, 70 to 140 seconds each with one worker. "Opened" held 29 findings. All come from a real difference between
the releases: the 17 reports, several more doors that no report on our list describes (for example, a comment can be
changed through a wrong task), and a lost `X-Content-Type-Options`. One of them is only an echo of another flaw: Alice sees the task that
a stranger linked to hers. Missed: pjr3, which needs one project inside another with different rights for the same person. The
sample data has no such case. 2.7.0 compared with itself: silent.

### Gitea

GTLONG

## What others do better

- **Semgrep, CodeQL** and other readers of source code need no running program and no sample data, and find other kinds of flaws.
- **EvoMaster, Schemathesis, ZAP** find crashes, injections and doors that were always open. StayShut finds none of these.
- **Tools with a written table of who may do what** (for example authz-regression-kit, PermissionDiff, your own tests) can find
  everything that somebody wrote down, also doors that were open before. For a program with clear roles, write those tests.
- **AI reviewers** read the reason for a change. In a [published test](https://arxiv.org/html/2610.00977v1) of 30 access flaws, a
  plain AI agent found 3, and a special research system 17 to 19 for about 44 dollars per project. We have not compared them.

## Not measured

AuthProbe, gingernut and Tripwire are small, new tools with a similar goal. We read them and did not run them. As far as we can
tell from the source, none of them compares two running versions or mixes the ids of two people in one request. Gingernut repeats
the requests of the owner as somebody else, which could touch up to 8 of the 19 by our estimate. ZAP and commercial tools were
not run either.

## Repeat it

`examples/vikunja/run.sh 2.4.0 2.3.0` and `examples/gitea/run.sh 1.25.5 1.25.4` fetch the releases and compare them.
