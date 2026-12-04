# One app, every authorization tool

The same small app, with its access rules written once per tool, in each language Ocel supports.
Every version answers the same HTTP requests and passes the same 116 checks, so all that differs is
how the tool makes you say it.

## The app

Docs is a tiny Google Drive. Acme has Ann (admin), Ben, Cat and Dan (members) and Eve (guest). Cat
is on the design team. Gus runs Globex, another company.

```
handbook/            Ann's
  welcome            by Ann, published
  salaries           by Ann, draft
product/             Ben's, shared with the design team as viewer
  specs/
    ideas            by Dan, draft
    specs-2027/
      roadmap        by Ben, draft
```

The rules go from easy to hard. `app/check.mjs` has a check for each, under the same name.

| Rule | What it means |
|---|---|
| Company wall | Nobody in Globex can do anything in Acme. |
| Company roles | An admin can do everything. A guest sees only what they were given. |
| Authors own their docs | Dan can view, edit, delete and share `ideas`. |
| Published docs | Every member can view `welcome`. Guests can't. |
| Sharing with a person | Ann makes Eve an editor of one doc. |
| Sharing with a team | Everyone on the team gets it, and loses it when they leave. |
| Folders in folders | Cat can open `roadmap`, because her team has `product`, two folders above it. |
| Comments follow their doc | You can delete your own comment, or any comment on a doc you can edit. |
| Roles customers make | Ann makes a "publisher" role while the app runs, and picks what it can do. |
| Nobody publishes their own doc | Not even an admin. |
| Locked docs | Nobody can edit or delete one. Not even an admin. |
| Access that ends by itself | A share with an end date stops working then, with nobody deleting it. |
| An agent does less than its person | Ben's agent may only view, so it can't edit what Ben can. |
| Lists | `GET /docs` returns exactly the docs you can view. |
| Who can see this doc | The list in a share dialog. |
| Which buttons to show | Each doc comes back with what you can do to it. |

## Run it

```sh
docker compose -p authz-experiments up -d     # Postgres and every tool that is a server
(cd typescript && npm ci)

./run.sh typescript spicedb                   # one tool in one language
./all.sh                                      # everything, one line each
./all.sh go                                   # one language

docker compose -p authz-experiments down
```

Python needs uv. Rust needs mise, which gets it `protoc`.

## Where to look

Each tool's policy is in `policies/<tool>/` and every language shares it. All the code that uses the
tool is in one file. The server and the database code are the same for every tool.

| | Policy | TypeScript | Python | Go | Rust |
|---|---|---|---|---|---|
| No tool, just `if` | | [plain](typescript/tools/plain.ts) | [plain](python/tools/plain.py) | [plain](go/tools/plain/plain.go) | [plain](rust/src/tools/plain.rs) |
| Postgres row-level security | [sql](policies/postgres/rls.sql) | [rls](typescript/tools/rls.ts) | same SQL | same SQL | same SQL |
| CASL | in the code | [casl](typescript/tools/casl.ts) | none | none | none |
| Casbin | [conf](policies/casbin/model.conf) | [casbin](typescript/tools/casbin.ts) | [casbin](python/tools/casbin.py) | [casbin](go/tools/casbin/casbin.go) | [casbin](rust/src/tools/casbin.rs) |
| Cerbos | [yaml](policies/cerbos/doc.yaml) | [cerbos](typescript/tools/cerbos.ts) | [cerbos](python/tools/cerbos.py) | [cerbos](go/tools/cerbos/cerbos.go) | [cerbos](rust/src/tools/cerbos.rs) |
| OPA | [rego](policies/opa/app.rego) | [opa](typescript/tools/opa.ts) | [opa](python/tools/opa.py) | [opa](go/tools/opa/opa.go) | [opa](rust/src/tools/opa.rs) (regorus) |
| Cedar | [cedar](policies/cedar/policies.cedar) | [cedar](typescript/tools/cedar.ts) | [cedar](python/tools/cedar.py) | [cedar](go/tools/cedar/cedar.go) | [cedar](rust/src/tools/cedar.rs) |
| SpiceDB (AuthZed) | [zed](policies/spicedb/schema.zed) | [spicedb](typescript/tools/spicedb.ts) | [spicedb](python/tools/spicedb.py) | [spicedb](go/tools/spicedb/spicedb.go) | [spicedb](rust/src/tools/spicedb.rs) (community) |
| OpenFGA | [fga](policies/openfga/model.fga) | [openfga](typescript/tools/openfga.ts) | [openfga](python/tools/openfga.py) | [openfga](go/tools/openfga/openfga.go) | [openfga](rust/src/tools/openfga.rs) (community) |
| Permify | [perm](policies/permify/schema.perm) | [permify](typescript/tools/permify.ts) | [permify](python/tools/permify.py) | [permify](go/tools/permify/permify.go) | none |
| Oso Cloud | [polar](policies/oso/policy.polar) | [oso](typescript/tools/oso.ts) | [oso](python/tools/oso.py) | [oso](go/tools/oso/oso.go) | [oso](rust/src/tools/oso.rs) |

