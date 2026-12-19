// Dev server: the API plus Vite for the pages. PORT picks the port.
import { createServer as createVite } from "vite";
import { loadEnv } from "./env.js";
import { open } from "./db/db.js";
import { createApp } from "./app.js";
loadEnv();
if (!process.env.SESSION_SECRET) {
  console.error("SESSION_SECRET is not set. Copy .env.example to .env.");
  process.exit(1);
}
const db = open();
try { db.prepare("SELECT 1 FROM products LIMIT 1").get(); } catch {
  console.error("The database isn't set up. Run: npm run setup");
  process.exit(1);
}
const app = createApp(db);
const vite = await createVite({ server: { middlewareMode: true }, appType: "mpa" });
app.use(vite.middlewares);
const port = Number(process.env.PORT || 5173);
app.listen(port, () => console.log(`shopline on http://localhost:${port}`));
