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

Five pairs of releases, eight published flaws chosen by title. The tool and the settings were frozen before the first comparison,
and the settings have not been improved since, so this is the honest number for a program that StayShut has never seen: **4 of 8**.

| Flaw | Pair | Result |
|---|---|---|
| 37w2, permissions in a private organisation | 1.25.5 to 1.25.4 | found |
| qm72, deleting a time entry through another issue | 1.25.5 to 1.25.4 | found |
| x92v, draft releases shown to readers | 1.25.5 to 1.25.4 | found |
| v73x, labels of a private organisation | 1.26.3 to 1.26.2 | found |
| fhq3, tracked times shown after access ended | 1.25.5 to 1.25.4 | missed |
| hgr3, access that was taken away again | 1.25.4 to 1.25.3 | missed |
| cm54, deleting a release with a protected tag | 1.25.2 to 1.25.1 | missed: no protected tag in the sample data |
| 3fwp, a person who may only use a part of a repository | 1.26.2 to 1.26.1 | missed: no such person in the sample data |

It also found that a writer could link an issue to one in a private repository they may not see (1.25.2 to 1.25.1). No reported
opening was false. Twice, a stopwatch that moved on by a minute was listed under "unclear". 282 of 467 operations were tested,
91 to 97 were named as not tested, and the settings leave the others out. A pair took 23 to 35 minutes, two at a time on four cores.

1.25.5 compared with itself: nothing opened, but the frozen version listed 5 operations under "unclear" that were wrong. It gave the
same commit hash two names. That is fixed. The corrected version
found nothing in the same comparison, and still finds the five openings above.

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
