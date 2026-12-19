import { DatabaseSync } from "node:sqlite";
import fs from "node:fs";
import path from "node:path";
import { loadEnv } from "../env.js";
loadEnv();
export function open(file = process.env.DB_PATH || "data/shop.db") {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  return new DatabaseSync(file);
}
