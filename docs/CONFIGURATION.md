# Settings

One file, `stayshut.yaml`. `stayshut init` writes a small one, `stayshut check` tells what works. Unknown names are refused.

## Starting the program

```yaml
version: 1
api: /openapi.json          # address on the running program, or a file; {side} is old or new
base: /api/v1               # put before every address; default: what the API description says
ready: /health              # asked until it answers; default: /
env: {APP_DATA: "{dir}"}    # for both versions
pass: [LICENSE_KEY]         # variables of yours that the program may see
old: {start: [./old/server, --port, "{port}"], env: {}}
new: {start: [./new/server, --port, "{port}"], env: {}}
```

`{port}` is a free port, `{dir}` an empty folder. After every accepted change StayShut stops the program, puts `{dir}` back and
starts it again. So **everything the program stores must be in `{dir}`**. If it uses a database server, name commands instead:

```yaml
old:
  start: [./old/server]
  save: [sh, -c, "pg_dump -Fc app_old > {saved}.dump"]
  restore: [sh, -c, "pg_restore --clean -d app_old {saved}.dump"]
  stop: []                  # only if ending the process is not enough, as with docker run
```

A program that starts in half a second is compared in a minute. One that needs 20 seconds takes very long.

## People and sets

```yaml
everyone:                   # what all people have in common
  signup: {do: POST /register, body: {name: "{name}", email: $email, password: made-up-1234}}
  login: {do: POST /login, body: {name: "{name}", password: made-up-1234}}
  token: data.token         # where the token is in the answer
  header: "Authorization: Bearer {token}"   # this is the default
people: {alice: {}, rita: {}, stan: {}}
sets: {private: alice, shared: alice, rita: rita, stan: stan}
targets: [private, shared]
```

- Instead of `token`: `cookies: true` keeps the cookies of the login. `basic: PASSWORD` uses HTTP basic authentication.
  `headers: {X-Key: abc}` sends fixed headers. `signup: {as: root, ...}` lets another person, named before, create this one.
  `helper: true` is for an administrator who only prepares things and is not tested.
- A **set** is one copy of all samples with its owner. **targets** are the sets that others must not reach. Give the other people
  a set too: then their own things can be mixed with foreign ones, and that finds the most.
- A visitor who is not logged in, `nobody`, is always tested.

## Sample data

```yaml
samples:                    # sent once per set, by its owner
  - {do: POST /notes, body: {title: $text}}
  - {do: "POST /notes/{note}/comments", body: {text: $text}}
  - {do: "POST /notes/{note}/files", upload: {file: $text}}
  - {do: "GET /notes/{note}/views", save: view, id: "[kind=board].id"}
links:                      # sent once, by the person named
  - {as: alice, do: "POST /notes/{shared.note}/readers", body: {name: rita}}
examples:                   # not sent, only bodies that work
  - {do: "PUT /notes/{note}", body: {title: changed}}
```

- `$text` and `$email` become unique texts. If one shows up in an answer to somebody else, StayShut knows whose it is.
- The answer's `id` is remembered under the kind: `POST /notes` gives `{note}`. `save` gives another name, `id` another place
  (`data.0.id`, `[kind=board].id`). `{shared.note}` is the note of the set `shared`.
- An operation that needs a query gets it here: `do: "PATCH /notes/{note}?fields=title"`. It is used for everybody.
- Things that are called `notes/5` in an answer and live at `/notes/5` work as they are.
- A random value in an answer, such as a key for a public link, is followed as well.
- `upload: {file: png}` sends a small picture.
- Let no sample replace what an earlier one wrote. `stayshut check` lists planted texts that their owner never sees.

## Fine tuning

```yaml
kinds:                      # what a parameter or field stands for, if the name does not say it
  assignee: user
  format: "=pdf"            # a fixed value; "=pdf|png" tries both
  owner_note: note          # also a parameter in the query, as in /export?owner_note=5
  "* /reports/*/files/{} id": reportfile    # only for some operations
queries: ["GET /notes?all=true"]            # more ways to ask; lists of values in the API description are tried anyway
skip: [POST /logout, "/admin/*"]            # never sent
                            # on the command line, --only "* /notes/*" limits a run to a part
accept:
  - {do: "GET /notes/{id}/comments", who: [rita], reason: "comments are public since version 2"}
  - {do: HEADER /X-Frame-Options, reason: "replaced by the content security policy"}
```

## The result

- **Opened**: refused by the old version, allowed by the new one, twice in a row.
- **Unclear**: worth a look. The old version called the request wrong instead of refusing it, the person could see the same data
  elsewhere, the new version no longer refuses but complains about the request, or it happened only once.
- **Not really tested**: the operation does not even work for the owner. Others being refused then proves nothing.
