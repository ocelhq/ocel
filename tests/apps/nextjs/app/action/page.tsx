import { cookies } from "next/headers";

async function greet(form: FormData) {
  "use server";
  (await cookies()).set("greeted", String(form.get("name")));
}

export default async function Action() {
  return (
    <form action={greet}>
      <input name="name" />
      <p>greeted {(await cookies()).get("greeted")?.value ?? "nobody"}</p>
    </form>
  );
}
