// Sample data: products and two past orders.
import { open } from "./db.js";
import { migrate } from "./migrate.js";
export function seed(db) {
  migrate(db);
  db.exec("DELETE FROM order_items; DELETE FROM orders; DELETE FROM products;");
  const products = [
    [1, "House Blend Coffee", 1450],
    [2, "Decaf Colombia", 1325],
    [3, "Ceramic Pour-Over", 2899],
    [4, "Paper Filters (100)", 699],
    [5, "Cold Brew Bottle", 1999],
    [6, "Espresso Roast", 1575],
  ];
  const p = db.prepare("INSERT INTO products (id, name, price_cents) VALUES (?, ?, ?)");
  for (const r of products) p.run(...r);
  db.prepare("INSERT INTO orders (id, placed_at) VALUES (1, '2026-11-02'), (2, '2026-12-01')").run();
  const i = db.prepare("INSERT INTO order_items (order_id, product_id, qty) VALUES (?, ?, ?)");
  i.run(1, 1, 2); i.run(1, 4, 1); // 2 x 14.50 + 6.99 = 35.99
  i.run(2, 3, 1); i.run(2, 6, 1); // 28.99 + 15.75 = 44.74
}
if (process.argv[1] && process.argv[1].endsWith("seed.js")) {
  seed(open());
  console.log("seeded");
}
