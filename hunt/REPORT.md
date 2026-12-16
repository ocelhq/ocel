# Ocel v0.0.7 bug hunt: real-world apps on Linux, macOS and Windows

2026-12-16. Branch `hunt/real-world-apps` on ocelhq/ocel (temporary, not for merging).

## Summary

I deployed 23 public GitHub apps, plus 13 variants of them, with the released Ocel v0.0.7. Each one ran on Linux, macOS and Windows runners against the e2e AWS account. That came to about 150 deploys over 8 workflow runs. Each app was installed the way its own users would install it, then deployed with `ocel deploy`. The harness probed real routes and uploaded `.ocel/runs`, the output file list, and the function's logs.

Out of the box, 6 of the 23 apps deployed and served requests on Linux. Four of those were small Hono apps or Turborepo templates. The bigger ones mostly failed for one of four reasons. I'd fix these before testing more frameworks:

1. **Native binaries break off Linux.** On macOS and Windows, Ocel ships packages like libsql without any Linux arm64 binary, and `fsevents` blocks every Mac deploy that pulls in chokidar. bcrypt 6, which ships a Linux arm64 build inside the package, is refused on every OS.
2. **ESM-only packages crash on Lambda.** Lambda's Node 24 refuses `require()` of an ES module, even though Node 24 on a laptop allows it. Five apps hit this, including every Fastify app that serves static files (through `@fastify/static`). Ocel causes one of the cases itself: it compiles TypeScript to CommonJS when `package.json` has no `"type": "module"`. That breaks the official create-hono Bun template. Setting `NODE_OPTIONS` doesn't help.
3. **Monorepos only half work.** Ocel builds only the app's own package. Workspace packages with their own build step ship missing. An unresolved import is dropped without a word, the same root cause as your `@react-email/components` failure. A root `.env` never reaches the function. Nest CLI monorepos and Nx apps aren't detected.
4. **Fastify's official layout isn't supported.** Apps scaffolded with `npm init fastify` (fastify-cli) aren't detected. When Ocel does detect one, it picks the plugin file as the entrypoint and crashes.

Windows held up better than I expected. Every failure on Windows also happened on Linux or macOS, except one where my own `prebuild` workaround recursed under turbo, which isn't Ocel's bug. Paths with spaces worked on all three OSes.

## What I ran

| App | Framework | Why it's interesting |
|---|---|---|
| notiz-dev/nestjs-prisma-starter | NestJS 10 | Prisma 5 engines, bcrypt 5, GraphQL |
| brocoders/nestjs-boilerplate | NestJS 11 | TypeORM, i18n files, local uploads |
| mikemajesty/nestjs-monorepo | NestJS | Nest CLI monorepo mode, webpack |
| gothinkster/node-express-realworld-example-app | Express 4 | Nx workspace, Prisma 4 |
| sahat/hackathon-starter | Express 5 | Pug views, `public/`, 35k stars |
| hagopj13/node-express-boilerplate | Express 4 | Yarn 1, Mongo at boot, pm2 start |
| vercel/turborepo examples/kitchen-sink apps/api | Express 5 | pnpm workspace package with its own build |
| vercel/turborepo examples/basic apps/web | Next 16.3 | pnpm and Turborepo, internal UI package |
| fastify/demo | Fastify 5 | Official demo: autoload, ESM, MySQL |
| riccardoperra/codeimage apps/api | Fastify 5 | pnpm 12 monorepo, fastify-cli, Prisma 7 |
| hexlet-boilerplates/fastify-nodejs-application | Fastify 5 | fastify-cli, views, PGlite |
| delvedor/fastify-example | Fastify 5 | fastify-cli, autoload, worker threads |
| javieraviles/node-typescript-koa-rest | Koa 2 | TypeORM, decorators |
| w3cj/hono-open-api-starter | Hono 4 | libsql native module, pino |
| honojs/examples basic and bun | Hono 4 | Workers-style and Bun-style apps |
| honojs/starter templates bun, nodejs, aws-lambda | Hono 5 | Official create-hono scaffolds |
| t3-oss/create-t3-turbo apps/nextjs | Next 16.0 | pnpm catalogs, root `.env`, t3-env |
| nextjs/saas-starter | Next 15.6 | Popular starter |
| leerob/next-self-host | Next 16.1 | Bun lockfile, standalone output |
| vercel/chatbot | Next 16.2 | 21k stars, proxy.ts, auth, AI SDK |

