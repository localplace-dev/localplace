import { money } from "./money.js";
const list = document.getElementById("products");
const products = await (await fetch("/api/products")).json();
list.replaceChildren(...products.map((p) => {
  const li = document.createElement("li");
  li.innerHTML = `<span class="name"></span><span class="price">${money(p.price_cents)}</span><button type="button">Add</button>`;
  li.querySelector(".name").textContent = p.name;
  return li;
}));