Good first reads, in this order: `plain.ts`, `casl.ts`, `schema.zed` with `spicedb.ts`, then `cerbos/doc.yaml`.

## One rule, side by side

"Only an editor can edit, and nobody can while it's locked."

Plain code:

```ts
if (doc.locked && (action === "edit" || action === "delete")) return false;
```

CASL:

```ts
can(["view", "edit"], "doc", { folderId: { $in: me.editsFolders } });
can(["view", "edit"], "doc", { id: { $in: me.editsDocs } });
cannot(["edit", "delete"], "doc", { locked: true });
```

SpiceDB, OpenFGA and Permify:

```
permission edit = (owned + editor + folder->add + company->can_edit) - locked
define edit: (owned or editor or add from folder or can_edit from company) but not locked
permission edit = edits not locked
```

Oso:

```
has_permission(person: Person, "edit", doc: Doc) if
  has_role(person, "editor", doc) and
  not is_locked(doc);
```

Cedar:

```
forbid (principal, action in [Action::"edit", Action::"delete"], resource is Doc)
when { resource.locked };
```

OPA:

```
denied contains action if {
	input.docs.locked
	some action in ["edit", "delete"]
}
```

Cerbos:

```yaml
- actions: [edit, delete]
  effect: EFFECT_DENY
  roles: ["*"]
  condition:
    match:
      expr: R.attr.locked
```

Casbin has no rule for this. Locking a doc writes two deny rows, and unlocking it deletes them:

```
p, everyone:acme, doc:roadmap, edit, locked, , deny
p, everyone:acme, doc:roadmap, delete, locked, , deny
```

## What each tool does for you

"Tool" means the tool answers it. "App" means this app had to write it.

CASL, Casbin and Cedar are libraries inside the app. SpiceDB, OpenFGA, Permify, Cerbos and Oso are
servers it calls. OPA is a server for TypeScript and Python, and a library in Go and Rust.

| | Its data | Folders in folders | Shares that end | What an agent may do | List what I can see | Who can see this |
|---|---|---|---|---|---|---|
| Plain code | your tables | app, in SQL | app, in SQL | app | app, the rule again in SQL | app, one check per person |
| Postgres RLS | your tables | policy, in SQL | policy, in SQL | policy, app for the buttons | tool, no `where` needed | policy, one query |
| CASL | you load it | app, in SQL | app, in SQL | tool | `where`, you write the converter | app, one check per person |
| Casbin | copy, in memory | tool | app function | app | app, one check per doc | app, one check per person |
| Cerbos | you load it | app, in SQL | app, in SQL | app | `where`, through an adapter | app, one check per person |
| OPA | you load it | app, in SQL | app, in SQL | tool | `where`, tool writes it | app, one check per person |
| Cedar | you load it | tool, if you load the tree | app, in SQL | tool | app, one check per doc | app, one check per person |
| SpiceDB | copy, on its server | tool | tool | app | tool | tool |
| OpenFGA | copy, on its server | tool | tool, you send the time | app | tool | tool |
| Permify | copy, on its server | tool | workaround, you send the time | app | tool | tool |
| Oso Cloud | copy, hosted | tool | tool | app | tool | tool |

Two exceptions by language. Cerbos has adapters for Drizzle and SQLAlchemy and none I found for Go or
Rust, so those versions turn its conditions into SQL by hand. Rust's OPA is regorus, which can't
write SQL, so it checks each doc.

### Lines of code

Without blank lines and comments. The policy is shared, so a version's total is its policy plus one language.

