# Glossary

One meaning per word, in code, messages and pull requests.

| Word | Meaning |
| --- | --- |
| **app** | one deployable program; today, the directory `ocel deploy` runs in |
| **environment** | a separately deployed copy of an app; today, only `production` |
| **compute** | what an app runs on, `serverless` or `container`; the provider says which it has, and compute picks the builder |
| **framework** | what the app is written with, such as Express or NestJS |
| **build** | what a builder produces for one app, on disk |
| **release** | one app's build, uploaded to a platform and never changed; live or not |
| **promote** | point the app's URL at a release |
| **live** | the release the app's URL points at now |
| **deploy** | the whole command: build, create a release, promote it |
| **destroy** | take an app off a platform for good, with its URL, releases and logs; ocel *destroys* an app and *deletes* the pieces |
| **platform** | someone else's infrastructure, such as AWS or Cloudflare |
| **resource** | one thing ocel created on a platform, always written `platform:service:Type id`, in the platform's own words |
| **provider** | the code that puts releases on a platform, behind `pkg/provider` |
| **runtime** | the code that runs beside the app to start and serve it |
| **edge** | what sits in front of an app's URL, such as CloudFront |
| **run** | one use of an ocel command, with its own log under `.ocel/runs` |
| **step** | a named piece of a run, such as "Building web"; a step can hold smaller ones |
