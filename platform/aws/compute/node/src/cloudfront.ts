import { randomUUID } from "node:crypto";

import type { Cdn } from "@ocel-internal/platform";

import { explain } from "./bucket.ts";
import { send } from "./request.ts";

const api = "https://cloudfront.amazonaws.com/2020-05-31";

export const cloudfront = (distribution: string): Cdn => ({
  async clear(tags) {
    const items = tags.map((tag) => `<Path>#${tag}</Path>`).join("");
    const answer = await send({
      service: "cloudfront",
      region: "us-east-1",
      method: "POST",
      url: new URL(`${api}/distribution/${distribution}/invalidation`),
      headers: { "content-type": "application/xml" },
      body: Buffer.from(
        `<InvalidationBatch xmlns="http://cloudfront.amazonaws.com/doc/2020-05-31/"><CallerReference>${randomUUID()}</CallerReference><Paths><Items>${items}</Items><Quantity>${tags.length}</Quantity></Paths></InvalidationBatch>`,
      ),
    });
    if (!answer.ok) throw new Error(`CloudFront answered ${await explain(answer)}`);
    await answer.body?.cancel();
  },
});
