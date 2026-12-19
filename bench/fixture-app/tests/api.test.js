import { test } from "node:test";
import assert from "node:assert/strict";
import { DatabaseSync } from "node:sqlite";
import { createApp } from "../app.js";
import { seed } from "../db/seed.js";

export async function withApp(fn) {
  const db = new DatabaseSync(":memory:");
  seed(db);
  const server = createApp(db).listen(0);
  await new Promise((r) => server.once("listening", r));
  const base = `http://127.0.0.1:${server.address().port}`;
  try { await fn(base, db); } finally { server.close(); }
}

test("lists products with prices in cents", async () => {
  await withApp(async (base) => {
    const res = await fetch(base + "/api/products");
    assert.equal(res.status, 200);
    const ps = await res.json();
    assert.equal(ps.length, 6);
    assert.equal(ps[0].price_cents, 1450);
  });
});
