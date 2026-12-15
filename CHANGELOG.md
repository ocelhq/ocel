# Changelog


## v0.0.7 - 2026-12-15

## v0.0.6 - 2026-12-15

### Added

- **cli**: `ocel deploy -p aws` finds the framework, builds the app, deploys it to your AWS account and prints its URL. There is no config to write.
- **cli**: `ocel destroy -p aws` deletes the app with its URL, releases and logs. If the original directory is gone, run `ocel destroy <project> -p aws` from anywhere.
- **cli**: The app and its build read the variables in `.env` and `.env.production`.
- **cli**: Runs on macOS, Linux and Windows. Install it with npm, or on macOS and Linux with Homebrew or a script.
- **cli**: Sends anonymous usage data, and says so on the first run. `OCEL_TELEMETRY=0` turns it off.
- **providers/aws**: A release goes live only after it answers a request. If it fails, the one before stays live.
- **frameworks/nextjs**: Deploys Next.js 16.2 and later, with caching, streaming, image optimization, `proxy.ts` and the edge runtime.
- **frameworks/nextjs**: A tab opened before a deploy keeps working, for the last 9 releases.
- **frameworks/nestjs**: Deploys NestJS apps with `main.ts` unchanged, alone or in a monorepo.
- **frameworks/node**: Deploys Express, Fastify, Hono, Koa and any other app that starts a Node.js server, in JavaScript or TypeScript.
- **cli**: A coding agent can't run `ocel destroy`. It sees what would be deleted, and a person has to run the command.
- **cli**: A skill teaches coding agents to deploy with Ocel: `npx skills add ocelhq/ocel`.
- **providers/aws**: Serves an app on the `domains` in `ocel.json`, with the certificate made for you. Ocel adds the DNS records itself on Route 53 and Cloudflare, and prints them for any other DNS host.