Ocel was installed with curl on Linux, Homebrew on macOS and npm on Windows. All three install paths worked.

## Results

Latest result for each case. "deployed (5xx)" means Ocel reported success but a probed route failed.

| Case | Linux | macOS | Windows | Cause |
|---|---|---|---|---|
| next-chatbot | deployed | deployed | deployed | |
| turbo-basic-web | deployed | deployed | deployed, first request 503 | CloudFront race, B9 |
| turbo-basic-web, path with a space | deployed | deployed | deployed | |
| hono-starter-node | deployed | deployed | deployed | |
| hono-starter-node, path with a space | deployed | deployed | deployed | |
| hono-starter-lambda | deployed | deployed | deployed | |
| hono-workers-basic | deployed | deployed | deployed | |
| hono-openapi | deployed | crash | crash | B1 |
| hono-starter-bun | crash | crash | crash | B4 |
| hono-bun (examples) | not detected | not detected | not detected | expected, odd file names |
| turbo-kitchen-sink-api | crash | crash | crash | B5 |
| same, with `prebuild` building workspace deps | deployed | deployed | build failed | my workaround recursed |
| next-t3-turbo | refused, Next 16.0 | refused | refused | version floor |
| next-t3-turbo on Next 16.5 | deployed (5xx) | deployed (5xx) | deployed (5xx) | B6 |
| next-saas-starter | refused, Next 15.6 | refused | refused | version floor |
| next-self-host | refused, Next 16.1 | refused | refused | version floor |
| fastify-demo | empty env value | empty env value | empty env value | B7 |
| fastify-demo, empty values dropped | crash | crash | crash | B3 |
| fastify-codeimage-api | crash | crash | crash | B8 |
| same, with `entrypoint: src/server.ts` | app's env check | app's env check | app's env check | app config |
| fastify-cli-hexlet, fastify-cli-delvedor | not detected | not detected | not detected | B8 |
| fastify-cli-hexlet with `framework: fastify` | crash | | | B3 |
| express-hackathon | crash | crash | crash | B3 |
| express-realworld-nx | not detected | not detected | not detected | B10 |
| express-boilerplate-yarn | no listen in 10 s | no listen in 10 s | no listen in 10 s | Mongo at boot |
| koa-ts-rest | no listen in 10 s | no listen in 10 s | no listen in 10 s | Postgres at boot |
| nest-prisma | refused, Prisma engine | refused | refused | B2 |
| nest-prisma with `binaryTargets` | refused, bcrypt 5 | refused | refused | B2 |
| same, on bcrypt 6 | refused, bcrypt 6 | refused | refused | B2 |
| nest-brocoders | crash, `mkdir ./files` | refused, fsevents | crash | B1, P3 |
| nest-cli-monorepo (root and app dir) | not detected | not detected | not detected | B10 |

## Bugs to fix

Numbered for reference, ordered by how many real apps each one blocks.

### B1. Native binaries go missing when building on macOS or Windows (P0)

