import fs from "fs";
import path from "path";

describe("guest menu cart pointer layering", () => {
  const menuSource = fs.readFileSync(
    path.resolve(__dirname, "page.tsx"),
    "utf8",
  );
  const callWaiterSource = fs.readFileSync(
    path.resolve(
      __dirname,
      "../../../../components/guest/CallWaiterButton.tsx",
    ),
    "utf8",
  );
  const landingSource = fs.readFileSync(
    path.resolve(
      __dirname,
      "../../../../components/guest/GuestTableView.tsx",
    ),
    "utf8",
  );
  const billSource = fs.readFileSync(
    path.resolve(__dirname, "../bill/page.tsx"),
    "utf8",
  );
  const profileSource = fs.readFileSync(
    path.resolve(__dirname, "../profile/page.tsx"),
    "utf8",
  );
  const themeSource = fs.readFileSync(
    path.resolve(__dirname, "../../../../styles/theme.css"),
    "utf8",
  );
  const aiWaiterSource = fs.readFileSync(
    path.resolve(
      __dirname,
      "../../../../components/guest/AiWaiter.tsx",
    ),
    "utf8",
  );

  it("keeps the waiter call below the cart bar and above the last scroll position", () => {
    const waiterCall = menuSource.slice(menuSource.indexOf("Raise a hand"));
    // In the page flow: a z-index here painted it over the cart button.
    expect(waiterCall.slice(0, waiterCall.indexOf("<CallWaiterButton"))).not.toMatch(
      /\bz-/,
    );
    // The page ends above the bar, so its last control can be reached.
    // The bar grows with its order lines and with large text: it is measured.
    expect(waiterCall).toContain("var(--guest-order-bar-height,0px)+1rem)]");
    expect(menuSource).toMatch(
      /usePublishedHeight\(ORDER_BAR_CSS_VAR\)[\s\S]*?<div ref=\{orderBarRef\} className="flow-root">\s*<GuestOrderStrip/,
    );
    expect(callWaiterSource).toMatch(
      /className="pointer-events-auto group relative z-10/,
    );
    expect(callWaiterSource).toMatch(
      /className="pointer-events-auto relative z-10/,
    );
    // The same on the bill, where it painted the card over the pay dialogs.
    expect(billSource).not.toMatch(/z-\[[^\]]*\][^>]*>\s*<CallWaiterButton/);
  });

  it("clears guest chrome with --guest-nav-height instead of magic rem pads", () => {
    expect(themeSource).toMatch(/--guest-nav-height:\s*5\.5rem/);
    // Landing / bill / profile / menu content shells
    expect(landingSource).toMatch(
      /pb-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)/,
    );
    expect(billSource).toMatch(
      /pb-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)/,
    );
    expect(profileSource).toMatch(
      /pb-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)\)\]/,
    );
    expect(menuSource).toMatch(
      /pb-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)/,
    );
    // The orders and the cart bar join the dock via the same token
    expect(menuSource).toMatch(
      /\? "fixed inset-x-0 bottom-0[^"]*pb-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)\)\]/,
    );
    // No legacy magic 9rem/12rem dock pads on these shells
    expect(landingSource).not.toMatch(
      /pb-\[calc\(9rem\+env\(safe-area-inset-bottom\)\)\]/,
    );
    expect(billSource).not.toMatch(
      /pb-\[calc\(9rem\+env\(safe-area-inset-bottom\)\)\]/,
    );
    expect(menuSource).not.toMatch(
      /pb-\[calc\(12rem\+env\(safe-area-inset-bottom\)\)\]/,
    );
  });

  it("AiWaiter FAB bottoms with --guest-nav-height, not magic 96px-only offset", () => {
    expect(aiWaiterSource).toMatch(
      /bottom-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)\+0\.75rem\)\]/,
    );
    // On the menu it lives in the header: floating, it covered "Add".
    expect(menuSource).toContain("triggerSlot={assistantSlot}");
    expect(aiWaiterSource).not.toMatch(
      /bottom-\[calc\(env\(safe-area-inset-bottom\)\+96px\)\]/,
    );
    expect(aiWaiterSource).not.toMatch(
      /bottom-\[calc\(env\(safe-area-inset-bottom\)\+148px\)\]/,
    );
  });

  it("landing footer rail is marked and shell pads clear the dock", () => {
    expect(landingSource).toContain('data-testid="landing-footer-rail"');
    expect(landingSource).toMatch(
      /pb-\[calc\(var\(--guest-nav-height,5\.5rem\)\+var\(--cookie-banner-height,0px\)\+env\(safe-area-inset-bottom\)\+5\.5rem\)\]/,
    );
  });
});
