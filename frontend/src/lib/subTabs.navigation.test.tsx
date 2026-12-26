/** @jest-environment jsdom */
/**
 * Side menu clicks against a router that behaves like the real one: a new
 * address arrives a moment after the click, and a navigation that starts in
 * between takes the place of the one under way. The dashboard shows the
 * clicked section at once, so a section that writes its address from the old
 * one throws the operator back.
 */
import React, { useEffect, useState } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { useRouter, useSearchParams } from "next/navigation";
import { useSubTab } from "./subTabs";
import { useSearchFromAddress } from "@/hooks/useSearchFromAddress";
import { useUrlState } from "@/hooks/useUrlState";
import { nextTabSearchParams } from "@/app/(shop)/business/[businessId]/dashboard/tabParams";

type Nav = { kind: "push" | "replace"; url: string };
const mockBrowser = {
  entries: [""],
  index: 0,
  pending: null as Nav | null,
  listeners: new Set<() => void>(),
};
const address = () => mockBrowser.entries[mockBrowser.index];
const notify = () => mockBrowser.listeners.forEach((listener) => listener());
const start = (kind: Nav["kind"]) => (href: string) => {
  mockBrowser.pending = { kind, url: href.split("?")[1] ?? "" };
};
const mockRouter = { push: start("push"), replace: start("replace") };

jest.mock("next/navigation", () => {
  const { useMemo, useSyncExternalStore } = jest.requireActual("react");
  return {
    useRouter: () => mockRouter,
    usePathname: () => "/business/1/dashboard",
    useSearchParams: () => {
      const search = useSyncExternalStore(
        (listener: () => void) => {
          mockBrowser.listeners.add(listener);
          return () => mockBrowser.listeners.delete(listener);
        },
        () => mockBrowser.entries[mockBrowser.index],
      );
      return useMemo(() => new URLSearchParams(search), [search]);
    },
  };
});

/** Lets every navigation under way arrive, and those that follow from it. */
function arrive() {
  for (let i = 0; mockBrowser.pending; i += 1) {
    if (i > 10) throw new Error("the address never settles");
    const { kind, url } = mockBrowser.pending;
    mockBrowser.pending = null;
    if (kind === "push") {
      mockBrowser.entries = [
        ...mockBrowser.entries.slice(0, mockBrowser.index + 1),
        url,
      ];
      mockBrowser.index += 1;
    } else {
      mockBrowser.entries[mockBrowser.index] = url;
    }
    act(notify);
  }
}

function step(delta: 1 | -1) {
  mockBrowser.pending = null;
  mockBrowser.index += delta;
  act(notify);
  arrive();
}

const SUBS = {
  reservations: ["reservations", "settings"],
  inventory: ["items", "recipes", "activity", "settings"],
  analytics: ["today", "payments", "revenue", "menu", "service"],
  staff: ["people", "positions"],
} as const;
type SubSection = keyof typeof SUBS;
const PERIODS = ["today", "week"] as const;
const SECTIONS = [
  "bills",
  "cash-register",
  "reservations",
  "inventory",
  "analytics",
  "staff",
] as const;

function SubPanel({ section }: { section: SubSection }) {
  const { sub, unknownSub, setSub } = useSubTab<string>(
    section,
    SUBS[section],
    SUBS[section][0],
  );
  const [period, setPeriod] = useUrlState({
    key: "period",
    valid: PERIODS,
    fallback: "today",
    omitDefault: false,
    activeWhen: { key: "tab", values: [section] },
  });
  return (
    <div>
      <p data-testid="section">{section}</p>
      <p data-testid="sub">{unknownSub ? `not found: ${unknownSub}` : sub}</p>
      <p data-testid="period">{period}</p>
      <button onClick={() => setPeriod("week")}>week</button>
      {SUBS[section].map((key) => (
        <button key={key} onClick={() => setSub(key)}>
          {`sub ${key}`}
        </button>
      ))}
    </div>
  );
}

function MenuPanel() {
  const [search, setSearch] = useState(
    useSearchParams()?.get("menuSearch") ?? "",
  );
  useSearchFromAddress("menuSearch", setSearch);
  return (
    <>
      <p data-testid="section">{`menu ${search}`}</p>
      <button onClick={() => setSearch("")}>clear search</button>
    </>
  );
}

