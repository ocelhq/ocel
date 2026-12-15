import cf from "cloudfront";
import crypto from "crypto";

const app = __APP__;

const textOf = (entry) => (entry ? entry.value : undefined);

async function handler(event) {
  const request = event.request;
  const headers = request.headers;
  if (headers["ocel-release"]) {
    return { statusCode: 204, headers: { "ocel-release": { value: app.live }, "ocel-edge": { value: app.name } } };
  }
  if (app.redirect.includes(textOf(headers.host))) return redirect(request);
  delete headers["x-ocel-shared"];

  const asked = textOf(headers[app.ask.header]) || textOf(request.querystring[app.ask.query]);
  const release = typeof app.releases[asked] === "object" ? asked : app.live;
  if (app.immutable.some((folder) => request.uri.startsWith(folder))) {
    request.uri = `/${release}/static${request.uri}`;
    request.cookies = {};
    request.querystring = {};
    headers["x-ocel-key"] = { value: "file" };
    return request;
  }

  const path = request.uri.includes("%") ? decode(request.uri) : request.uri;
  const isShared = release === app.live && maySharePage(request, path);
  headers["x-ocel-key"] = { value: isShared ? `${release}|${variantOf(request, path)}` : event.context.requestId };
  if (isShared) headers["x-ocel-shared"] = { value: "1" };
  headers["x-forwarded-host"] = { value: textOf(headers.host) };
  const target = app.releases[release];
  const secret = target.secret;
  const signed = !secret && !target.open;
  if (secret) headers["x-ocel-secret"] = { value: secret };
  if (signed) headers["x-amz-content-sha256"] = { value: "UNSIGNED-PAYLOAD" };
  cf.updateRequestOrigin({
    domainName: app.releases[release].host,
    originPath: "",
    originAccessControlConfig: {
      enabled: signed,
      signingBehavior: "always-amz-auth",
      signingProtocol: "sigv4",
      originType: "lambda",
    },
    customOriginConfig: { port: 443, protocol: "https", sslProtocols: ["TLSv1.2"] },
    timeouts: { readTimeout: app.timeout, connectionTimeout: 10 },
  });
  return request;
}

function redirect(request) {
  const query = Object.keys(request.querystring)
    .map((name) => {
      const entry = request.querystring[name];
      const values = entry.multiValue ? entry.multiValue : [entry];
      return values.map((one) => (one.value === "" ? name : `${name}=${one.value}`)).join("&");
    })
    .join("&");
  const location = `https://${app.address}${request.uri}${query ? `?${query}` : ""}`;
  return {
    statusCode: 308,
    statusDescription: "Permanent Redirect",
    headers: { location: { value: location }, "cache-control": { value: "no-store" } },
  };
}

function variantOf(request, path) {
  const headers = request.headers;
  const variant = app.varyBy.map((name) => textOf(headers[name]) || "").join("|");
  const parts = (app.alsoVary || []).find((one) => one.path === path || `${one.path}/` === path);
  if (!parts) return variant;
  const query = parts.query.map((name) => request.querystring[name] || "");
  const accepted = (textOf(headers.accept) || "")
    .split(",")
    .filter((type) => parts.accept.some((one) => type.includes(one)));
  return crypto
    .createHash("sha256")
    .update(JSON.stringify([variant, query, accepted]))
    .digest("hex");
}

function maySharePage(request, path) {
  if (request.method !== "GET" && request.method !== "HEAD") return false;
  if (app.privateCookies.some((name) => request.cookies[name])) return false;
  if (!matches(app.shared, path, "", false)) return false;
  return !app.never.some((rule) => applies(rule, request, path));
}

function decode(uri) {
  try {
    return decodeURIComponent(uri);
  } catch (_) {
    return uri;
  }
}

function applies(rule, request, path) {
  const isOnPath = matches(rule.path, path, "i", true);
  if (!isOnPath && (path === request.uri || !matches(rule.path, request.uri, "i", true))) return false;
  if (!rule.has && !rule.missing) return true;
  const mayHold = (condition) => {
    const pattern = `^${condition.value || ".*"}$`;
    return read(condition, request).some((one) => matches(pattern, one, "", true));
  };
  const surelyHolds = (condition) => {
    const found = read(condition, request);
    const pattern = `^${condition.value || ".+"}$`;
    return found.length > 0 && found.every((one) => matches(pattern, one, "", false));
  };
  return (rule.has || []).every(mayHold) && !(rule.missing || []).some(surelyHolds);
}

function read(condition, request) {
  const type = condition.type;
  if (type === "host") return [textOf(request.headers.host).split(":")[0].toLowerCase()];
  const sources = { header: request.headers, cookie: request.cookies, query: request.querystring };
  const entry = sources[type] && sources[type][type === "header" ? condition.key.toLowerCase() : condition.key];
  if (!entry) return [];
  const values = (entry.multiValue || [entry]).map((one) => one.value);
  return values.concat(values.map(decode));
}

function matches(pattern, value, flags, otherwise) {
  try {
    return new RegExp(pattern, flags).test(value);
  } catch (_) {
    return otherwise;
  }
}
