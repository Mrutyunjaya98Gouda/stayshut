# StayShut

Did this change open a door?

StayShut starts the old and the new version of your web program side by side on your computer, fills both with the same made-up
data, and sends the same requests as several people: the owner, somebody who was invited, a stranger, and a visitor who is not
logged in. It reports only what the new version allows and the old one refused.

You do not write down who may do what. The old version is the answer sheet.

> Beta. No independent security review yet. See [what it can't see](#what-it-cant-see) and [READINESS](docs/READINESS.md).

## See it work

```
go install github.com/Mrutyunjaya98Gouda/stayshut/cmd/stayshut@latest
stayshut demo
```

The demo is a small notes server in which a few doors were opened on purpose. Shortened:

```
OPENED: refused by the old version, allowed by the new one

  1. DELETE /notes/{note}
     rita, stan can now do what the old version refused
     example: rita sends DELETE /notes/2
              names: note of private
              old version 404, new version 200

  4. GET /notes/{note}/comments/{comment}
     rita, stan can now read what the old version did not show
     example: rita sends GET /notes/8/comments/3
              names: note of rita, comment of private
              old version 404, new version 200
              shows private: comment.text (ssprivate003x)
```

The second one is the kind that people miss in a review: Rita names her own note, and the comment of somebody else.

## Use it on your program

You need Linux, a program with an OpenAPI or Swagger description, and a command that starts each version.

1. `stayshut init` writes a `stayshut.yaml`. Fill in how the versions start, how a test person signs up and logs in, and a few
   requests that create sample data. [CONFIGURATION](docs/CONFIGURATION.md) explains each part.
2. `stayshut check` starts both versions and lists which operations can be tested with your sample data, and which can't.
3. `stayshut run` compares them. The exit code is 0 if no opened door was found, 1 for an opened door, 2 if it could not be
   tested. Requests that are only "unclear" do not change the code, so read the last line of the output.

In a pull request, "old" is the main branch and "new" is the change. A door that you open on purpose goes under `accept`, with
your reason. `--sarif FILE` writes a result that code hosts can show.

For GitHub, with a Go program that serves its API description:

```yaml
on: pull_request
permissions: {contents: read}
jobs:
  stayshut:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@v7
        with: {fetch-depth: 0, persist-credentials: false}
      - run: |
          go build -o new/server ./cmd/server
          git worktree add ../base "$(git merge-base HEAD "origin/$GITHUB_BASE_REF")"
          (cd ../base && go build -o "$GITHUB_WORKSPACE/old/server" ./cmd/server)
          go install github.com/Mrutyunjaya98Gouda/stayshut/cmd/stayshut@latest
          "$(go env GOPATH)/bin/stayshut" run
```

Both versions use the `stayshut.yaml` of the pull request. So a change to it deserves the same look as a change to the code.

[examples/vikunja](examples/vikunja), [examples/gitea](examples/gitea) and [examples/memos](examples/memos) are complete settings
for three real programs. They hold 21 to 81 sample requests, so expect some work for your own.

## What it notices

| | Example |
|---|---|
| Reading | An answer holds planted text or a random key of somebody else, or a refused address answers now |
| Writing | A change that was refused is accepted now |
| Side effects | Both versions accept the request, but only in the new one something of the owner changes |
| Headers and cookies | `Content-Security-Policy` and similar are gone, a cookie lost `HttpOnly`, any website may read the answers |

It tries the ids of two people in one request, in the address, the query and the body, because that is where checks get lost. Each
finding is repeated from a fresh start before it is reported.

## How well does it work?

Measured on real, published flaws: the release with the fix played "old", the one before it "new".

- **Vikunja**, a to-do server: 19 flaws that can be reproduced. The first prototype, frozen before the test, found 8 of the 13 in
  releases it had never seen. After improving the tool and the settings, 17 of 19 are reported as opened and one as unclear.
  That second number is no blind test.
- **Gitea**, a code hosting server with 467 operations, tool and settings frozen before the test: 4 of 8 published
  flaws found in 5 pairs, plus one real opening that was not on our list, and no false one. 282 operations were tested, 91 to 97
  could not be. The other 4 were missed, at least 2 of them because the sample data did not have the situation they need.
- **Memos**, a notes server, tested by the reviewer in the same way: 2 of 4 published flaws, one more real opening, no false one, in
  19 seconds. One flaw was missed because its addresses got new names in between.
- Semgrep and EvoMaster found none of the Vikunja flaws. Three small tools with a similar goal were not run.
- A release compared with itself: silent for Vikunja. For Gitea the frozen version opened nothing but listed 5 operations wrongly
  under "unclear"; after a fix, one full run was silent.

Details, the other tools and how to repeat it: [COMPARISON](docs/COMPARISON.md).

## What it can't see

- **Doors that were open before.** It compares. A flaw that both versions have stays silent.
- **Operations that only the new version has.** They are listed, not judged. An address with a new name counts as a new one.
- **More damage where some was allowed.** If the old version already lets a person change a thing, what else changes is not compared.
- **Other settings of your program.** A door that opens only with sign-up switched off needs a run with sign-up switched off.
- **What your sample data does not cover.** `stayshut check` tells you what that is.
- Web pages without an API description, GraphQL, WebSockets, single sign-on, mail, races, code injection, overload.
- **Addresses that change data when they are read,** such as `GET /notes/5/archive`. If a thing disappears that way, StayShut notices
  and works more slowly. Smaller changes it may miss, so name such addresses under `skip`.
- "No opened door found" is no proof that there is none.

## Safety

StayShut sends requests only to `127.0.0.1` and never follows a redirect. It starts the commands that your settings name, so
treat a `stayshut.yaml` like a script and do not run one from a stranger. Your program gets a small environment, not all your
variables, so that it does not find the address of a real database there. **Never point it at real data:** it deletes and changes
things all the time. Your program itself may still send mail or call others if its settings say so.

Report a weakness: [SECURITY](SECURITY.md). License: Apache-2.0.
