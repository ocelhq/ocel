<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="www/public/ocel-mark-dark.svg">
    <img src="www/public/ocel-mark.svg" alt="" width="72" height="72">
  </picture>
</p>

<h1 align="center">ocel</h1>

<p align="center">
  Deploy any app to your own AWS. One command, no config.
  <br>
  <a href="https://ocel.dev/docs">Docs</a>
</p>

```sh
npm install -g @ocel/cli
cd my-app
ocel deploy -p aws
```

Ocel works out what your app is, builds it, runs it in your AWS account and prints its URL. It's all yours: the app, the account and the bill.

It's early, so expect bugs. [Tell us](https://github.com/ocelhq/ocel/issues) when you hit one.

## Docs

[ocel.dev/docs](https://ocel.dev/docs) has the other ways to install it, what it deploys today, and what it creates in your account.

## Telemetry

Ocel collects anonymous usage data. [See what, and how to turn it off](https://ocel.dev/telemetry).

## Contributing

```sh
mise install       # installs the tools, see https://mise.jdx.dev
mise run oc        # builds this checkout, to run as oc
mise run check     # runs the lints and tests
```

When users will notice a change, add it to the changelog with `changie new`.

## License

[Apache 2.0](LICENSE)
