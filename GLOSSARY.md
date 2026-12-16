# Glossary

One meaning per word, in code, messages and pull requests.

| Word | Meaning |
| --- | --- |
| **project** | what ocel deploys and destroys: one or more apps and, later, what they share; its name is its identity in an environment |
| **app** | one deployable program in a project; today a project has one, named after it |
| **repository** | the git repository and the directory in it that a project was last deployed from; a note on the project, not its identity |
| **environment** | a separately deployed copy of a project; today, only `production` |
| **variable** | a name and value an app reads while it runs, from its `.env.production` file; a release keeps the ones it was created with |
| **compute** | what an app runs on, `serverless` or `container`; the provider says which it has, and compute picks the builder |
| **framework** | what the app is written with, such as Express or NestJS |
| **build** | what a builder produces for one app, on disk |
| **release** | one app's build, uploaded to a platform and never changed; live or not |
| **promote** | point the app's URL at a release |
| **live** | the release the app's URL points at now |
| **deploy** | the whole command: build, create a release, promote it |
| **destroy** | take a project off a platform for good, with its URLs, releases and logs; ocel *destroys* a project and its apps, and *deletes* the pieces |
| **platform** | someone else's infrastructure, such as AWS or Cloudflare |
| **resource** | one thing ocel created on a platform, always written `platform:service:Type id`, in the platform's own words |
| **provider** | the code that puts releases on a platform, behind `pkg/provider` |
| **runtime** | the code that runs beside the app to start and serve it |
| **edge** | what sits in front of an app's URL, such as CloudFront |
| **shared** | an answer the edge may keep and give to other visitors; the app's own response decides it, never the edge |
| **adapter** | what turns one program's shape into another's: `packages/nextjs-adapter` turns a Next.js build into an ocel build, the *web adapter* turns Lambda events into HTTP requests |
| **run** | one use of an ocel command, logged in the project's `.ocel/runs` or, without a project directory, in the user's cache under `ocel/runs` |
| **step** | a named piece of a run, such as `Building app "web"`; a step can hold smaller ones |
