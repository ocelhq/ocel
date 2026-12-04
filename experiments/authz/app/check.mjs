import { writeFileSync } from "node:fs";

const base = process.env.URL ?? "http://127.0.0.1:55400";

async function call(who, method, path, body, only) {
  const response = await fetch(base + path, {
    method,
    headers: {
      "content-type": "application/json",
      "x-user": who,
      ...(only ? { "x-only": only.join(",") } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await response.text();
  return { status: response.status, body: text ? JSON.parse(text) : undefined };
}

const problems = [];
let checks = 0;
function expect(what, actual, wanted) {
  checks++;
  if (JSON.stringify(actual) !== JSON.stringify(wanted)) {
    problems.push(`${what}: wanted ${JSON.stringify(wanted)}, got ${JSON.stringify(actual)}`);
  }
}

const status = async (wanted, who, method, path, body, only) => {
  const answer = await call(who, method, path, body, only);
  expect(`${who} ${method} ${path}`, answer.status, wanted);
  if (answer.status === 500) problems.push(`  ${JSON.stringify(answer.body)}`);
};
const sees = async (who, wanted) => {
  const { body } = await call(who, "GET", "/docs");
  expect(`${who} lists`, body?.map?.((doc) => doc.id) ?? body, wanted);
};
const buttons = async (who, doc, wanted) => {
  const { body } = await call(who, "GET", `/docs/${doc}`);
  expect(`${who} can on ${doc}`, body?.can ?? body, wanted);
};
const people = async (doc, wanted) => {
  const { body } = await call("ann", "GET", `/docs/${doc}/people`);
  expect(`who sees ${doc}`, body, wanted);
};
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

const rules = {
  "Company wall": async () => {
    await status(404, "gus", "GET", "/docs/welcome");
    await status(404, "gus", "PATCH", "/docs/welcome", { title: "Ha" });
    await status(404, "ann", "GET", "/docs/takeover");
    await status(404, "gus", "POST", "/docs", { id: "x", folder: "handbook", title: "x" });
    await status(404, "gus", "POST", "/people/ben/roles", { role: "any" });
  },
  "Company roles": async () => {
    await status(200, "ann", "PATCH", "/docs/roadmap", { title: "Roadmap" });
    await status(404, "dan", "GET", "/docs/roadmap");
    await status(403, "ben", "POST", "/roles", { id: "boss", actions: ["delete"] });
    await status(200, "ann", "DELETE", "/docs/roadmap");
  },
  "Authors own their docs": async () => {
    await status(200, "dan", "GET", "/docs/ideas");
    await status(200, "dan", "PATCH", "/docs/ideas", { title: "Better ideas" });
    await status(200, "dan", "POST", "/docs/ideas/shares", { who: "person:eve", role: "viewer" });
    await status(200, "dan", "DELETE", "/docs/ideas");
    await status(200, "ben", "POST", "/docs", { id: "new", folder: "specs", title: "New" });
    await status(200, "ben", "PATCH", "/docs/new", { title: "Newer" });
    await status(404, "cat", "POST", "/docs", { id: "x", folder: "handbook", title: "x" });
  },
  "Published docs": async () => {
    await status(200, "dan", "GET", "/docs/welcome");
    await status(403, "dan", "PATCH", "/docs/welcome", { title: "Ha" });
    await status(404, "eve", "GET", "/docs/welcome");
    await status(404, "dan", "GET", "/docs/salaries");
    await status(200, "ann", "POST", "/docs/ideas/publish");
    await status(200, "cat", "GET", "/docs/ideas");
  },
  "Sharing with a person": async () => {
    await status(404, "eve", "GET", "/docs/roadmap");
    await status(200, "ben", "POST", "/docs/roadmap/shares", { who: "person:eve", role: "viewer" });
    await status(200, "eve", "GET", "/docs/roadmap");
    await status(403, "eve", "PATCH", "/docs/roadmap", { title: "Ha" });
    await status(403, "eve", "POST", "/docs/roadmap/shares", { who: "person:dan", role: "viewer" });
    await status(200, "ben", "POST", "/docs/roadmap/shares", { who: "person:eve", role: "editor" });
    await status(200, "eve", "PATCH", "/docs/roadmap", { title: "By Eve" });
    await status(200, "ben", "DELETE", "/docs/roadmap/shares/person:eve");
    await status(404, "eve", "GET", "/docs/roadmap");
    await status(200, "ben", "POST", "/docs/ideas/shares", { who: "person:dan", role: "editor" });
    await status(200, "ben", "DELETE", "/docs/ideas/shares/person:dan");
    await status(200, "dan", "PATCH", "/docs/ideas", { title: "Still mine" });
    const doc = { id: "again", folder: "specs", title: "Again" };
    await status(200, "ben", "POST", "/docs", doc);
    await status(200, "ben", "POST", "/docs/again/shares", { who: "person:eve", role: "viewer" });
    await status(200, "ben", "DELETE", "/docs/again");
    await status(200, "ben", "POST", "/docs", doc);
    await status(404, "eve", "GET", "/docs/again");
  },
  "Sharing with a team": async () => {
    await status(200, "ann", "POST", "/docs/salaries/shares", {
      who: "team:design",
      role: "editor",
    });
    await status(200, "cat", "PATCH", "/docs/salaries", { title: "Pay" });
    await status(404, "dan", "GET", "/docs/salaries");
    await status(200, "ann", "POST", "/teams/design/members", { person: "dan" });
    await status(200, "dan", "GET", "/docs/salaries");
    await status(200, "ann", "DELETE", "/teams/design/members/cat");
    await status(404, "cat", "GET", "/docs/salaries");
  },
  "Folders in folders": async () => {
    await status(200, "cat", "GET", "/docs/roadmap");
    await status(403, "cat", "PATCH", "/docs/roadmap", { title: "Ha" });
    await status(200, "ben", "PATCH", "/docs/ideas", { title: "In Ben's folder" });
    await status(200, "ben", "POST", "/folders/product/shares", {
      who: "person:eve",
      role: "editor",
    });
    await status(200, "eve", "PATCH", "/docs/roadmap", { title: "Three folders down" });
    await status(200, "eve", "POST", "/docs", { id: "deep", folder: "specs-2027", title: "Deep" });
    await status(200, "cat", "GET", "/docs/deep");
    await status(403, "cat", "POST", "/docs", { id: "x", folder: "specs-2027", title: "x" });
    await status(200, "ben", "DELETE", "/folders/product/shares/team:design");
    await status(404, "cat", "GET", "/docs/roadmap");
  },
  "Comments follow their doc": async () => {
    await status(200, "cat", "POST", "/docs/roadmap/comments", { id: "c2", body: "When?" });
    await status(404, "dan", "POST", "/docs/roadmap/comments", { id: "c3", body: "x" });
    await status(404, "dan", "DELETE", "/comments/c2");
    await status(200, "ben", "DELETE", "/comments/c2");
    await status(403, "cat", "DELETE", "/comments/c1");
    await status(200, "dan", "DELETE", "/comments/c1");
  },
  "Roles customers make": async () => {
    await status(404, "dan", "GET", "/docs/roadmap");
    await status(200, "ann", "POST", "/roles", { id: "publisher", actions: ["view", "publish"] });
    await status(200, "ann", "POST", "/people/dan/roles", { role: "publisher" });
    await status(403, "dan", "PATCH", "/docs/roadmap", { title: "Ha" });
    await status(200, "dan", "POST", "/docs/roadmap/publish");
    await status(404, "dan", "GET", "/docs/takeover");
    await status(200, "ann", "DELETE", "/people/dan/roles/publisher");
    await status(403, "dan", "POST", "/docs/welcome/publish");
    await status(404, "dan", "GET", "/docs/salaries");
  },
  "Nobody publishes their own doc": async () => {
    await status(403, "ann", "POST", "/docs/salaries/publish");
    await status(403, "dan", "POST", "/docs/ideas/publish");
    await status(200, "ann", "POST", "/roles", { id: "publisher", actions: ["view", "publish"] });
    await status(200, "ann", "POST", "/people/dan/roles", { role: "publisher" });
    await status(403, "dan", "POST", "/docs/ideas/publish");
    await status(200, "dan", "POST", "/docs/salaries/publish");
  },
  "Locked docs": async () => {
    await status(403, "ben", "POST", "/docs/roadmap/lock", { locked: true });
    await status(200, "ann", "POST", "/docs/roadmap/lock", { locked: true });
    await status(403, "ben", "PATCH", "/docs/roadmap", { title: "Ha" });
    await status(403, "ann", "DELETE", "/docs/roadmap");
    await status(200, "ben", "GET", "/docs/roadmap");
    await status(200, "ann", "POST", "/docs/roadmap/lock", { locked: false });
    await status(200, "ben", "PATCH", "/docs/roadmap", { title: "Open again" });
  },
  "Access that ends by itself": async () => {
    const until = new Date(Date.now() + 2500).toISOString();
    const share = { who: "person:eve", role: "viewer", until };
    await status(200, "ben", "POST", "/docs/roadmap/shares", share);
    await status(200, "ben", "POST", "/folders/product/shares", {
      who: "person:dan",
      role: "editor",
      until,
    });
    await status(200, "eve", "GET", "/docs/roadmap");
    await status(200, "dan", "PATCH", "/docs/roadmap", { title: "For now" });
    await sleep(3500);
    await status(404, "eve", "GET", "/docs/roadmap");
    await status(404, "dan", "GET", "/docs/roadmap");
    await sees("eve", []);
  },
  "An agent does less than its person": async () => {
    await status(200, "ben", "GET", "/docs/roadmap", undefined, ["view"]);
    await status(403, "ben", "PATCH", "/docs/roadmap", { title: "Ha" }, ["view"]);
    await status(404, "ben", "GET", "/docs/salaries", undefined, ["view"]);
    await status(403, "ann", "POST", "/roles", { id: "x", actions: ["view"] }, ["view", "edit"]);
    await status(200, "ben", "PATCH", "/docs/roadmap", { title: "By agent" }, ["view", "edit"]);
  },
  Lists: async () => {
    await sees("ann", ["ideas", "roadmap", "salaries", "welcome"]);
    await sees("ben", ["ideas", "roadmap", "welcome"]);
    await sees("cat", ["ideas", "roadmap", "welcome"]);
    await sees("dan", ["ideas", "welcome"]);
    await sees("eve", []);
    await sees("gus", ["takeover"]);
    await status(200, "ann", "POST", "/docs/salaries/shares", {
      who: "person:eve",
      role: "viewer",
    });
    await sees("eve", ["salaries"]);
  },
  "Who can see this doc": async () => {
    await people("roadmap", ["ann", "ben", "cat"]);
    await people("welcome", ["ann", "ben", "cat", "dan"]);
    await people("salaries", ["ann"]);
    await status(200, "ann", "POST", "/docs/salaries/shares", {
      who: "person:eve",
      role: "viewer",
    });
    await people("salaries", ["ann", "eve"]);
  },
  "Which buttons to show": async () => {
    await buttons("ann", "roadmap", ["view", "edit", "delete", "publish", "share", "lock"]);
    await buttons("ann", "salaries", ["view", "edit", "delete", "share", "lock"]);
    await buttons("ben", "roadmap", ["view", "edit", "delete", "share"]);
    await buttons("ben", "ideas", ["view", "edit", "share"]);
    await buttons("cat", "roadmap", ["view"]);
    await status(200, "ann", "POST", "/docs/roadmap/lock", { locked: true });
    await buttons("ann", "roadmap", ["view", "publish", "share", "lock"]);
  },
};

const results = {};
for (const [name, run] of Object.entries(rules)) {
  if (process.env.ONLY && !name.includes(process.env.ONLY)) continue;
  const reset = await call("", "POST", "/reset");
  if (reset.status !== 200) throw new Error(`reset failed: ${JSON.stringify(reset.body)}`);
  const before = problems.length;
  await run();
  results[name] = problems.length === before;
  console.log(`${results[name] ? "pass" : "FAIL"}  ${name}`);
  for (const problem of problems.slice(before)) console.log(`      ${problem}`);
}

const passed = Object.values(results).filter(Boolean).length;
console.log(`${passed} of ${Object.keys(results).length} rules, ${checks} checks`);
if (process.env.OUT) writeFileSync(process.env.OUT, JSON.stringify(results));
process.exit(problems.length ? 1 : 0);