| | Policy | TypeScript | Python | Go | Rust |
|---|---|---|---|---|---|
| Plain code | 0 | 100 | 84 | 114 | 100 |
| Postgres RLS | 82 | 48 | | | |
| CASL | 0 | 112 | | | |
| Casbin | 11 | 116 | 90 | 164 | 156 |
| Cerbos | 155 | 70 | 73 | 183 | 153 |
| OPA | 106 | 63 | 65 | 107 | 64 |
| Cedar | 95 | 166 | 120 | 200 | 180 |
| SpiceDB | 51 | 167 | 150 | 208 | 240 |
| OpenFGA | 54 | 134 | 112 | 188 | 206 |
| Permify | 63 | 204 | 168 | 223 | |
| Oso Cloud | 85 | 122 | 93 | 135 | 129 |

Plain code is the shortest of them all. What it costs is the view rule written twice, once as code and
once as SQL, with nothing to tell you when they stop agreeing. It also leans on one recursive query,
`facts` in each language's store, which CASL, Cerbos and OPA need too and which isn't counted here.

### A misspelled action

I asked each tool whether Ben can `"veiw"` a doc he can view.

| | Answer |
|---|---|
| CASL, Casbin, Cerbos, OPA, Oso, RLS | "No", with no error |
| Cedar, SpiceDB, OpenFGA, Permify | An error, when the line runs |

CASL's types can refuse it at compile time, if you write the list of actions as a type yourself. In
the other clients an action is a string, and the `Action` type in `typescript/authz.ts` and
`python/authz.py` is this app's own.

## What stood out

**The policy is the small part.** SpiceDB's whole model is 51 lines. Turning rows into its
relationships, and sending the right ones on every change, is most of the 167 lines beside it. The
tools that keep a copy all need this, and it is close to the same function in each file (`tuplesOf`, `factsOf`).

**A copy can be wrong.** The app writes to Postgres, then to the tool. If it stops between the two,
someone keeps access they lost. Nothing here handles that, and a real app needs an outbox or a sync job.

**Without a copy, you load everything first.** Before Cerbos, OPA or CASL can answer, the app works out
this person's teams, folders and shares, every request. The hard rules (folders in folders, teams, end
dates) end up in that SQL and not in the policy.

**Lists split the field.** A check is easy everywhere. "Show me my docs" is either the tool's own
question, a `where` clause, or a loop over every doc in the company.

**Roles customers make have no natural place.** The app stores them in its own tables, then each tool
needs a trick: `can_view` to `can_lock` on the company (SpiceDB, OpenFGA, Permify), a rule per action
(Cerbos), a template per action (Cedar). Oso is the cleanest, with a fact per action the role allows.

**Agents aren't a concept anywhere.** CASL, OPA and Cedar can hold "this agent may only view" in the
policy, and RLS can for reads and writes. With the rest the app has to remember to check it, and
forgetting lets the agent do everything its person can.

**The same tool is different in each language.** See the next section.

## What went wrong along the way

- **CASL.** `manage` is reserved and means every action. Denying it denied everything until I renamed it.
- **Casbin.** Every rule sits in this process's memory. With two copies of the app running, each needs telling about the other's changes.
- **Cerbos.** A rule can't see which action was asked for, and one policy can't ask another, so the comment policy repeats who can edit a doc. The Rust client needs `protoc` to build and answers one question at a time, because it can't be cloned.
- **OPA.** A missing field is neither true nor false, so `not action in input.only` needs a guard or it misbehaves when there is no agent. Its SQL names the table after the policy's field, so the doc is called `docs` in the policy.
- **Cedar.** A policy that fails is skipped, and skipping a `forbid` lets people in. Check the errors as well as the answer. The Go version has no templates, so `cedar.go` builds those policies in code.
- **SpiceDB.** Its default is to answer from data a few seconds old, so someone you just removed can still get in. Every question here asks for the latest. The Node client crashes the process when a local address doesn't start with `localhost:`.
- **OpenFGA.** Changing a share's end date takes a delete and a write in two requests, so there is a moment without access. "What can I see" stops at 1,000 docs by default. Python and Rust can't read the `.fga` file and use a generated `model.json`.
- **Permify.** A relationship can't end, so a share with an end date becomes a thing of its own with a rule on it. Its Python client pins an old `urllib3` and can't be installed next to OPA's. Its Go client can't share a program with SpiceDB's without a protobuf setting (see `run.sh`).
- **Oso.** The short form has no `not`, so any rule with an exception is written out in full. The local server needs no account, but the product is hosted.
- **RLS.** Postgres knows select, insert, update and delete. Publish, share and lock aren't any of those, so the app calls the function behind the policies itself.

## Left out

Permit.io needs an account. Django's guardian, Ent's privacy layer and better-auth's access control
each belong to one framework. Permify has an HTTP API that Rust could call without a client.
