function renderPrice(el) {
  const cents = Number(el.dataset.cents);
  el.textContent = "$" + (cents / 100).toFixed(2);
}

document.querySelectorAll(".price").forEach((el) => renderPrice(el));

document.querySelectorAll(".add").forEach((btn) => {
  btn.addEventListener("click", () => btn.closest("li").classList.toggle("picked"));
});
