CONTRIBUTING.md is binding for agents; read it before any change.

@CONTRIBUTING.md

## Memory

Write nothing to agent memory; the code is the source of truth. Only an explicit
"remember this" from the user saves an entry.

## Checks

CI runs everything a change reaches, once, on the pull request. No agent runs it first.

- Writing or fixing code, run only the tests of the packages you changed
  (`go test ./cli/internal/discovery/`, or that workspace package's `test` script).
- Reviewing, run nothing but a test that proves a finding. Read CI's result with
  `gh pr checks`.
- Never run `mise run check` or a module-wide `./...` sweep before a push. Run it only to
  reproduce a failure CI reported.

## About Ocel

**Ocel deploys apps.** Ocel is the deployment engine: three pieces, each building on the one
before — the CLI works on its own; the SDK and console do not.

- **CLI** — deploys apps. Point it at a project and it builds, provisions and ships to a
  target, with as little configuration as possible.
- **SDK** — adds infrastructure resources. Cloud primitives are function calls in app code,
  and the call _is_ the provisioning step, so there is no separate wiring to keep in sync.
  Proto-backed and language-neutral.
- **Console** — provides the UI over both: a view into what the CLI did and where it landed.
  It lives in github.com/ocelhq/console.

**Targets.** A target is where a deploy lands. A provider target is the customer's own account
(AWS, GCP, a VPS), under their billing and access. **Ocel Cloud** is the zero-config managed
target: a project that names no provider deploys there when the console it is logged in to
offers it, with nothing but the CLI installed. Ocel Cloud is one target among others, never
the default for a project that names a provider, and the open-source engine never depends
on it: its implementation is private, its contracts (`proto/runner/v1`, `proto/endpoint/v1`,
`proto/common/scope/v1`) are public.

## Trust > Ops > Product > Polish

When they conflict:

- Trust = correctness + security + reliability (does the right thing, safely, always)
- Ops = simplicity, operability, maintenance cost (can one person run it)
- Product = DX, perceived performance, customer's cloud bill (what users feel)
- Polish = internal perf, your own spend, elegance (nice, never necessary)

## Vocabulary

[GLOSSARY.md](GLOSSARY.md) is binding: use its words, with its meanings, in code, messages and
pull requests. Never edit it; a term that seems to need an entry is called out in the pull
request.

## Codebase Map

Boundaries, not contents. Every top-level directory is here except dotfile directories,
which are tooling.

- **`packages/`** — everything published to npm, and nothing else. `@ocel/*` is public
  API; nothing internal may claim it.
- **`platform/<vendor>/`** — code targeting someone else's infrastructure. Each vendor
  has its provisioning/deploy Go **and** the JS that runs on it. A second origin cloud
  lands here as a sibling. No import crosses from one vendor into another.
- **`platform/edge/`** — the edge role. `contract/` is the TypeScript an edge and an origin
  both run; the Go they agree on is `pkg/edge`, and `pkg/router` for the router and the
  release records they share. Siblings are edges bought _independently of an origin
  cloud_ — a vendor's native edge belongs under that vendor instead.
- **`platform/s3/`** — the S3 protocol as a store any origin can reach with a static
  credential: the plain-S3 bucket backend and its in-bucket upload sessions. A
  `platform/` path every vendor may import, and it imports none of them.
- **`platform/pgmq/`** — the pgmq engine `ocel dev` and the VPS box both run for topics
  and tasks: the queues, runs and records in a dedicated Ocel database on a pgmq Postgres,
  and the dispatcher that delivers them to workers. Like `platform/s3/`, every vendor may
  import it, and it imports none of them.
- **`platform/realtime/`** — the realtime gateway `ocel dev`, GCP and the VPS box run for
  realtime channels, the token verifier it shares with the AWS authorizer, and the runtime
  proxy's publish service, which publishes over a vendor's own transport. Like
  `platform/s3/`, every vendor may import it, and it imports none of them.
- **`frameworks/<name>/`** — framework support, containing only what is **not** a branch of
  some host: shared protocol, the build-time adapter, and the host-neutral serving
  runtime a host drives through ports. Host-specific glue lives with the host.
- **`frameworks/node/`** — the `<name>` that is a runtime rather than a framework. It takes
  what more than one host must run to serve a plain node function, and nothing that knows
  which host is running it: a host's own entry, packaging and paths stay with that host.
- **`cli/`** — the `ocel` binary: Go internals plus the Node half that is bundled and
  embedded into it, and under `cli/jobimage/` the job image a runner runs it in. Under
  `cli/ocel-job/`, the `ocel-job` binary: the job agent that runs `ocel` in that image,
  wiring `pkg/runner/agent` to the CLI internals it needs. It is never an `ocel` command.
- **`sdk/`** — the Go SDK apps import to declare resources and talk to the dev server.
  Deliberately lean; never depends on the CLI.
- **`python/`** — the uv workspace of everything published to PyPI, and nothing else.
  `ocel` is public API.
- **`crates/`** — the cargo workspace of everything published to crates.io, and nothing
  else. `ocel` is public API.
- **`pkg/`** — one Go module of shared packages any module may depend on;
  `provider/pulumi` is a module of its own. Its packages may import each other and
  nothing else in the repo — never a vendor SDK, the CLI, the SDK or the console.
- **`proto/`** — source of truth for the wire format. Bindings are **generated** — never
  hand-edit generated output.
- **`scripts/`** — development and release tooling, and the emulator and ladder scripts.
- **`www/`** — the docs site at ocel.dev, and what it serves alongside the docs: the
  generated JSON Schema under `public/schema/`.
- **`tests/`** — the suites that drive the real binary — the e2e suite, the dev-server
  suite and the Next compatibility harness — and under `tests/fixtures/<concern>/` the
  apps they drive. The concerns are `deploy`, `lifecycle`, `sdk` and `iac`, and each holds
  few beefy apps, one per framework, each driving everything its concern covers: a new
  feature or primitive extends the app of each framework it reaches. A test that needs an
  app shaped for it alone is a unit or integration test, and keeps that app beside it, as
  `cli/testdata/` does. Under
  `tests/fronts/<name>/`, a proxy a vps box runs in front of ocel: the steps that set
  it up before bootstrap, check it after, and take it down, and the `proxy` option its
  projects set. Both the live suite and the e2e harness drive them.
- **`skills/`** — the agent skills Ocel publishes for its users, one directory per skill:
  installed with `npx skills add ocelhq/ocel` or `ocel skill install`, and embedded in the
  `ocel` binary. The repo's own maintainer skills stay in `.claude/skills/`, marked internal.
- **`experiments/`** — runnable comparisons behind a design decision, one directory per question.
  Nothing in the repo imports them, CI doesn't run them, and each brings its own modules and
  lockfiles.
- **`docs/agents/`** — configuration the agent skills read. Not product documentation;
  nothing that explains the code belongs here.
- **`.github/`** — CI. **`.changes/`** — the release mechanism; the workflow runs the
  version bump, never you.

## Agent skills

### Issue tracker: GitHub

Issues and specs live as GitHub issues on this repo; drive them with `gh`. When a
skill says "publish to the issue tracker" or "fetch the relevant ticket", that means
a GitHub issue here.

### Pull requests as a triage surface

**PRs as a request surface: no.**

When `yes`, PRs run through the same labels and states as issues. "External" means
`authorAssociation` of `CONTRIBUTOR`, `FIRST_TIME_CONTRIBUTOR`, or `NONE`.

### Wayfinding operations

Used by `/wayfinder`. The **map** is one issue labelled `wayfinder:map` (Notes /
Decisions-so-far / Fog body) with tickets as GitHub **sub-issues**, labelled
`wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`). Where sub-issues
aren't enabled: task list in the map body + `Part of #<map>` atop the child.