- **libsql.** hono-open-api-starter uses `@libsql/client`. On Linux, Ocel runs `npm pack @libsql/linux-arm64-gnu` and the app works. On macOS and Windows it ships `libsql` with no `.node` file at all. The release passes the health check and then crashes with `Cannot find module '@libsql/linux-arm64-gnu'`. The bundle is 2.9 MB on macOS and Windows against 11.2 MB on Linux.
- **The cause.** `swapForLinuxArm64` only starts when the trace contains a `.node` file for the build machine. nft resolves libsql's platform `require` to nothing on macOS and Windows, so nothing triggers. The swap should start from the traced packages' `optionalDependencies` (libsql, sharp's `@img/*`, `@node-rs/*`, `@next/safe-image-optimization-*`), not from the `.node` files nft happens to find.
- **fsevents.** fsevents is a macOS-only optional dependency of chokidar. nestjs-i18n pulls it in for brocoders, and so do many other packages. Ocel refuses it with "fsevents can't run on linux arm64". On Linux the deploy goes through. Every Mac user whose app loads chokidar is blocked. A package whose `package.json` has `"os": ["darwin"]` should be dropped with a debug note, never refused.
- **Next.js 16.5's image optimizer.** Next 16.5 depends on `@next/safe-image-optimization`. It ships a worker executable per platform, not a `.node` file, so Ocel never looks at it. Each bundle ships the build machine's binary: linux-x64 gnu and musl on Linux, darwin-arm64 on macOS, win32-x64 on Windows. None ships linux-arm64. I didn't get a working image probe to confirm what fails at runtime, because chatbot's image config refused my URL and the 16.5 bump broke its build. So treat this one as likely, not proven. It also adds about 7.8 MB of dead weight to every Next 16.5 bundle.

### B2. Native module refusals are hard to act on (P0 for bcrypt, P1 for the rest)

- **bcrypt 6 is refused on every OS.** bcrypt 6 is published with prebuilt binaries for all platforms in `node_modules/bcrypt/prebuilds/linux-arm64/bcrypt.glibc.node`. nft traces only the host's prebuild, and Ocel refuses it. The hint says to "use a version that ships prebuilt binaries", which bcrypt 6 already does. Packages built with `prebuildify`/`node-gyp-build` need their `prebuilds/linux-arm64*` folder included. That covers bcrypt 6, argon2, sodium-native, bufferutil, utf-8-validate and cpu-features. The research agent found bcrypt in about 43% of NestJS `package.json` files on GitHub.
- **Ocel reports one problem per deploy.** nest-prisma failed on the Prisma engine, then on bcrypt. List all the incompatible packages at once.
- **The hints are generic.** Prisma 5 and 6 need `binaryTargets = ["native", "linux-arm64-openssl-3.0.x"]`. bcrypt 5 needs bcrypt 6 or bcryptjs. "Was compiled on this machine" is wrong for both. Prisma downloaded its engine, and bcrypt 5 downloaded a prebuilt binary. Prisma 5 and 6 still account for about 51% of `@prisma/client` downloads.

### B3. ESM-only packages crash on Lambda (P0)

Lambda's Node 24 runtime (24.24.0) turns off `require()` of ES modules. Node 24 on a laptop has it on. Ocel sets no flags, so the runtime is doing this. Apps work locally and crash on deploy. Hits so far:

- Your BHQ app with `jose` 6.
- hackathon-starter: `qr`.
- fastify/demo: `content-disposition`, whose current release is ESM-only, required by `@fastify/static`.
- hexlet fastify-cli app: the same `@fastify/static` chain.
- create-hono `bun` template, through B4.

`@fastify/static` is one of the most-used Fastify plugins, so this blocks a large share of Fastify apps. `NODE_OPTIONS=--experimental-require-module` in `.env.production` does not help. I tested it on two apps and all six deploys still failed.

What I'd do:

1. **Catch it at build time.** After tracing, walk the CommonJS files. If any of them `require()`s a package that has `"type": "module"` and no `require` export condition, stop the deploy before creating anything. Name the importer, the package and a version that still supports `require()`. The trace already has everything needed.
2. **Raise it with AWS.** Find out whether Web Functions can run with require(esm) on, and whether Ocel could pass a runtime flag.
3. **Document it.** List it under limits with the usual fixes: pin an older major, or switch the app to ESM.

### B4. Ocel compiles TypeScript to CommonJS by default (P1)

When an entrypoint is TypeScript and `package.json` has no `"type": "module"`, `moduleFormat` picks CommonJS. esbuild then rewrites `import { Hono } from "hono"` to `require("hono")`. Hono 5 is ESM-only, so the official create-hono `bun` template crashes on all three OSes. Bun and tsx run that file as ESM. TypeScript written with `import`/`export` should compile to ESM unless the project says otherwise (`.cts`, or `"type": "commonjs"`). This is Ocel's own instance of B3, and the fix is small.

### B5. Unresolved imports are silently dropped (P0)

The kitchen-sink api imports `@repo/logger`, a workspace package that builds to `dist/` with bunchee. Ocel ran only the api's own `build` script, so `dist/` never existed. nft couldn't resolve the import. Ocel shipped 233 files without the logger, and the release crashed at startup. This is the same mechanism as your `@react-email/components` failure.

- Read nft's `warnings` in `packages/node-tracer`, and stop the deploy when a static import from the app's own code doesn't resolve. Imports from inside `node_modules` can stay warnings. In my earlier check of your fixed BHQ build, those were all optional.
- When a missing package is a workspace package with a `build` script and no output, say so. The fix is to build it first.
- Adding `"prebuild": "turbo run build --filter=api^..."` made the app deploy and serve on Linux and macOS. Ocel could do this itself: with `turbo.json` present, run `turbo run build --filter=<package>...`. Vercel does the same. At minimum, document the `prebuild` pattern.

### B6. A monorepo's root `.env` never reaches the function (P1)

create-t3-turbo keeps its variables in the root `.env`. The Next app's scripts load it with `dotenv -e ../../.env`. Ocel reads `.env` files only from the app's directory. On Next 16.5, the app built, deployed and returned 500 on every page on all three OSes. Ocel logged no `variables:` line, so it deployed with only `NODE_ENV`. The build passed only because t3-env skips validation when `CI` is set. On a laptop, the build would have validated against the root `.env` and runtime would still have failed.

Options: read `.env` files from the workspace root as well, with the app's own files winning. Or warn when the build script loads a `.env` outside the app directory, or when the app deploys with no variables while a root `.env` exists.

### B7. An empty value in `.env` crashes the deploy with "this is a bug in ocel" (P0, small fix)

fastify/demo's `.env.example` has lines like `FOO=`. Lambda Web Functions reject empty strings, so `CreateWebFunction` returns a raw `ValidationException`, after the build and after the role and log groups exist. Most `.env.example` files have empty lines like this. `compute.CheckVariables` should handle it before the build. Either drop the empty value with a warning, or refuse it and name the variable. Dropping changes what `process.env.FOO` returns (`undefined` instead of `""`), so I'd refuse and name it.

### B8. fastify-cli apps aren't supported (P1)

`npm init fastify` generates an `app.js` that exports a plugin, `export default async function (fastify, opts)`, plus a start script of `fastify start -l info app.js`. Ocel can't handle either part:

- The plugin file doesn't import `fastify`, and `fastify` isn't one of Ocel's known runners. hexlet and delvedor both fail with `framework_not_found`.
- codeimage's `app.ts` does import fastify. Ocel picks it over `server.ts` because candidates are tried as app, then index, then server. The launcher then calls the plugin as if it were the app and crashes with `fastify.register is not a function`. With `entrypoint: src/server.ts`, the app boots.
- With `framework: "fastify"` set, hexlet's app boots and then hits B3.

Fixes:

1. Treat `fastify start <file>` as a runner. Load the plugin into a Fastify instance the way fastify-cli does, including its `options` export.
2. When several candidates match, prefer the one no other candidate imports. Here, `server.ts` imports `app.ts`.
3. The `framework_not_found` hint should mention `entrypoint`, which is the setting that helps in both cases.

### B9. Next.js first request can get a CloudFront 503 (P2)

On one first deploy (turbo-basic-web on Windows), the first request a few seconds after Ocel printed the URL got CloudFront's "The CloudFront function associated with the CloudFront distribution is invalid or could not run". A second request seconds later returned 200. Ocel's "waiting for CloudFront" step finishes before the edge function is live everywhere. The OS isn't the cause, because the build is identical. Linux was lucky on timing. Either wait until the function answers through the distribution, or poll the URL before printing it.

### B10. Detection misses common layouts (P1 for Nest CLI and Nx)

- **Nx.** Nx Express and Node apps use `src/main.ts`, but Express and Node detection only looks at `app`, `index` and `server`. The Nx app's start script is `nx serve` and its build is `nx build`, with output in `dist/<project>/main.js`.
- **Nest CLI monorepo.** The root has no `src/main.ts`, and an app directory like `apps/cats-api` has no `@nestjs/core` in its own `package.json`. Ocel detects neither. About 7% of `nest-cli.json` files on GitHub set `"monorepo": true`. In those repos the apps have no `package.json` of their own.
- **The hint.** "set framework in ocel.json" doesn't help in either case. The user needs `entrypoint`, plus a build command Ocel doesn't have.

### B11. Tracing ships the whole app folder when a path is dynamic (P1, security)

fastify/demo has `path.join(import.meta.dirname, '../../..', config.UPLOAD_DIRNAME)`. nft can't resolve the variable part, so it includes the app root. That pulled in `.git/`, `.npmrc`, tests, `docker-compose.yml` and `eslint.config.js`, then traced eslint and typescript-eslint from devDependencies: 4,657 files and 31 MB. `.npmrc` often holds an npm auth token, and `.git` holds the history. The tracer ignore list covers only `.ocel`, `public` and `.env` files. Always exclude `.git`, `.npmrc`, `.yarnrc*` and other VCS and package-manager auth files. Consider warning when the trace includes the whole app root.

### Smaller issues

- **AWS's start hint contradicts Ocel's docs.** When an app doesn't listen, the output includes AWS's line "Your server must listen on the host and port from the AWS_LAMBDA_HTTP_ENDPOINT environment variable". Ocel's docs say any port works. Ocel's own line, "dist/server.js neither called listen() nor exported an app", is the useful one, so drop or rewrite the AWS text.
- **Stale start scripts are skipped silently.** When `start:prod` names a file the build didn't write (BHQ's `node dist/main`), Ocel moves on to its fallbacks without saying so. Say which script pointed where, and what the build actually wrote.
- **pnpm build approvals.** pnpm 11 stops in CI on packages whose install scripts it hasn't approved (`ERR_PNPM_IGNORED_BUILDS`). It's not Ocel's bug, but install scripts that didn't run (Prisma, esbuild, sharp) change what Ocel finds. Worth a line in the monorepo docs.

