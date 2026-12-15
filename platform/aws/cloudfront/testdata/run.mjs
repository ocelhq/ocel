import crypto from "node:crypto";
import { readFileSync } from "node:fs";
import { compileFunction } from "node:vm";

const { code, requests } = JSON.parse(readFileSync(0, "utf8"));
const answers = [];
for (const { method = "GET", uri, headers = {}, cookies = {}, querystring = {} } of requests) {
  let origin = "files";
  let signed = false;
  const cf = {
    updateRequestOrigin({ domainName, originAccessControlConfig }) {
      origin = domainName;
      signed = originAccessControlConfig.enabled;
    },
  };
  const handler = compileFunction(`${code.replace(/^import .*$/gm, "")}\nreturn handler;`, ["cf", "crypto"])(
    cf,
    crypto,
  );
  const wrap = (values) => Object.fromEntries(Object.entries(values).map(([name, value]) => [name, { value }]));
  const request = {
    method,
    uri,
    headers: wrap({ host: "example.cloudfront.net", ...headers }),
    cookies: wrap(cookies),
    querystring: wrap(querystring),
  };
  const answer = await handler({ request, context: { requestId: "unique" } });
  const key = answer.headers["x-ocel-key"]?.value;
  answers.push({
    origin,
    uri: answer.uri,
    key,
    shared: answer.headers["x-ocel-shared"]?.value === "1",
    status: answer.statusCode,
    signed,
    secret: answer.headers["x-ocel-secret"]?.value,
    authorization: answer.headers?.authorization?.value,
    cacheControl: answer.headers?.["cache-control"]?.value,
    location: answer.headers.location?.value,
    edge: answer.headers["ocel-edge"]?.value,
  });
}
process.stdout.write(JSON.stringify(answers));
