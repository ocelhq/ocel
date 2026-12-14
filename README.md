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

Run one command in a Next.js, Express or NestJS project. Ocel builds the app, puts it on AWS Lambda and gives you its URL. There's no config to write.

## Install

```sh
npm install -g @ocel/cli
```

Or, without npm:

```sh
curl -fsSL https://ocel.dev/install.sh | sh
brew install --cask ocelhq/tap/ocel
```

It runs on macOS and Linux. On Windows, use WSL.

## Deploy

You need Node.js 24 and an AWS account you're signed in to on this machine.

```sh
cd my-app
ocel deploy -p aws
```

`ocel destroy -p aws` deletes the app with its URL, releases and logs.

The [docs](https://ocel.dev/docs) say what each framework supports and what Ocel creates in your account.

## Telemetry

Ocel sends anonymous usage data: which command ran, and whether it worked. [This page](https://ocel.dev/docs/telemetry) lists every field. `OCEL_TELEMETRY=0` turns it off.

## Work on Ocel

[mise](https://mise.jdx.dev) installs the tools this repository uses.

```sh
mise install
mise run build     # builds ./bin/ocel
mise run check     # runs every lint and test that needs no AWS account
mise run package   # builds the archives a release would publish, in ./dist
```

Pushing a tag such as `v0.1.0` releases it to GitHub, npm and Homebrew. A tag such as `v0.1.0-rc.1` goes to GitHub and to `@ocel/cli@next`, and leaves Homebrew alone.

## Licence

[Apache 2.0](LICENSE)