## Runtime limits worth documenting

These are platform limits. Ocel handled them correctly, but users will hit them, and the docs don't mention most of them.

- **Read-only filesystem.** brocoders crashed at boot on `mkdir './files'` because its default upload driver writes to the working directory. Only `/tmp` is writable. Ocel could add a hint when startup fails with EROFS, or ENOENT on mkdir under `/var/task`.
- **10 seconds to listen.** Two apps (Mongoose, TypeORM) connect to their database before calling `listen()`, so with no reachable database they never listen. That's correct behaviour, but the docs should say the app must listen within 10 seconds, and that databases need to be reachable from Lambda (public endpoint, or a VPC, which Ocel doesn't do yet).
- **`public/` is not deployed.** hackathon-starter serves its CSS and JS through `express.static('public')`. Ocel warns, so the app would render unstyled. Most Express apps I looked at do this.
- **No WebSockets, no background work.** Per the research, about 10% of Express and Nest apps use socket.io and 10 to 30% run in-process cron or queues. Web Functions strip the `Upgrade` header. A build-time warning when the trace contains socket.io, `ws` servers, `@nestjs/schedule`, `node-cron` or BullMQ workers would save people a confusing deploy.
- **Next.js version floor.** 3 of 5 popular Next apps I tried were below 16.2 (15.6 canary, 16.0, 16.1). Ocel refuses them early and clearly, which is the right behaviour. The research agent found 74% of weekly `next` downloads are already 16.2+, so the floor is fine. The README for each template is what lags.

