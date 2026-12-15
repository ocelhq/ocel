---
name: ocel
description: Ocel deploys Node.js apps, such as Next.js, NestJS, Express and Hono, to the user's own AWS account. Use when the user asks to deploy with Ocel or in a project with an `ocel.json`, when an app Ocel deployed misbehaves, or when the user wants one removed.
---

# Ocel

Ocel has two commands, `deploy` and `destroy`, and one environment, production. A deploy is live on a public URL and billed to the user, so deploy when the user asks for it.

## Deploy

1. **Settle the account.** Ocel uses the same AWS profile and region as the `aws` command. On a project's first deploy, tell the user which account and region that is and wait for their yes. Done when the user has named or agreed to them.
2. **Deploy** from the directory of the app's `package.json`:

   ```sh
   ocel deploy -p aws
   ```

   If `ocel` is missing, run `npm install -g @ocel/cli`. Allow 10 minutes: a first Next.js deploy takes about 4. Done when it exits 0. The app's URL is then the only thing on stdout.
3. **Check the change.** Ocel only checks that the app starts. Request the routes you changed at the deployed URL. Done when each one answers as it should. Then give the user the URL.

Ocel works out the rest from the project. Write to `ocel.json` only what the user asks for or a hint names.

## When a deploy fails

The output ends with `Error: … (code)`, a `Hint:` and a `Log:` file. Follow the hint and deploy again, except for these, which are the user's to settle:

- `not_signed_in`, `region_missing`, `permission_missing`, `limit_reached`: their AWS account or sign-in needs a change. Pass on the hint.
- `name_taken`: another repository already deployed an app under this name, and setting that name in `ocel.json` replaces it. Ask whether to replace it or pick a new name.
- `domain_taken`, `domain_in_use`: a DNS record or another CloudFront distribution already serves one of the app's domains. Ask the user whether to remove it; never delete it yourself.
- `domain_unverified`: the domain's DNS host doesn't have the records the deploy printed. Pass the records on for the user to add.

## When a deployed app misbehaves

Read what it printed. `deploy` starts by printing the project's name, which is in the log group's name:

```sh
aws logs describe-log-groups --log-group-name-pattern ocel-<project> --query 'logGroups[].logGroupName'
aws logs tail <log group> --since 10m
```

The app's own log group is the one that doesn't end in `.local`.

If it works locally and fails deployed, look for a variable that is only in `.env.local`, which stays on the user's machine. A deployed app gets `.env`, then `.env.production` over it. Tell the user which name is missing and let them fill in the value. It takes effect on the next deploy.

Fix the app in its code and deploy again. To go back to an earlier version, deploy its commit. Use `aws` to read: Ocel owns what it created, and the next deploy can undo a change made there.

## Destroy

Destroying is the user's to run, because it deletes the app, its URL and its logs for good. Run `ocel destroy -p aws` to list what would go. If the original directory is gone or the command reports `name_taken`, use `ocel destroy <project> -p aws` with the exact deployed project name. Both commands stop at the list for an agent. Show the user that list and the same command to run in their own terminal. Deleting those resources with `aws` is the same decision, so it's theirs too.

## What Ocel can't do yet

Custom domains, previews, rollbacks and other clouds are among what's missing. https://ocel.dev/docs/status.md has the current list, and https://ocel.dev/llms.txt lists every docs page as Markdown. When the user needs something on it, tell them before you build a way around it.