- **Blocking**: native issue dependencies — `POST .../issues/<child>/dependencies/blocked_by`
  takes the blocker's **database id** (`--jq .id`), not the `#number` or `node_id`.
  `issue_dependencies_summary.blocked_by` counts open blockers only — the live gate.
  Fallback: a `Blocked by: #<n>` line atop the child. Unblocked = every blocker closed.
- **Frontier**: open, unassigned children with no open blocker; first in map order wins.
- **Claim**: assign `@me` — the session's first write.
- **Resolve**: comment the answer, close, append a context pointer (gist + link) to
  the map's Decisions-so-far.

### Triage labels

The skills speak in terms of five canonical triage roles. This file maps those roles to the actual label strings used in this repo's issue tracker.

| Label in mattpocock/skills | Label in our tracker | Meaning                                  |
| -------------------------- | -------------------- | ---------------------------------------- |
| `needs-triage`             | `needs-triage`       | Maintainer needs to evaluate this issue  |
| `needs-info`               | `needs-info`         | Waiting on reporter for more information |
| `ready-for-agent`          | `ready-for-agent`    | Fully specified, ready for an AFK agent  |
| `ready-for-human`          | `ready-for-human`    | Requires human implementation            |
| `wontfix`                  | `wontfix`            | Will not be actioned                     |

When a skill mentions a role (e.g. "apply the AFK-ready triage label"), use the corresponding label string from this table.

Edit the right-hand column to match whatever vocabulary you actually use.
