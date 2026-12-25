# Decisions

1. **The old version is the answer sheet.** Tools that find broken access rules need somebody who writes down who may do what, or
   they guess. In a change, the version before it already answers that. The price: a door that was always open stays unseen.
2. **Two real programs, no recording.** Replaying recorded traffic would miss the requests that nobody sends, and those are the
   ones that matter here.
3. **Ids of two people in one request.** Most of the real flaws that we studied check one id and forget the other. So every
   parameter is tried with own and with foreign things, in the address and in the body.
4. **Planted texts instead of comparing whole answers.** Two versions differ in many harmless ways. A text of Alice in an answer
   to Rita that was not there before is hard to explain away.
5. **Side effects only if the old version changed nothing there.** Otherwise every new field would be a finding.
6. **Everything twice.** A finding must happen again from a fresh start, or it is "unclear".
7. **"Opened" is strict, "unclear" is generous.** Only "opened" sets the exit code. If the old version answered "your request is
   wrong" (400) instead of "no" (401, 403, 404), nobody can tell whether it protected anything, so that is unclear.
8. **Back to the start after each accepted change.** Slow for programs that start slowly, but findings do not depend on order.
9. **No list of operations that "look safe".** What does not work for the owner is shown as not tested.
10. **A small environment for the program.** A shell often holds the address of a real database. See [SECURITY](../SECURITY.md).
11. **No AI.** The same input gives the same result, and nothing leaves the computer.
12. **An error instead of calm.** If too many requests are refused as too many, if the sample data does not come back after a
    restart, if a part of the program lives on, or if no login can be proven, the exit code is 2. All of these look like closed doors.
13. **Linux first.** It is built for Linux. The source also compiles on macOS, where nobody has tried it.
