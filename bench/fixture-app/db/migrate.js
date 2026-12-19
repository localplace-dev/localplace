// Applies db/migrations/*.sql in order, once each.
import fs from "node:fs";
import path from "node:path";
import { open } from "./db.js";
export function migrate(db) {
  db.exec("CREATE TABLE IF NOT EXISTS migrations (name TEXT PRIMARY KEY)");
  const dir = path.join(path.dirname(new URL(import.meta.url).pathname), "migrations");
  for (const f of fs.readdirSync(dir).filter((f) => f.endsWith(".sql")).sort()) {
    if (db.prepare("SELECT 1 FROM migrations WHERE name = ?").get(f)) continue;
    db.exec(fs.readFileSync(path.join(dir, f), "utf8"));
    db.prepare("INSERT INTO migrations (name) VALUES (?)").run(f);
  }
}
if (process.argv[1] && process.argv[1].endsWith("migrate.js")) {
  migrate(open());
  console.log("migrated");
}
