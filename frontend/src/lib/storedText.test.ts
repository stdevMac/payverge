import { storedText } from "./storedText";

describe("storedText", () => {
  it.each([
    ["cash payment", "Pago en efectivo"],
    ["cash refund", "Reembolso en efectivo"],
    ["Consumed by approved order ORD-7", "Usado en el pedido ORD-7"],
    ["Reservation bill for Ana (4 guests)", "Reserva de Ana (4 personas)"],
    ["Driver changed from Luis to Eva", "Repartidor cambiado de Luis a Eva"],
    ["Order rejected: sin gas", "Pedido rechazado: sin gas"],
    ["operator edit: street, city", "Datos de la entrega modificados"],
    ["bill_closed", "La cuenta se cerró"],
    ["Order cancelled: bill_closed", "La cuenta se cerró"],
    ["Rounded to whole CLP", "Redondeado a CLP sin decimales"],
    ["Transferred from Live View (merge)", "Pasada a otra mesa"],
    ["the printer was disabled", "La impresora se desactivó en la configuración"],
  ])("shows %s in Spanish", (stored, shown) => {
    expect(storedText(stored, "es")).toBe(shown);
    expect(storedText(stored, "es-AR")).toBe(shown);
  });

  it("knows the invoice messages", () => {
    const stored =
      "voucher 0001-7 may have been authorized for tax id 20-1 in production before the invoice setup changed; look it up there, or put the earlier setup back and retry";
    expect(storedText(stored, "es")).toMatch(/^La factura 0001-7 .* 20-1, .*vuelve/);
    expect(storedText(stored, "es-AR")).toMatch(/volvé/);
  });

  it("shows a ready-made refund reason in the language of the reader", () => {
    expect(storedText("Sold out", "es-AR")).toBe("Agotado");
    expect(storedText("El cliente cambió de idea", "en")).toBe(
      "Guest changed their mind",
    );
    expect(storedText("Sold out at noon", "es")).toBe("Sold out at noon");
  });

  it("reads as a sentence in English", () => {
    expect(storedText("cash payment", "en")).toBe("Cash payment");
  });

  it("keeps what a person typed", () => {
    expect(storedText("cash payment from Ana", "es")).toBe(
      "cash payment from Ana",
    );
  });
});
