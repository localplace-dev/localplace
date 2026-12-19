// The API. createApp(db) so tests can use their own database.
import express from "express";
export function createApp(db) {
  const app = express();
  app.use(express.json());
  app.get("/api/products", (req, res) => {
    res.json(db.prepare("SELECT id, name, price_cents FROM products ORDER BY id").all());
  });
  return app;
}
