import { readFile } from "node:fs/promises";

type Credentials = { accessKeyId: string; secretAccessKey: string; sessionToken?: string };

const refreshBefore = 5 * 60 * 1000;

let fetched: { until: number; credentials: Promise<Credentials> } | undefined;

export async function credentials(): Promise<Credentials> {
  const { AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_SESSION_TOKEN } = process.env;
  if (AWS_ACCESS_KEY_ID && AWS_SECRET_ACCESS_KEY) {
    return { accessKeyId: AWS_ACCESS_KEY_ID, secretAccessKey: AWS_SECRET_ACCESS_KEY, sessionToken: AWS_SESSION_TOKEN };
  }
  if (fetched && Date.now() < fetched.until) return fetched.credentials;
  const asked = ask();
  const current = { until: Date.now() + refreshBefore, credentials: asked.then(({ credentials }) => credentials) };
  fetched = current;
  try {
    current.until = (await asked).expires - refreshBefore;
  } catch (error) {
    fetched = undefined;
    throw error;
  }
  return current.credentials;
}

async function ask(): Promise<{ credentials: Credentials; expires: number }> {
  const url = process.env.AWS_CONTAINER_CREDENTIALS_FULL_URI;
  if (!url) throw new Error("this function has no AWS credentials");
  const tokenFile = process.env.AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE;
  const token = tokenFile ? await readFile(tokenFile, "utf8") : process.env.AWS_CONTAINER_AUTHORIZATION_TOKEN;
  const answer = await fetch(url, { headers: token ? { authorization: token.trim() } : {} });
  if (!answer.ok) throw new Error(`reading AWS credentials answered ${answer.status}`);
  const found = (await answer.json()) as Record<"AccessKeyId" | "SecretAccessKey" | "Token" | "Expiration", string>;
  return {
    credentials: {
      accessKeyId: found.AccessKeyId,
      secretAccessKey: found.SecretAccessKey,
      sessionToken: found.Token,
    },
    expires: Date.parse(found.Expiration),
  };
}
