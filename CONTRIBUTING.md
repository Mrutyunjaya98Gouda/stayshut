# Contributing

`go vet ./... && go test -race ./...` checks everything. It needs Linux and no network.

- **Nothing for one program only.** A new rule must make sense for programs that nobody here has seen.
- **Not knowing is an answer.** What can't be tested is listed as not tested, never as safe.
- **A finding must be repeatable.** What happens only once is "unclear".
- A new kind of door needs a flaw in `internal/demo` and a line in `TestEveryDoor`, and `TestSilence` must stay silent.
- The only dependency is the YAML reader. Keep it so.
- Commits follow [Conventional Commits](https://www.conventionalcommits.org/). One pull request for each topic.
