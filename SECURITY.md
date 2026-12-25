# Security

Please report a weakness privately, not in a public issue: on the Security tab of the repository with "Report a vulnerability".
If that button is missing, open an issue that only asks for a private contact. There has been no independent security review.

## What is protected, and how it is tested

| Risk | Protection | Test |
|---|---|---|
| Requests reach another computer | Requests go to `127.0.0.1` and a port that StayShut chose, whatever the API description says. Redirects are not followed, proxies are not used | `TestNoRedirect`, `TestOnlyThisComputer` |
| The program under test finds a real database or a password | It gets `PATH`, `HOME`, `USER`, `LANG`, `TMPDIR`, what the settings name, and nothing else from your variables | `TestEnvironment` |
| Something keeps running or lies around | Programs are ended with everything in their group, also after an error or Ctrl+C, if one lives on, the exit code is 2. The temporary folder is removed. If StayShut itself is killed (`kill -9`), Linux ends only the command that it started, so let a script start your program with `exec`; the folder then stays | `TestFailures`, `TestStop`, `TestNoFalseCalm` |
| An answer steers your terminal | Control characters are replaced in the text and in the SARIF file | `TestText` |
| A broken setup looks like a good result | If the program does not start, the sample data can't be made or nothing works for the owner, the exit code is 2. Operations that don't work for the owner are listed as not tested | `TestFailures`, `TestOnlyCheck` |
| A login ends on the way, so that everything is refused and looks safe | At the end, one request that needs the login is repeated for each person. If it fails, or if no person has such a request, the exit code is 2. Single people without one are named | `TestFailures`, `TestUnprovenLogin`, `TestNoFalseCalm` |
| The sample data does not come back, or the program refuses because of too many requests | What the owners could read must be there again after a restart. An answer 429 ends the comparison with code 2 | `TestNoFalseCalm`, `TestTooManyRequests` |
| An endless or huge answer | 30 seconds and 16 MiB for each answer. More ends the comparison with code 2 | `TestEndlessAnswer`, `TestHugeAnswer` |

## What is not protected

- **`stayshut.yaml` is a script.** It names commands that StayShut runs with your rights. Do not run one from a stranger, and do
  not run the pull request of a stranger on a machine with secrets.
- **The program under test is not in a sandbox.** It may send mail, call webhooks or read your files, as whenever you start it.
- **The result can hold data of the program.** That is made-up data, unless you pointed it at something real. Don't.
- Other users of the same computer can reach the ports while a comparison runs.
