// Bean There checkout: email, shipping, review, place order.
const SUBTOTAL = 18;
const SHIPPING = { standard: 5, express: 12 };
const order = { email: "", ship: "Standard" };

const $ = (id) => document.getElementById(id);
const show = (id) => {
  document.querySelectorAll(".step").forEach((s) => (s.hidden = s.id !== id));
};
const money = (n) => "$" + n.toFixed(2);

function validEmail(s) {
  return /^[a-z0-9._-]+@[a-z0-9.-]+\.[a-z]{2,}$/i.test(s);
}

$("to-shipping").addEventListener("click", () => {
  const email = $("email").value.trim();
  if (!validEmail(email)) {
    $("email-error").hidden = false;
    return;
  }
  $("email-error").hidden = true;
  order.email = email;
  show("step-shipping");
});

$("to-review").addEventListener("click", () => {
  order.ship = document.querySelector("input[name=ship]:checked").value;
  order.total = SUBTOTAL + SHIPPING[order.ship];
  $("r-email").textContent = order.email;
  $("r-ship").textContent = order.ship;
  $("r-total").textContent = money(order.total);
  show("step-review");
});

$("place").addEventListener("click", () => {
  const id = "BT-" + Math.floor(1000 + Math.random() * 9000);
  $("d-email").textContent = order.email;
  $("d-id").textContent = id;
  $("d-total").textContent = money(order.total);
  show("done");
});
