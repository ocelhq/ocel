const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const longestEmail = 254;

const refuse = (status: number, error: string) => Response.json({ error }, { status });

export async function POST(request: Request) {
  const { RESEND_API_KEY, RESEND_SEGMENT_ID } = process.env;
  if (!RESEND_API_KEY || !RESEND_SEGMENT_ID) return refuse(503, "Sign-up is closed right now.");

  const { email, company } = (await request.json().catch(() => ({}))) as Record<string, unknown>;
  if (typeof email !== "string" || !emailShape.test(email) || email.length > longestEmail) {
    return refuse(400, "That doesn't look like an email address.");
  }
  if (company) return Response.json({});

  const added = await fetch("https://api.resend.com/contacts", {
    method: "POST",
    headers: { authorization: `Bearer ${RESEND_API_KEY}`, "content-type": "application/json" },
    body: JSON.stringify({ email, unsubscribed: false, segments: [{ id: RESEND_SEGMENT_ID }] }),
  }).catch(() => undefined);
  if (!added?.ok) {
    console.error("Resend refused a contact", added?.status);
    return refuse(502, "That didn't go through. Try again.");
  }
  return Response.json({});
}