/** The dashboard page: the section first, its address after. */
function Dashboard() {
  const params = useSearchParams();
  const router = useRouter();
  const tab = params?.get("tab") ?? "overview";
  const [active, setActive] = useState(tab);
  useEffect(() => setActive(tab), [params, tab]);
  const open = (spec: string) => {
    const [next, query] = spec.split("?");
    setActive(next);
    router.push(
      `?${nextTabSearchParams(new URLSearchParams(address()), next, query)}`,
    );
  };
  return (
    <>
      {[...SECTIONS, "menu?menuSearch=Pizza"].map((section) => (
        <button key={section} onClick={() => open(section)}>
          {`open ${section}`}
        </button>
      ))}
      {active in SUBS ? (
        <SubPanel key={active} section={active as SubSection} />
      ) : active === "menu" ? (
        <MenuPanel />
      ) : (
        <p data-testid="section">{active}</p>
      )}
    </>
  );
}

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const shown = (id: string) => screen.getByTestId(id).textContent;
const inAddress = (key: string) => new URLSearchParams(address()).get(key);

function expectOpen(section: string, sub?: string) {
  expect(shown("section")).toBe(section);
  expect(inAddress("tab")).toBe(section);
  if (section in SUBS) {
    const expected = sub ?? SUBS[section as SubSection][0];
    expect(shown("sub")).toBe(expected);
    expect(inAddress("sub")).toBe(expected);
  } else {
    expect(inAddress("sub")).toBeNull();
  }
}

function openDashboard(search = "") {
  mockBrowser.entries = [search];
  mockBrowser.index = 0;
  mockBrowser.pending = null;
  render(<Dashboard />);
  arrive();
}

describe("side menu", () => {
  it("opens the clicked section, whichever was open, first time and again", () => {
    openDashboard();
    for (const from of SECTIONS) {
      for (const to of SECTIONS) {
        if (from === to) continue;
        for (let visit = 0; visit < 2; visit += 1) {
          click(`open ${from}`);
          arrive();
          expectOpen(from);
          click(`open ${to}`);
          expect(shown("section")).toBe(to);
          arrive();
          expectOpen(to);
        }
      }
    }
  });

  it("keeps the last of several quick clicks", () => {
    openDashboard("tab=bills");
    for (const section of ["inventory", "analytics", "staff", "reservations"]) {
      click(`open ${section}`);
    }
    arrive();
    expectOpen("reservations");
    step(-1);
    expectOpen("bills");
  });

  it("walks back and forward through the sections that were opened", () => {
    openDashboard("tab=bills");
    click("open inventory");
    arrive();
    click("sub recipes");
    arrive();
    for (const section of ["reservations", "cash-register", "analytics"]) {
      click(`open ${section}`);
      arrive();
    }
    step(-1);
    expectOpen("cash-register");
    step(-1);
    expectOpen("reservations");
    step(-1);
    expectOpen("inventory", "recipes");
    step(-1);
    expectOpen("bills");
    step(1);
    expectOpen("inventory", "recipes");
    step(1);
    expectOpen("reservations");
    step(1);
    step(1);
    expectOpen("analytics");
  });

  it("opens a bookmarked sub-section and names one that does not exist", () => {
    openDashboard("tab=inventory&sub=activity");
    expectOpen("inventory", "activity");
    click("open bills");
    arrive();
    mockBrowser.entries[mockBrowser.index] = "tab=inventory&sub=itmes";
    act(notify);
    arrive();
    expect(shown("sub")).toBe("not found: itmes");
    expect(inAddress("sub")).toBe("itmes");
  });

  it("follows a click inside a section whose address is still on its way", () => {
    openDashboard("tab=staff&sub=people");
    click("open inventory");
    click("sub recipes");
    expect(shown("sub")).toBe("recipes");
    arrive();
    expectOpen("inventory", "recipes");
    step(-1);
    expectOpen("staff");

    click("open analytics");
    click("week");
    arrive();
    expectOpen("analytics");
    expect(inAddress("period")).toBe("week");
  });

  it("searches for the dish of a link once its address is there", () => {
    openDashboard("tab=bills");
    click("open menu?menuSearch=Pizza");
    arrive();
    expect(shown("section")).toBe("menu Pizza");
  });

  it("fills the box again when the same dish is opened twice", () => {
    openDashboard("tab=menu&menuSearch=Pizza");
    expect(shown("section")).toBe("menu Pizza");
    for (let visit = 0; visit < 2; visit += 1) {
      click("clear search");
      expect(shown("section")).toBe("menu ");
      click("open menu?menuSearch=Pizza");
      arrive();
      expect(shown("section")).toBe("menu Pizza");
    }
    // Going back does not bring an old search into a box that was cleared.
    click("clear search");
    step(-1);
    expect(shown("section")).toBe("menu ");
  });
});