## What worked well

- Clear, early refusals for old Next.js versions and missing frameworks.
- vercel/chatbot (Next 16.2, `proxy.ts`, auth redirects, 73 MB) deployed cleanly on all three OSes in about 3.5 minutes.
- Workers-style Hono apps (`export default app`) and AWS-Lambda-style Hono apps (`export const handler = handle(app)`) both ran unchanged. Ocel picked `src/app.ts` in the second, which happens to be right.
- Paths with spaces, pnpm junctions on Windows, Homebrew and npm installs all worked.
- Pug views reached through `path.join(__dirname, 'views')` were traced correctly.

## What the data says about the roadmap

The research agent's numbers are rough (GitHub code search, npm downloads, State of JS). Treat them as direction, not precision.

### Monorepo support is core, not a niche

- **Survey.** In State of JS 2025 (10,251 answers), 70% use some workspace tool: pnpm 38%, npm workspaces 21%, Turborepo 17%, Nx 16%.
- **GitHub.** About 20% of repos with a `pnpm-lock.yaml` also have a `pnpm-workspace.yaml`.
- **The hunt.** 7 of my 23 apps were workspaces, and only the simplest one deployed without changes.
- **Other tools.** OpenNext, SST and Amplify's issue trackers all list monorepo tracing and pnpm symlinks among their most common bug classes.

So I'd make "deploy one app from a monorepo correctly" the next milestone, ahead of new frameworks. That means building workspace dependencies, reading the root `.env`, using the right package manager, failing on unresolved imports, and detecting Nest CLI and Nx layouts.

### Several apps per project: yes, but after single-app monorepo support

