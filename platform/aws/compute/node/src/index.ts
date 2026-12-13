import { givePlatform } from "@ocel-internal/platform";

import { bucketStore } from "./bucket.ts";
import { cloudfront } from "./cloudfront.ts";

const { AWS_REGION = "", OCEL_BUCKET, OCEL_APP_FOLDER, OCEL_RELEASE, OCEL_DISTRIBUTION } = process.env;

if (OCEL_BUCKET && OCEL_APP_FOLDER && OCEL_RELEASE) {
  givePlatform({
    release: bucketStore(OCEL_BUCKET, AWS_REGION, `${OCEL_APP_FOLDER}releases/${OCEL_RELEASE}/`),
    app: bucketStore(OCEL_BUCKET, AWS_REGION, `${OCEL_APP_FOLDER}shared/`),
    cdn: OCEL_DISTRIBUTION ? cloudfront(OCEL_DISTRIBUTION) : undefined,
    waitUntil() {},
  });
}
