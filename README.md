<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="www/public/ocel-mark-dark.svg">
    <img src="www/public/ocel-mark.svg" alt="" width="72" height="72">
  </picture>
</p>

<h1 align="center">ocel</h1>

<p align="center">
  Deploy your app to your own AWS.
  <br>
  <a href="https://ocel.dev/docs">Docs</a> ·
  <a href="https://github.com/ocelhq/ocel/issues">Issues</a>
</p>

> [!WARNING]
> Ocel is in alpha, so expect bugs. If you hit one, [open an issue](https://github.com/ocelhq/ocel/issues).

Run one command in your project. Ocel builds the app, puts it on AWS Lambda and gives you its URL. There's no config to write.

## What this version does

- Deploys Next.js 16.2 and later, Express and NestJS, alone or in a monorepo.
- Runs Next.js with its caching, streaming, image optimization, `proxy.ts` and edge runtime, behind CloudFront.
- Gives your app the variables in `.env` and `.env.production`.
- Checks that a release answers before it goes live. If it doesn't, the old one stays live.
- Deletes the app with its URL, releases and logs in one command.

It doesn't do custom domains, preview environments, rollbacks or databases yet, and AWS is the only place it deploys to.

## Install

```sh
npm install -g @ocel/cli
```

Or, without npm, on macOS and Linux:

```sh
curl -fsSL https://ocel.dev/install.sh | sh
brew install --cask ocelhq/tap/ocel
```

## Deploy

You need Node.js 24 and an AWS account you're signed in to on this machine.

```sh
cd my-app
ocel deploy -p aws
```

To delete it, run `ocel destroy -p aws`.

The [docs](https://ocel.dev/docs) say what each framework supports and what Ocel creates in your account.

## Telemetry

Ocel sends anonymous usage data: which command ran, and whether it worked. [This page](https://ocel.dev/telemetry) lists every field. `OCEL_TELEMETRY=0` turns it off.

## Work on Ocel

[mise](https://mise.jdx.dev) installs the tools this repository uses.

```sh
mise install
mise run build     # builds ./bin/ocel
mise run check     # runs every lint and test that needs no AWS account
mise run package   # builds the archives a release would publish, in ./dist
```

When a change is one users will notice, run `changie new` and commit the file it writes.

To release, run the [Prepare release](https://github.com/ocelhq/ocel/actions/workflows/prepare-release.yml) workflow and merge the pull request it opens. That publishes to GitHub, npm and Homebrew. A release candidate goes to GitHub and to `@ocel/cli@next`, and leaves Homebrew alone.

## Licence

[Apache 2.0](LICENSE)