Every comparable platform lands on the same model: one deployable unit per app, a root directory per app, and a way to deploy all of them or skip unchanged ones. Vercel has a project per app, Railway has services in a project, Render has blueprint services, and SST has components in one app. Serverless Framework's `compose` exists but is rare (about 133 compose files against 37,000 `serverless.yml`). So the roadmap item matches how people work. The first thing users will ask for is wiring between apps, like the web app knowing the API's URL. It only helps once single-app monorepo deploys are reliable, which today they aren't.

### Container deploys decide whether NestJS and Express users can move over

About 52,000 Dockerfiles on GitHub reference Nest's `dist/main`, against about 1,400 Nest apps using a Lambda adapter. SST's own Express and Nest guides deploy to Fargate. SST maintenance has visibly slowed: a "still maintained?" issue with 171 reactions, no maintainer reply on the newer one, and a few commits a month in the second half of 2026. Its users are a real audience. But the Nest and Express ones run containers, and much of what broke in this hunt (native modules, ESM, writable disk, background work) doesn't happen in a container. Lambda fits Next.js and Hono users. Containers are what most of the Nest and Express population needs.

### Windows is worth keeping first-class

Stack Overflow 2025 puts Windows at 49.5% of professional developers' primary OS. OpenNext doesn't support Windows, and SST shipped native Windows only in April 2025. Ocel on Windows behaved like Ocel on macOS in every case here. Keep the Windows CI lane, and add one real deploy per release (this branch's workflow does that).

### Yarn Plug'n'Play can wait

About 1,700 of 30,800 `.yarnrc.yml` files on GitHub choose PnP, against 23,000 choosing `node-modules`. Today a PnP project would fail with "express is not installed, run yarn install", which is wrong. Detect `.pnp.cjs` and say PnP isn't supported.

### Application logs should move up

When t3-turbo returned 500, there was no way to see why without going to CloudWatch. "Application logs" is Not started on the roadmap. An `ocel logs` command, or printing the last error lines when a probe after promotion fails, would have saved time on half the failures here.

### Competition

AWS now has its own `aws lambda-web deploy`, and NestJS has Mau, which deploys Nest to the user's own AWS account. "Run my server on Lambda" alone won't set Ocel apart. Getting monorepos, native modules and ESM right is what most of the rival tools get wrong, according to their own issue trackers.

## Suggested order

1. **v0.0.8, small fixes that unblock many apps.**
   - Empty env values (B7).
   - Exclude `.git` and auth files from tracing (B11).
   - Drop `os`-mismatched optional packages like fsevents (B1).
   - Include `prebuilds/linux-arm64*` (B2).
   - ESM output for TypeScript (B4).
   - Fail on unresolved app imports (B5).
   - Build-time ERR_REQUIRE_ESM check (B3).
   - Better native-module hints, all problems at once (B2).
   - The package manager fix from the BHQ write-up.
2. **v0.0.9, monorepos.**
   - Swap native packages based on `optionalDependencies` on every OS (B1).
   - Build workspace dependencies, Turborepo first (B5).
   - Root `.env` (B6).
   - Nest CLI and Nx detection (B10).
   - fastify-cli (B8).
   - Wait for CloudFront before printing the URL (B9).
3. **After that.** `ocel logs`, then several apps per project, with container deploys considered alongside it for the Nest and Express audience.

Run this branch's workflow against each release candidate. It needs no changes beyond `hunt/plan.json`.

## Caveats

- The Notion connector wasn't available in this session, so I took roadmap status from the public roadmap on ocel.dev, which Notion feeds.
- Apps that need a live database at boot couldn't get past startup. I didn't provision any databases.
- The Next 16.5 image-optimizer gap (B1) is from file lists, not a failing request.
- Esbuild doesn't emit decorator metadata, so TypeScript apps that Ocel compiles itself (no build script) and that rely on `emitDecoratorMetadata` would break. No app in the hunt took that path, so this is from reading the code.

## How to rerun

- Cases: `hunt/cases.json`. Plan: `hunt/plan.json` (`deploy` with a list of OS and case pairs, or `teardown`). Runner: `hunt/run.mjs`. Workflow: `.github/workflows/hunt.yml`, which runs on push to `hunt/**`.
- Each job uploads `hunt-<case>-<l|m|w>` with `result.json`, `deploy.log`, `.ocel/runs`, the output file list and, when a probe fails, `function.log`.
- `teardown` destroys every project tagged `ocel:project=hunt-*` with `ocel destroy <name> -p aws --yes`.
